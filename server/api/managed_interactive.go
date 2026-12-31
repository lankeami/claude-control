package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// escStopFallback is how long we wait for the Stop hook after sending an ESC
// interrupt before treating the turn as ended anyway (the hook may not fire
// on interrupts). Variable so tests can shorten it.
var escStopFallback = 10 * time.Second

// localCommandFallback is how long we wait before concluding a slash command
// was handled locally by the CLI (no model turn started). Variable for tests.
var localCommandFallback = 5 * time.Second

// transcriptDiscoveryFallback is how long we wait for the SessionStart hook
// to report the transcript path before computing it locally. Kept short so
// new-directory sessions (where the trust dialog delays the hook) still get
// transcript tailing before the first turn completes.
var transcriptDiscoveryFallback = 10 * time.Second

// compactTimeout bounds how long we wait for /compact to finish.
var compactTimeout = 5 * time.Minute

// promptEchoTimeout is how long we wait for the typed prompt to appear as a
// user entry in the transcript before re-sending Enter (the paste may land
// before the TUI is accepting the submit keypress).
var promptEchoTimeout = 15 * time.Second

// promptEchoRetries is how many extra Enter presses we attempt.
const promptEchoRetries = 2

// buildInteractiveArgs builds CLI args for a long-lived interactive process.
// Tool restrictions and lifecycle hooks travel via the generated settings
// file rather than -p-only flags.
func buildInteractiveArgs(sess *db.Session, settingsPath, trustPrompt string) []string {
	var args []string
	resumeID := sess.ID
	if sess.ClaudeSessionID != "" {
		resumeID = sess.ClaudeSessionID
	}
	if sess.Initialized {
		args = append(args, "--resume", resumeID)
	} else {
		args = append(args, "--session-id", resumeID)
	}
	if sess.Model != "" {
		args = append(args, "--model", sess.Model)
	}
	if settingsPath != "" {
		args = append(args, "--settings", settingsPath)
	}
	if trustPrompt != "" {
		args = append(args, "--append-system-prompt", trustPrompt)
	}
	return args
}

// turnEndReason distinguishes why waitForTurnEnd unblocked.
type turnEndReason int

const (
	turnEndStop           turnEndReason = iota // Stop hook fired (normal turn completion)
	turnEndDied                                // Process exited
	turnEndQuestion                            // AskUserQuestion detected in transcript
	turnEndUnknownCommand                      // CLI rejected the prompt as an unknown slash command
	turnEndLocalCommand                        // Slash command processed locally by the CLI (no model turn)
	turnEndSuperseded                          // A new message arrived; this goroutine must exit silently
	turnEndPromptFailed                        // Prompt was never confirmed after retries
)

// sessionTokenTotals tracks cumulative token counts across all turns for a
// managed session. Updated from the transcript tailing callback.
type sessionTokenTotals struct {
	mu           sync.Mutex
	inputTokens  int
	outputTokens int
}

func (t *sessionTokenTotals) add(in, out int) {
	t.mu.Lock()
	t.inputTokens += in
	t.outputTokens += out
	t.mu.Unlock()
}

func (t *sessionTokenTotals) snapshot() (int, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.inputTokens, t.outputTokens
}

// interactiveTurnState tracks per-turn counters shared between the transcript
// callback (tailer goroutine) and the orchestrator goroutine.
type interactiveTurnState struct {
	mu             sync.Mutex
	assistantCount int
	inputTokens    int
	outputTokens   int
	// interruptedFor records why the turn was interrupted: "" (not
	// interrupted), interruptedTurnLimit (the turn-limit ESC, which arms
	// the auto-continue), any other harness cause that interrupted the turn
	// (it overrides a held limit, and a user-initiated stop overrides a
	// limit ESC already sent), or interruptedTeardownPrefix+reason once
	// kill, clear, resume or delete tore the process down. Only
	// interruptedTurnLimit lets the turn auto-continue; any interrupt also
	// arms escStopFallback.
	interruptedFor string
	// compactFirst: run the compact_every_n_continues check before the
	// turn's first prompt. Set on a CLI-internal turn's continuation, which
	// is started directly instead of by the turn loop's auto-continue step.
	compactFirst   bool
	promptEchoed   bool // the typed prompt appeared in the transcript
	questionCh     chan struct{}
	unknownCmd     string // slash command the CLI rejected ("Unknown command: ...")
	unknownCmdCh   chan struct{}
	promptFailedCh chan struct{}
	slashCmd       bool // prompt starts with "/" — enables local command fallback
	// seenMsgIDs tracks assistant message IDs already counted this turn.
	// Native transcripts split one API response into multiple JSONL entries
	// (one per content block) that share a message ID and repeat the same
	// usage stats — counting each entry doubles turn counts and token sums.
	seenMsgIDs map[string]bool
	// limitPending: the round limit was reached on a round that runs
	// tools. The ESC is held until every tool_use in pendingToolIDs has its
	// tool_result, so a running Bash command is never rejected mid-run.
	// limitMsgID is the held round's message ID: its later content-block
	// entries add tool ids, and a new message ID (the next model request,
	// which only starts once every tool returned) releases the ESC.
	// limitToolsSeen: a tool_use of the held round has been seen (the
	// round's text block can arrive before its tool_use entries).
	// limitGen numbers each hold, so the turnLimitHoldMax timer of a hold
	// that already ended never fires; limitSince is when it started.
	limitPending   bool
	pendingToolIDs map[string]bool
	limitMsgID     string
	limitToolsSeen bool
	limitGen       int
	limitSince     time.Time
	// closed: the controller turn loop that owned this state has returned.
	// Transcript activity after that belongs to a turn started inside the
	// CLI (e.g. a task notification), which gets its own fresh state.
	closed   bool
	closedAt time.Time
	// internal marks a turn the CLI started on its own; endedCh is closed
	// when its Stop hook arrives.
	internal bool
	endedCh  chan struct{}
	// continuationBase seeds the turn loop's auto-continue counter: 0 for a
	// real prompt, the chain's count so far for a continuation or a
	// CLI-internal turn. continuations is the count used once the turn is
	// over; a CLI-internal turn that follows inherits it, so internal-turn
	// chains share one max_continuations budget until a real prompt.
	continuationBase int
	continuations    int
}

// interruptedFor values set by the controller itself; any other non-empty
// value is the managed.HarnessCause that interrupted the turn.
const (
	// interruptedTurnLimit: the turn-limit ESC, the only value that lets the
	// turn auto-continue.
	interruptedTurnLimit = "max_turns"
	// interruptedTeardownPrefix + the shutdown reason: kill, clear, resume
	// or delete tore the process down.
	interruptedTeardownPrefix = "teardown:"
)

func (t *interactiveTurnState) setContinuations(n int) {
	t.mu.Lock()
	t.continuations = n
	t.mu.Unlock()
}

func newInteractiveTurnState() *interactiveTurnState {
	return &interactiveTurnState{questionCh: make(chan struct{}, 1), unknownCmdCh: make(chan struct{}, 1), promptFailedCh: make(chan struct{}, 1)}
}

// close marks the turn finished. Idempotent.
func (t *interactiveTurnState) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.closed = true
	t.closedAt = time.Now()
	if t.endedCh != nil {
		close(t.endedCh)
	}
}

func (t *interactiveTurnState) isClosed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

func (t *interactiveTurnState) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.assistantCount = 0
	t.inputTokens = 0
	t.outputTokens = 0
	t.interruptedFor = ""
	t.limitPending = false
	t.pendingToolIDs = nil
	t.limitMsgID = ""
	t.limitToolsSeen = false
	t.promptEchoed = false
	t.seenMsgIDs = make(map[string]bool)
	t.unknownCmd = ""
	// Drain any stale signals
	select {
	case <-t.questionCh:
	default:
	}
	select {
	case <-t.unknownCmdCh:
	default:
	}
	select {
	case <-t.promptFailedCh:
	default:
	}
}

// markUnknownCommand records that the CLI rejected the prompt as an unknown
// slash command and unblocks the turn loop.
func (t *interactiveTurnState) markUnknownCommand(cmd string) {
	t.mu.Lock()
	t.unknownCmd = cmd
	t.mu.Unlock()
	select {
	case t.unknownCmdCh <- struct{}{}:
	default:
	}
}

func (t *interactiveTurnState) unknownCommand() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.unknownCmd
}

func (t *interactiveTurnState) markPromptEchoed() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.promptEchoed = true
}

// submitted reports whether there is transcript evidence the prompt reached
// Claude: either the user-entry echo or any assistant activity.
func (t *interactiveTurnState) submitted() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.promptEchoed || t.assistantCount > 0
}

func (t *interactiveTurnState) snapshot() (count, in, out int, interrupted string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.assistantCount, t.inputTokens, t.outputTokens, t.interruptedFor
}

// interactiveTranscriptEntry is a tolerant parse of a transcript JSONL line. Unknown
// fields pass through untouched because we forward the raw line.
type interactiveTranscriptEntry struct {
	Type        string          `json:"type"`
	IsSidechain bool            `json:"isSidechain"`
	Content     json.RawMessage `json:"content"` // top-level content of system entries
	Message     struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
		// StopReason is the round's final stop_reason, usually repeated on
		// every content-block entry of the round ("tool_use" when tools
		// follow); it can be null on a streamed block before the last one.
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// isCliNoiseMessage returns true for known CLI-internal messages that should
// not surface in the web UI (e.g. "No response requested." when input arrives
// in an unexpected state).
func isCliNoiseMessage(text string) bool {
	trimmed := strings.TrimSpace(text)
	return trimmed == "No response requested." || trimmed == "No response requested"
}

// interactiveStdinCommands lists shell programs that require interactive stdin
// and do not work well over the managed session PTY relay.
var interactiveStdinCommands = map[string]bool{
	"aws":       true, // aws configure
	"ssh":       true,
	"vim":       true,
	"vi":        true,
	"nano":      true,
	"emacs":     true,
	"less":      true,
	"more":      true,
	"top":       true,
	"htop":      true,
	"mysql":     true,
	"psql":      true,
	"mongo":     true,
	"mongosh":   true,
	"redis-cli": true,
	"python":    true,
	"python3":   true,
	"node":      true,
	"irb":       true,
	"ghci":      true,
	"telnet":    true,
	"ftp":       true,
	"sftp":      true,
	"nslookup":  true,
	"bc":        true,
	"gdb":       true,
	"lldb":      true,
}

// interactiveStdinWarning checks whether message is a "!" shell command whose
// program typically requires interactive stdin (aws configure, ssh, vim, etc.).
// Returns a user-facing warning string, or "" if no warning is needed.
func interactiveStdinWarning(message string) string {
	trimmed := strings.TrimSpace(message)
	if !strings.HasPrefix(trimmed, "!") {
		return ""
	}
	// Strip the "!" prefix and any leading whitespace to get the command.
	cmd := strings.TrimSpace(strings.TrimPrefix(trimmed, "!"))
	if cmd == "" {
		return ""
	}
	// Extract the base command name (first word).
	parts := strings.Fields(cmd)
	base := parts[0]
	// Handle paths like /usr/bin/vim → vim
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}

	if !interactiveStdinCommands[base] {
		return ""
	}

	return fmt.Sprintf("Warning: '%s' is an interactive command that requires stdin input. "+
		"Interactive prompts don't work well in managed sessions — the command may hang or behave unexpectedly. "+
		"Consider using non-interactive alternatives instead.", base)
}

// hasOnlyTextContent reports whether a user entry's content is plain text
// (the echo of a prompt we sent) rather than tool results.
func hasOnlyTextContent(content json.RawMessage) bool {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return true
	}
	var blocks []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return true
	}
	for _, b := range blocks {
		if b.Type == "tool_result" {
			return false
		}
	}
	return true
}

// managedSessionSettings writes the per-session settings file (lifecycle
// hooks + permission allowlist) and returns its path.
func managedSessionSettings(cfg managed.Config, sess *db.Session) (string, error) {
	return managed.WriteSessionSettings(managed.SessionDir(sess.ID), cfg.BinaryPath, sess.ID, cfg.ServerPort, sess.AllowedTools, cfg.KeyFilePath)
}

func interactiveOpts(sess *db.Session, settingsPath, trustPrompt string, onLine, onWorkflowEvent func(string)) managed.InteractiveOpts {
	return managed.InteractiveOpts{
		Args:             buildInteractiveArgs(sess, settingsPath, trustPrompt),
		CWD:              sess.CWD,
		OnTranscriptLine: onLine,
		OnWorkflowEvent:  onWorkflowEvent,
	}
}

// handleSendMessageInteractive is the synchronous half of an interactive
// send: persist the user message, pick a model, kick off the turn goroutine,
// and reply {"status":"started"} like print mode does.
func (s *Server) handleSendMessageInteractive(w http.ResponseWriter, sess *db.Session, message, modelOverride string, imageIDs []string) {
	sessionID := sess.ID

	var imagePaths []string
	for _, id := range imageIDs {
		imgPath, _ := findUploadedImage(sess.CWD, sessionID, id)
		if imgPath == "" {
			log.Printf("session %s: uploaded image %s not found", sessionID, id)
			continue
		}
		imagePaths = append(imagePaths, imgPath)
	}

	displayMsg := message
	if len(imagePaths) > 0 {
		label := fmt.Sprintf("%d image", len(imagePaths))
		if len(imagePaths) > 1 {
			label += "s"
		}
		displayMsg = formatImageUploadMessage(message, label)
	}
	// Waits out an in-progress idle reap (issue #390) so its idle reset and
	// "session closed" notice land before this message, never after it.
	s.manager.MarkInteractiveRequest(sessionID)
	s.labelDismissedToolCall(sessionID)
	_, _ = s.store.CreateMessage(sessionID, "user", displayMsg, 0)
	_ = s.store.Heartbeat(sessionID)
	_ = s.store.UpdateActivityState(sessionID, "working")

	// Warn the user if the message looks like a "!" shell command that
	// requires interactive stdin (aws configure, ssh, vim, etc.). The
	// managed session's PTY relay cannot forward interactive prompts.
	if warn := interactiveStdinWarning(message); warn != "" {
		log.Printf("session %s: interactive stdin warning for %q", sessionID, message)
		_, _ = s.store.CreateMessage(sessionID, "system", warn, 0)
		warnEvt, _ := json.Marshal(map[string]interface{}{"type": "system", "message": warn})
		s.manager.GetBroadcaster(sessionID).Send(string(warnEvt))
	}

	// Model is fixed at spawn time for the long-lived process; only apply
	// overrides/heuristics when no process exists yet.
	if !s.manager.IsInteractiveRunning(sessionID) {
		selected := modelOverride
		if selected == "" {
			selected = selectModel(message, len(imagePaths) > 0, "")
		}
		if selected != "" && sess.Model != selected {
			sess.Model = selected
			_ = s.store.UpdateSessionModel(sessionID, selected)
		}
	}

	// Apply skill enforcement: if the message is a /skillname invocation,
	// translate it and optionally write a flag file based on the session's
	// enforcement mode (structural, prompt, or off).
	enforcedMessage := message
	if registry := skillNamesForCWD(sess.CWD); len(registry) > 0 {
		if skillName, args, isSkill := ParseSkillInvocation(message, registry); isSkill {
			mode := sess.SkillEnforcementMode
			if mode == "" {
				mode = "structural" // default
			}
			enforcedMessage = ApplySkillEnforcement(mode, skillName, args, message, sessionID)
			if enforcedMessage != message {
				log.Printf("session %s: skill enforcement (%s) translated %q", sessionID, mode, message)
			}
		}
	}

	s.sendMessageInteractive(sess, enforcedMessage, imagePaths)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "started"})
}

// sendMessageInteractive runs one user turn against the session's long-lived
// interactive Claude Code process. It mirrors the print-mode flow but derives
// turn boundaries from Stop hooks and message content from the transcript.
func (s *Server) sendMessageInteractive(sess *db.Session, message string, imagePaths []string) {
	s.sendMessageInteractiveFrom(sess, message, imagePaths, 0)
}

// sendMessageInteractiveFrom is sendMessageInteractive with the auto-continue
// counter starting at continuationBase.
func (s *Server) sendMessageInteractiveFrom(sess *db.Session, message string, imagePaths []string, continuationBase int) {
	sessionID := sess.ID
	// Register this message's turn state so the long-lived transcript
	// callback (registered at spawn, possibly by an earlier message's
	// goroutine) feeds counters into the current turn.
	turn := newInteractiveTurnState()
	turn.continuationBase = continuationBase
	turn.continuations = continuationBase
	mu := s.turnStartLock(sessionID)
	mu.Lock()
	defer mu.Unlock()
	s.interactiveTurns.Store(sessionID, turn)
	s.startInteractiveTurn(sess, message, imagePaths, turn)
}

// turnStartLock returns the per-session mutex held while a turn is
// registered in s.interactiveTurns and started (startInteractiveTurn returns
// once its goroutine is spawned).
func (s *Server) turnStartLock(sessionID string) *sync.Mutex {
	v, _ := s.turnStartLocks.LoadOrStore(sessionID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// startInteractiveTurn runs one turn whose state is already registered in
// s.interactiveTurns.
func (s *Server) startInteractiveTurn(sess *db.Session, message string, imagePaths []string, turn *interactiveTurnState) {
	sessionID := sess.ID
	broadcaster := s.manager.GetBroadcaster(sessionID)

	// Cancel any previous turn goroutine for this session.
	supersedeCh := make(chan struct{})
	if old, loaded := s.supersedeChs.Swap(sessionID, supersedeCh); loaded {
		close(old.(chan struct{}))
	}

	prompt := message
	for _, p := range imagePaths {
		prompt += fmt.Sprintf("\n\n[Attached image: %s] — use the Read tool to view it.", p)
	}

	SafeGo("interactive:"+sessionID, func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("session %s: interactive goroutine panicked: %v", sessionID, r)
				_ = s.store.UpdateActivityState(sessionID, "idle")
				broadcaster.Send(`{"type":"done","exit_code":1}`)
				return
			}
			// Safety net: if the goroutine exits normally but state is still
			// "working", something prevented the normal state transition. Skip
			// cleanup when superseded — the replacement goroutine owns the state.
			select {
			case <-supersedeCh:
				return
			default:
			}
			if cur, err := s.store.GetSession(sessionID); err == nil && cur != nil && cur.ActivityState == "working" {
				log.Printf("session %s: interactive goroutine exited with activity_state still 'working' — resetting to 'waiting'", sessionID)
				_ = s.store.UpdateActivityState(sessionID, "waiting")
				broadcaster.Send(`{"type":"done","exit_code":0}`)
			}
		}()

		modelEvt, _ := json.Marshal(map[string]string{"type": "model_selected", "model": sess.Model, "reason": "session"})
		broadcaster.Send(string(modelEvt))

		s.runInteractiveTurns(sess, prompt, turn, broadcaster, 0, supersedeCh)
	})
}

// isSessionIDConflict reports whether the process died because the CLI
// session ID we passed can't be used (registered by a previous spawn whose
// turn never completed, or a --resume of a session with no transcript).
func isSessionIDConflict(out string) bool {
	return strings.Contains(out, "already in use") || strings.Contains(out, "No conversation found")
}

// retryAfterSessionIDConflict recovers a session wedged on an unusable CLI
// session ID: rotate to a fresh ID and re-run the turn once. Returns true if
// the retry was started (the caller must return without further handling).
func (s *Server) retryAfterSessionIDConflict(sess *db.Session, prompt string, turn *interactiveTurnState, broadcaster *managed.Broadcaster, proc *managed.InteractiveProc, attempt int, supersedeCh <-chan struct{}) bool {
	if attempt > 0 {
		return false
	}
	select {
	case <-proc.Done:
	default:
		return false
	}
	if !isSessionIDConflict(proc.LastOutput()) {
		return false
	}
	newID, err := s.store.RotateClaudeSessionID(sess.ID)
	if err != nil {
		log.Printf("session %s: rotate claude_session_id failed: %v", sess.ID, err)
		return false
	}
	sess.ClaudeSessionID = newID
	sess.Initialized = false
	log.Printf("session %s: CLI session ID conflict, rotated to %s and retrying", sess.ID, newID)
	_, _ = s.store.CreateMessage(sess.ID, "system", "Claude session ID conflict detected — retrying with a fresh session.", 0)
	s.runInteractiveTurns(sess, prompt, turn, broadcaster, 1, supersedeCh)
	return true
}

// runInteractiveTurns spawns (or reuses) the session's interactive process
// and drives prompt turns until the conversation goes idle. attempt guards
// the single session-ID-conflict retry.
func (s *Server) runInteractiveTurns(sess *db.Session, prompt string, turn *interactiveTurnState, broadcaster *managed.Broadcaster, attempt int, supersedeCh <-chan struct{}) {
	sessionID := sess.ID
	maxTurns := sess.MaxTurns
	// Once this loop returns, later transcript activity is a turn the CLI
	// started itself and must get its own round count (#415).
	defer turn.close()
	log.Printf("session %s: runInteractiveTurns starting, prompt=%q", sessionID, prompt[:min(len(prompt), 60)])

	// onTranscriptLine runs on the tailer goroutine for the process
	// lifetime — across many turns. It forwards chat entries to SSE,
	// persists them, and enforces the max-turns limit by interrupting
	// mid-turn. Turn counters are looked up via s.interactiveTurns so
	// the callback always feeds the turn currently in flight.
	onTranscriptLine := func(line string) {
		var entry interactiveTranscriptEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return // not JSON we understand; skip broadcast, keep tailing
		}
		if entry.IsSidechain {
			return
		}
		switch entry.Type {
		case "assistant":
			if text := extractAssistantText(line); isCliNoiseMessage(text) {
				log.Printf("session %s: suppressed CLI noise message: %q", sessionID, text)
				return
			}
			broadcaster.Send(line)
			if text := extractAssistantText(line); text != "" {
				_, _ = s.store.CreateMessage(sessionID, "assistant", text, 0)
			}
			for _, toolName := range extractToolNames(line) {
				_, _ = s.store.CreateMessage(sessionID, "activity", toolName, 0)
			}
			s.emitNarration(sessionID, line, broadcaster)
			// Fallback question detection: the CLI only flushes this entry
			// once the question is resolved, so normally the PreToolUse hook
			// has already registered it and this is a deduped no-op.
			if pq := extractAskUserQuestion(line); pq != nil {
				s.registerPendingQuestion(sessionID, pq, "transcript")
			}
			extractSessionFiles(line, sessionID, s.store)
			s.detectWorktreeToolUse(line, sessionID)

			cur := s.transcriptTurn(sessionID, entry.Message.ID)
			if cur == nil {
				return
			}
			toolIDs := extractToolUseIDs(line)

			cur.mu.Lock()
			if cur.seenMsgIDs == nil {
				cur.seenMsgIDs = make(map[string]bool)
			}
			// Count each API response once, not once per content-block entry.
			firstEntry := entry.Message.ID == "" || !cur.seenMsgIDs[entry.Message.ID]
			if firstEntry {
				if entry.Message.ID != "" {
					cur.seenMsgIDs[entry.Message.ID] = true
				}
				cur.assistantCount++
				cur.inputTokens += entry.Message.Usage.InputTokens
				cur.outputTokens += entry.Message.Usage.OutputTokens
				// Also accumulate into session-level cumulative totals.
				if in, out := entry.Message.Usage.InputTokens, entry.Message.Usage.OutputTokens; in > 0 || out > 0 {
					totalsVal, _ := s.sessionTokenTotals.LoadOrStore(sessionID, &sessionTokenTotals{})
					totalsVal.(*sessionTokenTotals).add(in, out)
				}
			}
			count := cur.assistantCount
			shouldInterrupt := false
			if cur.limitPending {
				if firstEntry && entry.Message.ID != cur.limitMsgID {
					// The next model request started, so every tool of the
					// held round has returned even if a result was missed.
					if len(cur.pendingToolIDs) > 0 {
						log.Printf("session %s: turn-limit round %s ended with unmatched tool results %v, interrupting", sessionID, cur.limitMsgID, cur.pendingToolIDs)
					}
					cur.limitPending = false
					cur.pendingToolIDs = nil
					cur.interruptedFor = interruptedTurnLimit
					shouldInterrupt = true
				} else {
					// More content blocks of the round that hit the limit.
					for _, id := range toolIDs {
						cur.pendingToolIDs[id] = true
						cur.limitToolsSeen = true
					}
				}
			} else if maxTurns > 0 && count >= maxTurns && cur.interruptedFor == "" {
				if len(toolIDs) == 0 && terminalStopReason(entry.Message.StopReason) {
					cur.interruptedFor = interruptedTurnLimit
					shouldInterrupt = true
				} else {
					// Tools are about to run (this entry or a later block
					// of the same round), or the round may still call one
					// (stop_reason tool_use, or null on a streamed block):
					// hold the ESC until their results arrive instead of
					// rejecting them mid-run. A round that turns out to be
					// text-only ends the turn through the Stop hook anyway.
					cur.limitPending = true
					cur.limitMsgID = entry.Message.ID
					cur.limitToolsSeen = len(toolIDs) > 0
					cur.pendingToolIDs = make(map[string]bool, len(toolIDs))
					for _, id := range toolIDs {
						cur.pendingToolIDs[id] = true
					}
					cur.limitGen++
					cur.limitSince = time.Now()
					gen, held, holdMax := cur.limitGen, cur, turnLimitHoldMax
					time.AfterFunc(holdMax, func() {
						if since, ok := held.expireLimitHold(gen); ok {
							log.Printf("session %s: turn-limit ESC held %s for tools %v that never returned, interrupting anyway", sessionID, time.Since(since).Round(time.Second), held.pendingToolsSnapshot())
							s.interruptForTurnLimit(sessionID, held, maxTurns)
						}
					})
				}
			}
			cur.mu.Unlock()

			if firstEntry {
				// A held limit released by the next model round has
				// already counted that round: the UI still shows
				// "Turns max/max", the count that triggered the limit.
				shown := count
				if maxTurns > 0 && shown > maxTurns {
					shown = maxTurns
				}
				s.publishTurnCount(sessionID, shown, broadcaster)
			}
			if shouldInterrupt {
				s.interruptForTurnLimit(sessionID, cur, maxTurns)
			}
		case "user":
			if !hasOnlyTextContent(entry.Message.Content) {
				broadcaster.Send(line)
				s.processWorktreeResults(entry.Message.Content, sessionID, broadcaster)
				// Release a held turn-limit ESC once the limit round's tools
				// have returned.
				if v, ok := s.interactiveTurns.Load(sessionID); ok {
					cur := v.(*interactiveTurnState)
					if cur.resolvePendingTools(toolResultIDs(entry.Message.Content)) {
						s.interruptForTurnLimit(sessionID, cur, maxTurns)
					}
				}
				// A tool_result for the pending question means it was answered
				// outside the web UI (TUI/terminal) — clear the card and let
				// the turn loop resume via the WaitForClear channel.
				if pq := s.pendingQuestions.Get(sessionID); pq != nil && hasToolResultFor(entry.Message.Content, pq.ToolUseID) {
					log.Printf("session %s: pending question %s answered outside the UI, clearing", sessionID, pq.ToolUseID)
					s.pendingQuestions.Delete(sessionID)
					broadcaster.Send(`{"type":"question_cleared"}`)
				}
			} else if v, ok := s.interactiveTurns.Load(sessionID); ok {
				v.(*interactiveTurnState).markPromptEchoed()
			}
		case "system":
			// The CLI rejects a typo'd slash command with a system entry and
			// never starts a turn — surface it instead of hanging until the
			// generic "not confirmed" warning.
			var text string
			if json.Unmarshal(entry.Content, &text) == nil && strings.HasPrefix(text, "Unknown command:") {
				cmd := strings.TrimSpace(strings.TrimPrefix(text, "Unknown command:"))
				if v, ok := s.interactiveTurns.Load(sessionID); ok {
					v.(*interactiveTurnState).markUnknownCommand(cmd)
				}
			}
		}
	}

	settingsPath, err := managedSessionSettings(s.manager.Config(), sess)
	if err != nil {
		log.Printf("session %s: settings generation failed: %v", sessionID, err)
	}

	// Workflow tool run snapshots (autoship pipelines etc.) — recorded for
	// late-connecting clients and broadcast on the session stream.
	onWorkflowEvent := func(line string) {
		s.emitWorkflowRun(sessionID, line)
	}

	onDialogStuck := func(ptyOutput string) {
		msg := "Session startup blocked by an unresolved TUI dialog. The session may need to be restarted. PTY output:\n" + ptyOutput
		sysMsg := fmt.Sprintf(`{"type":"system","error":true,"message":%q}`, msg)
		broadcaster.Send(sysMsg)
		_, _ = s.store.CreateMessage(sessionID, "system", msg, 0)
		_ = s.store.UpdateActivityState(sessionID, "idle")
	}

	spawned := !s.manager.IsInteractiveRunning(sessionID)
	opts := interactiveOpts(sess, settingsPath, s.trustedSkillsPrompt(), onTranscriptLine, onWorkflowEvent)
	opts.OnDialogStuck = onDialogStuck
	proc, err := s.manager.EnsureInteractive(sessionID, opts)
	if err != nil {
		errMsg := fmt.Sprintf(`{"type":"system","error":true,"message":"Failed to start interactive session: %s"}`, err.Error())
		broadcaster.Send(errMsg)
		_, _ = s.store.CreateMessage(sessionID, "system", "Failed to start interactive session: "+err.Error(), 0)
		_ = s.store.UpdateActivityState(sessionID, "idle")
		broadcaster.Send(`{"type":"done","exit_code":1}`)
		return
	}

	// Fallback transcript discovery if the SessionStart hook never fires
	// (e.g. hooks misconfigured): compute the path from the CWD encoding.
	if spawned {
		SafeGo("transcript-fallback:"+sessionID, func() {
			select {
			case <-time.After(transcriptDiscoveryFallback):
			case <-proc.Done:
				return
			}
			resumeID := sess.ID
			if sess.ClaudeSessionID != "" {
				resumeID = sess.ClaudeSessionID
			}
			if dir, err := claudeProjectsDir(sess.CWD); err == nil {
				s.manager.SetTranscript(sessionID, filepath.Join(dir, resumeID+".jsonl"))
			}
		})
	}

	stopCh := s.manager.StopEvents(sessionID)
	continuationCount := turn.continuationBase
	currentPrompt := prompt

	// compactIfDue runs /compact before a continuation when
	// compact_every_n_continues says this continuation is due. It returns
	// true when the turn must end (superseded, or the process exited).
	compactIfDue := func() bool {
		if sess.CompactEveryNContinues <= 0 || continuationCount <= 0 || continuationCount%sess.CompactEveryNContinues != 0 {
			return false
		}
		for drained := false; !drained; {
			select {
			case <-stopCh: // a stale Stop must not end the compact wait
			default:
				drained = true
			}
		}
		broadcaster.Send(fmt.Sprintf(`{"type":"compacting","continuation_count":%d}`, continuationCount))
		_, _ = s.store.CreateMessage(sessionID, "system", "Running /compact to reduce context size...", 0)
		if err := s.manager.SendPrompt(sessionID, "/compact"); err != nil {
			_, _ = s.store.CreateMessage(sessionID, "system", fmt.Sprintf("Compact failed: %v, continuing without it.", err), 0)
		} else {
			select {
			case <-supersedeCh:
				log.Printf("session %s: superseded during compact wait, exiting silently", sessionID)
				return true
			case <-stopCh:
				_, _ = s.store.CreateMessage(sessionID, "system", "Compact complete.", 0)
			case <-proc.Done:
				_ = s.store.UpdateActivityState(sessionID, "idle")
				broadcaster.Send(fmt.Sprintf(`{"type":"done","exit_code":%d}`, proc.ExitCode))
				return true
			case <-time.After(compactTimeout):
				_, _ = s.store.CreateMessage(sessionID, "system", "Compact timed out, continuing.", 0)
			}
		}
		broadcaster.Send(fmt.Sprintf(`{"type":"compact_complete","continuation_count":%d}`, continuationCount))
		return false
	}
	if turn.compactFirst && compactIfDue() {
		return
	}

	for {
		turn.reset()
		// Every prompt (and each continuation) gets a fresh round budget.
		s.publishTurnCount(sessionID, 0, broadcaster)
		turn.slashCmd = strings.HasPrefix(currentPrompt, "/")
		// Drain stale stop signals from previous turns
		for {
			select {
			case <-stopCh:
				continue
			default:
			}
			break
		}

		// Guard: verify the process is still alive before injecting the
		// prompt. The process may have died between EnsureInteractive and
		// now, and writing to a stale PTY can produce CLI noise like
		// "No response requested." instead of a clear error.
		select {
		case <-proc.Done:
			if s.retryAfterSessionIDConflict(sess, prompt, turn, broadcaster, proc, attempt, supersedeCh) {
				return
			}
			state := "waiting"
			if proc.ExitCode != 0 {
				state = "idle"
			}
			errMsg := `{"type":"system","error":true,"message":"Session process exited unexpectedly. Please send your message again."}`
			broadcaster.Send(errMsg)
			_, _ = s.store.CreateMessage(sessionID, "system", "Session process exited unexpectedly. Please send your message again.", 0)
			_ = s.store.UpdateActivityState(sessionID, state)
			broadcaster.Send(fmt.Sprintf(`{"type":"done","exit_code":%d}`, proc.ExitCode))
			return
		default:
		}

		if turn.slashCmd {
			log.Printf("session %s: slash command detected, sending prompt %q", sessionID, currentPrompt)
		}

		if err := s.manager.SendPrompt(sessionID, currentPrompt); err != nil {
			// The process may have died with a session-ID conflict before
			// the prompt could be typed (PTY write fails on a dead pty).
			if s.retryAfterSessionIDConflict(sess, prompt, turn, broadcaster, proc, attempt, supersedeCh) {
				return
			}
			errMsg := fmt.Sprintf(`{"type":"system","error":true,"message":"Failed to send prompt: %s"}`, err.Error())
			broadcaster.Send(errMsg)
			_ = s.store.UpdateActivityState(sessionID, "idle")
			broadcaster.Send(`{"type":"done","exit_code":1}`)
			return
		}

		// Confirm the prompt actually submitted (the Enter keypress can be
		// lost if the TUI wasn't ready); runs alongside waitForTurnEnd so a
		// turn that ends quickly isn't delayed by confirmation.
		turnOver := make(chan struct{})
		SafeGo("prompt-confirm:"+sessionID, func() {
			s.confirmPromptSubmission(sessionID, turn, proc.Done, turnOver, broadcaster)
		})

		reason := s.waitForTurnEnd(sessionID, stopCh, proc.Done, turn, supersedeCh)

		if turn.slashCmd {
			log.Printf("session %s: slash command waitForTurnEnd returned reason=%d", sessionID, reason)
		}

		// A new message arrived — this goroutine is stale. Exit without
		// emitting result/done; the new goroutine owns the session now.
		if reason == turnEndSuperseded {
			close(turnOver)
			log.Printf("session %s: turn superseded by new message, exiting silently", sessionID)
			return
		}

		// Slash command processed locally by the CLI — no model turn, no
		// cost, no result to synthesize. Return to the input prompt.
		if reason == turnEndLocalCommand {
			close(turnOver)
			log.Printf("session %s: local command completed, returning to prompt", sessionID)
			s.finishInteractiveTurn(sessionID, broadcaster)
			return
		}

		// The CLI rejected the prompt as an unknown slash command — no turn
		// ever started, so skip result/cost synthesis and finish cleanly.
		if reason == turnEndUnknownCommand {
			close(turnOver)
			msg := fmt.Sprintf("The CLI rejected `/%s` as an unknown command — check the skill or command name.",
				strings.TrimPrefix(turn.unknownCommand(), "/"))
			log.Printf("session %s: %s", sessionID, msg)
			_, _ = s.store.CreateMessage(sessionID, "system", msg, 0)
			evt, _ := json.Marshal(map[string]any{"type": "system", "error": true, "message": msg})
			broadcaster.Send(string(evt))
			s.finishInteractiveTurn(sessionID, broadcaster)
			return
		}

		if reason == turnEndPromptFailed {
			close(turnOver)
			log.Printf("session %s: prompt never confirmed, ending turn", sessionID)
			s.finishInteractiveTurn(sessionID, broadcaster)
			return
		}

		// AskUserQuestion detected — transition to waiting, then resume when
		// the user responds (or abort if Stop/death occurs while waiting).
		for reason == turnEndQuestion {
			log.Printf("session %s: AskUserQuestion unblocked turn loop, transitioning to waiting", sessionID)
			_ = s.store.UpdateActivityState(sessionID, "waiting")
			questionEvt, _ := json.Marshal(map[string]string{"type": "question_ready"})
			broadcaster.Send(string(questionEvt))

			respondedCh := s.pendingQuestions.WaitForClear(sessionID)

			// If the question was already answered (race), skip the wait.
			if s.pendingQuestions.Get(sessionID) == nil {
				log.Printf("session %s: pending question already cleared, resuming turn", sessionID)
				_ = s.store.UpdateActivityState(sessionID, "working")
				reason = s.waitForTurnEnd(sessionID, stopCh, proc.Done, turn, supersedeCh)
				continue
			}

			select {
			case <-supersedeCh:
				log.Printf("session %s: superseded during question wait", sessionID)
				s.pendingQuestions.Delete(sessionID)
				reason = turnEndSuperseded
			case <-respondedCh:
				log.Printf("session %s: question answered, resuming turn", sessionID)
				_ = s.store.UpdateActivityState(sessionID, "working")
				reason = s.waitForTurnEnd(sessionID, stopCh, proc.Done, turn, supersedeCh)
			case <-stopCh:
				log.Printf("session %s: stop during question wait, ending turn", sessionID)
				s.pendingQuestions.Delete(sessionID)
				reason = turnEndStop
			case <-proc.Done:
				log.Printf("session %s: process died during question wait", sessionID)
				s.pendingQuestions.Delete(sessionID)
				reason = turnEndDied
			}
		}

		if reason == turnEndSuperseded {
			close(turnOver)
			log.Printf("session %s: turn superseded (from question wait), exiting silently", sessionID)
			return
		}

		close(turnOver)

		procDied := reason == turnEndDied
		count, in, out, interrupted := turn.snapshot()

		if !sess.Initialized {
			_ = s.store.SetInitialized(sessionID)
			sess.Initialized = true
		}

		// Synthesize the result event print mode used to emit.
		subtype := "success"
		if interrupted == interruptedTurnLimit {
			subtype = "error_max_turns"
		}
		cost := calcCost(sess.Model, in, out)
		if cost > 0 {
			_, _ = s.store.CreateMessage(sessionID, "cost", fmt.Sprintf("%.6f", cost), cost)
		}
		resultEvt, _ := json.Marshal(map[string]any{
			"type": "result", "subtype": subtype,
			"usage": map[string]int{"input_tokens": in, "output_tokens": out},
			"cost":  cost, "model": sess.Model,
		})
		broadcaster.Send(string(resultEvt))

		if totalCost, err := s.store.SessionCostTotal(sessionID); err == nil {
			cumIn, cumOut := 0, 0
			if tv, ok := s.sessionTokenTotals.Load(sessionID); ok {
				cumIn, cumOut = tv.(*sessionTokenTotals).snapshot()
			}
			modEvt, _ := json.Marshal(map[string]any{
				"type": "mod_state", "panel_id": "tokens", "panel_title": "Tokens", "slot": "bar",
				"data": map[string]any{"input": cumIn, "output": cumOut, "cost": fmt.Sprintf("$%.2f", totalCost)},
			})
			broadcaster.Send(string(modEvt))
		}

		if procDied {
			if proc.ExitCode != 0 && s.retryAfterSessionIDConflict(sess, prompt, turn, broadcaster, proc, attempt, supersedeCh) {
				return
			}
			state := "waiting"
			if proc.ExitCode != 0 {
				state = "idle"
				errMsg := fmt.Sprintf(`{"type":"system","error":true,"stderr":%q,"exit_code":%d}`, proc.LastOutput(), proc.ExitCode)
				_, _ = s.store.CreateMessageWithExitCode(sessionID, "system", errMsg, proc.ExitCode, 0)
				broadcaster.Send(errMsg)
			}
			_ = s.store.UpdateActivityState(sessionID, state)
			broadcaster.Send(fmt.Sprintf(`{"type":"done","exit_code":%d}`, proc.ExitCode))
			os.RemoveAll(filepath.Dir(settingsPath))
			return
		}

		// Budget is informational for interactive sessions — they bill the
		// subscription and the accumulated cost is an estimate. Warn once,
		// never pause the session or block auto-continue.
		if sess.MaxBudgetUSD > 0 {
			if total, err := s.store.SessionCostTotal(sessionID); err == nil && total > sess.MaxBudgetUSD {
				if _, warned := s.budgetWarned.LoadOrStore(sessionID, true); !warned {
					log.Printf("session %s: cost estimate exceeded budget ($%.4f > $%.2f), warning only", sessionID, total, sess.MaxBudgetUSD)
					budgetEvt, _ := json.Marshal(map[string]any{"type": "budget_exceeded", "total": total, "budget": sess.MaxBudgetUSD})
					broadcaster.Send(string(budgetEvt))
					_, _ = s.store.CreateMessage(sessionID, "system",
						fmt.Sprintf("Cost estimate ($%.2f) has exceeded this session's budget ($%.2f). Interactive sessions bill your subscription, so this is informational only.", total, sess.MaxBudgetUSD), 0)
				}
			}
		}

		if interrupted != interruptedTurnLimit {
			// Claude finished naturally — wait for the next user message.
			s.finishInteractiveTurn(sessionID, broadcaster)
			return
		}

		// --- Auto-continue (same rules as print mode) ---
		next, ok := s.nextAutoContinue(sessionID, sess, broadcaster, continuationCount, count)
		continuationCount = next
		turn.setContinuations(continuationCount)
		if !ok {
			s.finishInteractiveTurn(sessionID, broadcaster)
			return
		}

		if compactIfDue() {
			return
		}

		currentPrompt = turnLimitContinuePrompt
	}
}

const turnLimitContinuePrompt = "You were interrupted due to turn limits. Continue where you left off."

// nextAutoContinue applies the auto-continue rules after a turn-limit stop,
// for the turn loop and for CLI-internal turns alike: used is the chain's
// continuation count so far and rounds the stopped turn's model rounds. It
// returns the new count and whether to continue, and announces the decision
// (auto_continuing, or auto_continue_exhausted with its system message).
func (s *Server) nextAutoContinue(sessionID string, sess *db.Session, broadcaster *managed.Broadcaster, used, rounds int) (int, bool) {
	if used == 0 && sess.MaxContinuations <= 0 {
		return used, false
	}
	if used > 0 && rounds < 2 {
		log.Printf("session %s not making progress (%d events), stopping auto-continue", sessionID, rounds)
		_, _ = s.store.CreateMessage(sessionID, "system", "Auto-continue stopped: not making progress", 0)
		broadcaster.Send(fmt.Sprintf(`{"type":"auto_continue_exhausted","continuation_count":%d,"reason":"no_progress"}`, used))
		return used, false
	}
	used++
	if used > sess.MaxContinuations {
		log.Printf("session %s exhausted auto-continues (%d/%d)", sessionID, used, sess.MaxContinuations)
		broadcaster.Send(fmt.Sprintf(`{"type":"auto_continue_exhausted","continuation_count":%d}`, used))
		_, _ = s.store.CreateMessage(sessionID, "system",
			fmt.Sprintf("Auto-continue limit reached (%d/%d)", used, sess.MaxContinuations), 0)
		return used, false
	}
	broadcaster.Send(fmt.Sprintf(`{"type":"auto_continuing","continuation_count":%d,"max_continuations":%d}`,
		used, sess.MaxContinuations))
	_, _ = s.store.CreateMessage(sessionID, "system",
		fmt.Sprintf("Auto-continuing (%d/%d)...", used, sess.MaxContinuations), 0)
	return used, true
}

// publishTurnCount persists and broadcasts the round count of the turn in
// flight — the same count that enforces max_turns — so the UI's "Turns
// N/max" is exactly what triggers the limit (#415). Interactive mode only:
// print mode's turn_count is a running count across messages (see
// db.Store.SetTurnCount).
func (s *Server) publishTurnCount(sessionID string, n int, broadcaster *managed.Broadcaster) {
	if err := s.store.SetTurnCount(sessionID, n); err != nil {
		log.Printf("session %s: persisting turn_count %d failed: %v", sessionID, n, err)
	}
	evt, _ := json.Marshal(map[string]any{"type": "turn_count", "turn_count": n})
	broadcaster.Send(string(evt))
}

// internalTurnGrace is how long after a turn ends its transcript lines may
// still arrive: the tailer polls the file, so a turn's last entries can be
// read after its Stop hook. Overridden in tests.
//
// Known undercount: a round with a new message ID read inside the window is
// taken as a late line of the finished turn, so a CLI-internal turn that
// starts within it (a task notification right after the Stop hook) loses
// those first rounds from its count and from turn_count, and its max_turns
// stop lands that many rounds late. The tailer cannot tell the two apart; a
// late stop of a round or so is preferred over charging a finished turn's
// lagging lines to a new internal turn.
var internalTurnGrace = time.Second

// transcriptTurn returns the turn state an assistant entry with message ID
// msgID should count against, or nil when it belongs to a finished turn. When
// the turn that owned the stored state has finished, new activity is a turn
// the CLI started itself (a task notification, not a controller prompt): it
// gets a fresh state instead of piling onto the stale count of the previous
// prompt. Late lines of the finished turn (another block of a round it
// already counted, or any entry read within internalTurnGrace of its end) do
// not start one.
func (s *Server) transcriptTurn(sessionID, msgID string) *interactiveTurnState {
	v, ok := s.interactiveTurns.Load(sessionID)
	if !ok {
		return nil
	}
	cur := v.(*interactiveTurnState)
	cur.mu.Lock()
	if !cur.closed {
		cur.mu.Unlock()
		return cur
	}
	counted := msgID != "" && cur.seenMsgIDs[msgID]
	lagging := time.Since(cur.closedAt) < internalTurnGrace
	if lagging && msgID != "" {
		if cur.seenMsgIDs == nil {
			cur.seenMsgIDs = make(map[string]bool)
		}
		cur.seenMsgIDs[msgID] = true // later blocks of this round are late too
	}
	base := cur.continuations
	cur.mu.Unlock()
	if counted || lagging {
		return nil
	}
	nt := newInteractiveTurnState()
	nt.continuationBase = base
	nt.continuations = base
	nt.internal = true
	nt.endedCh = make(chan struct{})
	if h := s.transcriptTurnHooks.beforeSwap; h != nil {
		h()
	}
	if s.interactiveTurns.CompareAndSwap(sessionID, cur, nt) {
		log.Printf("session %s: CLI-internal turn started, tracking its rounds separately", sessionID)
		return nt
	}
	if v, ok := s.interactiveTurns.Load(sessionID); ok {
		return v.(*interactiveTurnState)
	}
	return nil
}

// endCLIInternalTurn handles a Stop hook for a turn the CLI started itself.
// Controller turns are ended by their turn loop, so an open one is left
// alone. When the current turn is already closed, the Stop belongs to a
// CLI-internal turn the tailer has not read yet (its rounds reach the
// transcript after the hook): the late-line window restarts at this Stop, so
// those rounds are taken as lines of a finished turn instead of opening an
// internal turn that no Stop would ever close.
func (s *Server) endCLIInternalTurn(sessionID string) {
	v, ok := s.interactiveTurns.Load(sessionID)
	if !ok {
		return
	}
	t := v.(*interactiveTurnState)
	if t.internal {
		t.close()
		return
	}
	t.mu.Lock()
	if t.closed {
		t.closedAt = time.Now()
	}
	t.mu.Unlock()
}

// terminalStopReason reports whether a round's stop_reason proves it calls
// no tool. tool_use, pause_turn and an empty (null) value do not.
func terminalStopReason(r string) bool {
	switch r {
	case "end_turn", "max_tokens", "stop_sequence", "refusal":
		return true
	}
	return false
}

// turnLimitHoldMax bounds how long a turn-limit ESC is held for the limit
// round's tools. A tool that never returns (a hung command, a watcher) must
// not keep the session running past max_turns: once this passes the ESC is
// sent anyway and rejects the tool. Longer than the Bash tool's 10-minute
// maximum timeout, so a tool that ends on its own is never cut short.
// Overridden in tests.
var turnLimitHoldMax = 11 * time.Minute

// expireLimitHold ends hold gen when it is still pending and the turn has not
// been interrupted otherwise. It returns when the hold started, and true when
// the ESC should be sent now.
func (t *interactiveTurnState) expireLimitHold(gen int) (time.Time, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.limitPending || t.limitGen != gen || t.interruptedFor != "" {
		return time.Time{}, false
	}
	t.limitPending = false
	t.interruptedFor = interruptedTurnLimit
	return t.limitSince, true
}

// pendingToolsSnapshot lists the tool ids a held turn-limit ESC was waiting
// for (kept after expireLimitHold, for its log line).
func (t *interactiveTurnState) pendingToolsSnapshot() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	ids := make([]string, 0, len(t.pendingToolIDs))
	for id := range t.pendingToolIDs {
		ids = append(ids, id)
	}
	t.pendingToolIDs = nil
	return ids
}

// resolvePendingTools records tool results while a turn-limit ESC is held.
// It returns true once the last pending tool finished and the ESC should be
// sent now.
func (t *interactiveTurnState) resolvePendingTools(ids []string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.limitPending || !t.limitToolsSeen || t.interruptedFor != "" {
		return false
	}
	for _, id := range ids {
		delete(t.pendingToolIDs, id)
	}
	if len(t.pendingToolIDs) > 0 {
		return false
	}
	t.limitPending = false
	t.pendingToolIDs = nil
	t.interruptedFor = interruptedTurnLimit
	return true
}

// cancelTurnLimitFor records a controller interrupt other than the turn limit
// on the current turn's interruptedFor (the first harness cause to interrupt
// the turn is kept, and it arms escStopFallback), and makes it win over the
// turn limit. A held turn-limit ESC is dropped: the ESC being sent now rejects
// the running tool, and that rejected tool_result must not release the held
// ESC or start an auto-continue. A stop someone asked for (stop button,
// workflow cancel) also replaces a turn-limit ESC already sent ("max_turns"),
// so the turn loop never auto-continues over it; an automatic cause (workflow
// timeout) leaves "max_turns" in place.
func (s *Server) cancelTurnLimitFor(sessionID string, cause managed.HarnessCause) {
	if cause == managed.CauseTurnLimit || cause == managed.CausePermissionTimeout {
		return
	}
	v, ok := s.interactiveTurns.Load(sessionID)
	if !ok {
		return
	}
	t := v.(*interactiveTurnState)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.limitPending = false
	t.pendingToolIDs = nil
	if t.interruptedFor == "" || (t.interruptedFor == interruptedTurnLimit && cause.UserInitiated()) {
		t.interruptedFor = string(cause)
	}
}

// teardownSession tears down a session's process for kill, clear, resume or
// delete. The current turn is marked torn down first, so no auto-continue
// (the turn loop's, or a CLI-internal turn's continuation waiting for its
// turn to end) sends a prompt afterwards: that prompt would spawn a new
// claude process for a session the user just stopped.
func (s *Server) teardownSession(sessionID string, timeout time.Duration, reason string) error {
	s.abandonInteractiveTurn(sessionID, reason)
	return s.manager.TeardownWithReason(sessionID, timeout, reason)
}

// abandonInteractiveTurn marks the session's current turn as torn down: it
// drops a held turn-limit ESC and replaces interruptedFor, so nothing
// auto-continues it. A CLI-internal turn is also closed, which wakes a
// continuation waiting on it; a controller turn's loop closes its own turn.
func (s *Server) abandonInteractiveTurn(sessionID, reason string) {
	v, ok := s.interactiveTurns.Load(sessionID)
	if !ok {
		return
	}
	t := v.(*interactiveTurnState)
	t.mu.Lock()
	t.limitPending = false
	t.pendingToolIDs = nil
	t.interruptedFor = interruptedTeardownPrefix + reason
	t.mu.Unlock()
	if t.internal {
		t.close()
	}
}

// interruptForTurnLimit sends the turn-limit ESC. A controller turn's loop
// then auto-continues; a CLI-internal turn has no loop, so the continuation
// is started here. When the ESC never reaches the PTY the model was not
// interrupted: the limit stop is undone (interruptedFor cleared) so the
// turn's natural end is not auto-continued with "You were interrupted due
// to turn limits".
func (s *Server) interruptForTurnLimit(sessionID string, turn *interactiveTurnState, maxTurns int) {
	log.Printf("session %s: hit max turns (%d), interrupting", sessionID, maxTurns)
	if err := s.interruptInteractiveWithCause(sessionID, managed.CauseTurnLimit); err != nil {
		log.Printf("session %s: turn-limit interrupt failed: %v; not treating the turn as a limit stop", sessionID, err)
		turn.mu.Lock()
		if turn.interruptedFor == interruptedTurnLimit {
			turn.interruptedFor = ""
		}
		turn.mu.Unlock()
		return
	}
	if turn.internal {
		SafeGo("internal-turn-continue:"+sessionID, func() {
			s.continueAfterInternalTurnLimit(sessionID, turn)
		})
	}
}

// continueAfterInternalTurnLimit waits for a CLI-internal turn interrupted by
// the turn limit to end, then applies the same auto-continue rules as the
// turn loop (nextAutoContinue: continuation cap and no-progress stop) and
// starts the continuation as a new controller turn. That turn runs the
// compact_every_n_continues check before its prompt (compactFirst), as the
// loop does before each continuation it sends itself.
func (s *Server) continueAfterInternalTurnLimit(sessionID string, turn *interactiveTurnState) {
	select {
	case <-turn.endedCh:
	case <-time.After(escStopFallback):
	}
	turn.close()
	// A stop someone asked for replaced the turn-limit interrupt.
	if _, _, _, interrupted := turn.snapshot(); interrupted != interruptedTurnLimit {
		return
	}
	// Claim the session's turn slot for the continuation in one atomic step.
	// If a controller prompt or a new CLI turn took over, there is nothing
	// to resume; and a web prompt that arrives after the claim replaces the
	// claimed turn, so the final check below backs off instead of
	// superseding the user's prompt.
	// The claimed state carries the chain's count from the start: when the
	// continuation is abandoned it stays in the slot as the finished turn,
	// and the next CLI-internal turn inherits its count (transcriptTurn).
	// Starting it at 0 would hand that turn a fresh max_continuations
	// budget and skip the no-progress rule.
	claimed := newInteractiveTurnState()
	claimed.continuationBase = turn.continuationBase
	claimed.continuations = turn.continuationBase
	if !s.interactiveTurns.CompareAndSwap(sessionID, turn, claimed) {
		return
	}
	if h := s.continueHooks.afterClaim; h != nil {
		h()
	}
	// Everything from here on (auto_continuing, the activity state, "done",
	// starting the turn) holds the session's turn-start lock, and runs only
	// while the claimed state still owns the slot. A web prompt that took
	// the slot after the claim wins: the continuation backs off without a
	// phantom auto-continue or a done/waiting state over the user's live
	// turn. A web prompt arriving while the lock is held registers after
	// this turn started and supersedes it, never in between (where this
	// start would cancel the user's turn goroutine).
	mu := s.turnStartLock(sessionID)
	mu.Lock()
	defer mu.Unlock()
	if v, _ := s.interactiveTurns.Load(sessionID); v != claimed {
		return
	}
	// Leaves the claimed slot as a finished turn when not continuing.
	abandon := func() { claimed.close() }
	sess, err := s.store.GetSession(sessionID)
	if err != nil || sess == nil {
		abandon()
		return
	}
	broadcaster := s.manager.GetBroadcaster(sessionID)
	// The process it interrupted is gone (killed, reaped, crashed): sending
	// the continuation would spawn a new one nobody asked for.
	if !s.manager.IsInteractiveRunning(sessionID) {
		abandon()
		s.finishInteractiveTurn(sessionID, broadcaster)
		return
	}
	rounds, _, _, _ := turn.snapshot()
	next, ok := s.nextAutoContinue(sessionID, sess, broadcaster, turn.continuationBase, rounds)
	turn.setContinuations(next)
	claimed.mu.Lock()
	claimed.continuationBase = next
	claimed.continuations = next
	claimed.compactFirst = true
	claimed.mu.Unlock()
	if !ok {
		abandon()
		s.finishInteractiveTurn(sessionID, broadcaster)
		return
	}
	_ = s.store.UpdateActivityState(sessionID, "working")
	if h := s.continueHooks.beforeStart; h != nil {
		h()
	}
	s.startInteractiveTurn(sess, turnLimitContinuePrompt, nil, claimed)
}

// extractToolUseIDs returns the ids of tool_use blocks in an assistant entry.
func extractToolUseIDs(line string) []string {
	var msg struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal([]byte(line), &msg) != nil {
		return nil
	}
	var blocks []struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if json.Unmarshal(msg.Message.Content, &blocks) != nil {
		return nil
	}
	var ids []string
	for _, b := range blocks {
		if b.Type == "tool_use" && b.ID != "" {
			ids = append(ids, b.ID)
		}
	}
	return ids
}

// toolResultIDs returns the tool_use_ids answered by a user entry's
// tool_result blocks.
func toolResultIDs(content json.RawMessage) []string {
	var blocks []struct {
		Type      string `json:"type"`
		ToolUseID string `json:"tool_use_id"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return nil
	}
	var ids []string
	for _, b := range blocks {
		if b.Type == "tool_result" && b.ToolUseID != "" {
			ids = append(ids, b.ToolUseID)
		}
	}
	return ids
}

// emitNarration broadcasts and persists narration events extracted from an
// assistant transcript line. Each event goes out on the session SSE stream as
// a {"type":"narration","source":"thinking"|"tool_intent",...} message and
// into the messages table with the distinct "narration" role so /messages
// history includes it. Everything routes through managed.EmitNarration, the
// single guard point for the CLAUDE_CONTROLLER_NARRATION volume toggle.
func (s *Server) emitNarration(sessionID, line string, broadcaster *managed.Broadcaster) {
	for _, ev := range managed.ExtractNarration(line) {
		data, err := json.Marshal(ev.Payload())
		if err != nil {
			continue
		}
		managed.EmitNarration(func(payload string) {
			broadcaster.Send(payload)
			_, _ = s.store.CreateMessage(sessionID, "narration", payload, 0)
		}, string(data))
	}
}

// confirmPromptSubmission waits for transcript evidence that the typed prompt
// reached Claude (user-entry echo or assistant activity). If none appears it
// re-sends Enter — the paste text is still sitting in the input box — and
// after the retries are exhausted it surfaces a visible warning instead of
// letting the session hang silently.
func (s *Server) confirmPromptSubmission(sessionID string, turn *interactiveTurnState, procDone, turnOver <-chan struct{}, broadcaster *managed.Broadcaster) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for attempt := 0; ; attempt++ {
		deadline := time.Now().Add(promptEchoTimeout)
		for time.Now().Before(deadline) {
			select {
			case <-procDone:
				return
			case <-turnOver:
				return
			case <-ticker.C:
			}
			if turn.submitted() {
				return
			}
		}
		if attempt >= promptEchoRetries {
			break
		}
		log.Printf("session %s: prompt not confirmed after %s, re-sending Enter (attempt %d/%d)",
			sessionID, promptEchoTimeout, attempt+1, promptEchoRetries)
		_ = s.manager.SendKeys(sessionID, "\r")
	}
	warn := "Prompt submission not confirmed — the Claude TUI may be blocked by a dialog. Try Interrupt, or /clear to restart the session."
	log.Printf("session %s: %s", sessionID, warn)
	_, _ = s.store.CreateMessage(sessionID, "system", warn, 0)
	evt, _ := json.Marshal(map[string]any{"type": "system", "error": true, "message": warn})
	broadcaster.Send(string(evt))
	select {
	case turn.promptFailedCh <- struct{}{}:
	default:
	}
}

// waitForTurnEnd blocks until the Stop hook fires, the process dies, an
// AskUserQuestion is detected in the transcript, or — if the turn was
// interrupted via ESC — a fallback timer expires (the Stop hook may not fire
// on interrupts).
func (s *Server) waitForTurnEnd(sessionID string, stopCh <-chan struct{}, done <-chan struct{}, turn *interactiveTurnState, supersedeCh <-chan struct{}) turnEndReason {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	turnStart := time.Now()
	var interruptedAt time.Time
	for {
		select {
		case <-supersedeCh:
			return turnEndSuperseded
		case <-stopCh:
			return turnEndStop
		case <-done:
			return turnEndDied
		case <-turn.questionCh:
			return turnEndQuestion
		case <-turn.unknownCmdCh:
			return turnEndUnknownCommand
		case <-turn.promptFailedCh:
			return turnEndPromptFailed
		case <-ticker.C:
			s.manager.TouchInteractive(sessionID)
			_, _, _, interrupted := turn.snapshot()
			if interrupted != "" && interruptedAt.IsZero() {
				interruptedAt = time.Now()
			}
			if !interruptedAt.IsZero() && time.Since(interruptedAt) > escStopFallback {
				log.Printf("session %s: no Stop hook after interrupt, assuming turn ended", sessionID)
				return turnEndStop
			}
			if turn.slashCmd && time.Since(turnStart) > localCommandFallback {
				count, _, _, _ := turn.snapshot()
				if count == 0 {
					log.Printf("session %s: slash command completed locally (no assistant activity after %s)", sessionID, localCommandFallback)
					return turnEndLocalCommand
				}
			}
		}
	}
}

// registerPendingQuestion stores a detected AskUserQuestion, broadcasts the
// question card to the UI, and unblocks the turn loop. Duplicate detections
// of the same tool_use_id (PreToolUse hook + transcript flush at resolution)
// are dropped by the manager.
func (s *Server) registerPendingQuestion(sessionID string, pq *PendingQuestion, source string) {
	if pq.ToolUseID == "" {
		// Still surfaced (so the turn loop unblocks and the card can be
		// dismissed or answered in the TUI), but /question-respond requires a
		// tool_use_id, so it can't be answered from the web.
		log.Printf("session %s: AskUserQuestion via %s has no tool_use_id; web answers will be refused", sessionID, source)
	}
	if !s.pendingQuestions.Set(sessionID, pq) {
		return
	}
	log.Printf("session %s: AskUserQuestion detected via %s, storing pending question (tool_use_id=%s)", sessionID, source, pq.ToolUseID)
	if qData, err := json.Marshal(map[string]interface{}{
		"type":        "pending_question",
		"pending":     true,
		"tool_use_id": pq.ToolUseID,
		"questions":   pq.Questions,
		"created_at":  pq.CreatedAt,
	}); err == nil {
		s.manager.GetBroadcaster(sessionID).Send(string(qData))
	}
	if v, ok := s.interactiveTurns.Load(sessionID); ok {
		t := v.(*interactiveTurnState)
		// A question proves the prompt reached Claude even when the CLI
		// hasn't flushed the transcript yet — without this, the prompt
		// confirmer re-sends Enter and answers the dialog's default option.
		t.markPromptEchoed()
		select {
		case t.questionCh <- struct{}{}:
		default:
		}
	}
}

// hasToolResultFor reports whether a user entry's content contains a
// tool_result block for the given tool_use_id.
func hasToolResultFor(content json.RawMessage, toolUseID string) bool {
	if toolUseID == "" {
		return false
	}
	var blocks []struct {
		Type      string `json:"type"`
		ToolUseID string `json:"tool_use_id"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return false
	}
	for _, b := range blocks {
		if b.Type == "tool_result" && b.ToolUseID == toolUseID {
			return true
		}
	}
	return false
}

type pendingWorktreeOp struct {
	SessionID string
	ToolName  string // "EnterWorktree" or "ExitWorktree"
}

// detectWorktreeToolUse scans an assistant transcript entry for
// EnterWorktree/ExitWorktree tool_use blocks and records their IDs so
// the matching tool_result can update the session CWD.
func (s *Server) detectWorktreeToolUse(line, sessionID string) {
	var msg struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal([]byte(line), &msg) != nil || msg.Message.Content == nil {
		return
	}
	var blocks []struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if json.Unmarshal(msg.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if b.Type != "tool_use" || b.ID == "" {
			continue
		}
		if b.Name == "EnterWorktree" || b.Name == "ExitWorktree" {
			s.pendingWorktreeEnters.Store(b.ID, pendingWorktreeOp{
				SessionID: sessionID,
				ToolName:  b.Name,
			})
		}
	}
}

// processWorktreeResults checks user transcript entries for tool_results
// that match pending EnterWorktree/ExitWorktree calls. On a match it
// extracts the worktree path, updates the session's worktree_cwd, and
// emits a cwd_change SSE event so the frontend refreshes its file tree.
func (s *Server) processWorktreeResults(content json.RawMessage, sessionID string, broadcaster *managed.Broadcaster) {
	var blocks []struct {
		Type      string          `json:"type"`
		ToolUseID string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if b.Type != "tool_result" || b.ToolUseID == "" {
			continue
		}
		val, ok := s.pendingWorktreeEnters.LoadAndDelete(b.ToolUseID)
		if !ok {
			continue
		}
		op := val.(pendingWorktreeOp)
		if op.SessionID != sessionID {
			continue
		}

		if op.ToolName == "ExitWorktree" {
			if err := s.store.ClearWorktreeCWD(sessionID); err != nil {
				log.Printf("session %s: failed to clear worktree_cwd: %v", sessionID, err)
				continue
			}
			log.Printf("session %s: exited worktree", sessionID)
			sess, err := s.store.GetSessionByID(sessionID)
			if err == nil {
				cwdMsg := fmt.Sprintf(`{"type":"cwd_change","cwd":%s}`, jsonString(sess.CWD))
				broadcaster.Send(cwdMsg)
			}
			continue
		}

		// EnterWorktree — extract path from tool_result content
		wtPath := extractPathFromToolResult(b.Content)
		if wtPath == "" {
			log.Printf("session %s: EnterWorktree result contained no extractable path", sessionID)
			continue
		}
		if err := s.store.UpdateWorktreeCWD(sessionID, wtPath); err != nil {
			log.Printf("session %s: failed to update worktree_cwd: %v", sessionID, err)
			continue
		}
		log.Printf("session %s: entered worktree at %s", sessionID, wtPath)
		cwdMsg := fmt.Sprintf(`{"type":"cwd_change","cwd":%s}`, jsonString(wtPath))
		broadcaster.Send(cwdMsg)
	}
}

// extractPathFromToolResult tries to find an absolute directory path in a
// tool_result content field. The content may be a JSON string, an array
// of text blocks, or a nested content wrapper.
func extractPathFromToolResult(raw json.RawMessage) string {
	// Try as a plain string
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if p := findWorktreePath(text); p != "" {
			return p
		}
	}
	// Try as array of content blocks
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "text" || b.Text != "" {
				if p := findWorktreePath(b.Text); p != "" {
					return p
				}
			}
		}
	}
	return ""
}

var absPathRe = regexp.MustCompile(`(/[^\s"',;:]+)`)

// findWorktreePath extracts the first absolute filesystem path from text
// that exists as a directory.
func findWorktreePath(text string) string {
	for _, m := range absPathRe.FindAllString(text, 10) {
		m = strings.TrimRight(m, ".!?)")
		if filepath.IsAbs(m) {
			if info, err := os.Stat(m); err == nil && info.IsDir() {
				return m
			}
		}
	}
	return ""
}

func (s *Server) finishInteractiveTurn(sessionID string, broadcaster *managed.Broadcaster) {
	s.pendingQuestions.Delete(sessionID)
	_ = s.store.UpdateActivityState(sessionID, "waiting")
	broadcaster.Send(`{"type":"done","exit_code":0}`)
}

// interruptInteractiveWithCause sends a controller-originated (harness)
// interrupt and, once it reached the session, records it: a persisted
// harness_interrupt message plus a {"type":"harness_interrupt","cause":...}
// SSE event, so the web UI can show it apart from a user rejection (#410).
func (s *Server) interruptInteractiveWithCause(sessionID string, cause managed.HarnessCause) error {
	if err := s.manager.InterruptInteractiveWithCause(sessionID, cause); err != nil {
		return err
	}
	s.recordHarnessInterruptEvent(sessionID, cause)
	return nil
}

// labelDismissedToolCall handles a web message sent while an AskUserQuestion
// or relayed permission request is pending (#414). SendPrompt's ESC would
// dismiss that dialog and the CLI would record it as the user declining, so
// the dialog is dismissed here as a labeled harness interrupt instead: the
// cause is persisted, broadcast, and delivered to the model with the new
// prompt's UserPromptSubmit hook. The prompt's own ESC is then a no-op.
//
// It holds the per-session question key lock for the whole check, ESC and
// cleanup, so it can never interleave with a /question-respond delivery: a
// delivery already typing finishes first (the question is then resolved and
// nothing is dismissed), and one that starts afterwards finds the question
// gone. Once the ESC lands, the dismissed question/permission entry is
// cleared, so no stale card or permission long-poll outlives the dialog.
func (s *Server) labelDismissedToolCall(sessionID string) {
	mu := s.questionKeyLock(sessionID)
	mu.Lock()
	defer mu.Unlock()

	var question *PendingQuestion
	var permission *PendingPermission
	if s.pendingQuestions != nil {
		question = s.pendingQuestions.Get(sessionID)
	}
	if s.permissions != nil {
		permission = s.permissions.Get(sessionID)
	}
	if (question == nil && permission == nil) || !s.manager.IsInteractiveRunning(sessionID) {
		return
	}
	if err := s.interruptInteractiveWithCause(sessionID, managed.CauseMessageDismissedPrompt); err != nil {
		log.Printf("session %s: failed to dismiss pending tool call before message: %v", sessionID, err)
		return
	}
	if question != nil && s.pendingQuestions.DeleteIf(sessionID, question.ToolUseID) {
		s.manager.GetBroadcaster(sessionID).Send(`{"type":"question_cleared"}`)
	}
	if permission != nil && s.permissions.Dismiss(sessionID, permission) {
		s.manager.GetBroadcaster(sessionID).Send(`{"type":"permission_cleared"}`)
	}
}

// harnessInterrupt is the single entry point for every controller-originated
// ESC (stop button, workflow engine, workflow agent cancel). With no turn
// running the ESC is still sent, but no harness cause is recorded: there is
// no rejection to relabel, and a pending "do not retry" cause would be
// attached to the next, unrelated prompt.
func (s *Server) harnessInterrupt(sessionID string, cause managed.HarnessCause) error {
	s.cancelTurnLimitFor(sessionID, cause)
	if !s.sessionTurnActive(sessionID) {
		return s.manager.InterruptInteractive(sessionID)
	}
	return s.interruptInteractiveWithCause(sessionID, cause)
}

// recordHarnessInterruptEvent persists and broadcasts a harness interrupt.
// The row's content is structured JSON {"cause","message"} (the SSE event
// minus its type), so clients read the cause without parsing prose.
func (s *Server) recordHarnessInterruptEvent(sessionID string, cause managed.HarnessCause) {
	// A permission timeout sends no ESC: it denies one tool call.
	verb := "Interrupted"
	if cause == managed.CausePermissionTimeout {
		verb = "Denied"
	}
	message := fmt.Sprintf("%s by the claude-controller harness (%s): %s", verb, cause, cause.Description())
	content, _ := json.Marshal(map[string]string{
		"cause":   string(cause),
		"message": message,
	})
	_, _ = s.store.CreateMessage(sessionID, "harness_interrupt", string(content), 0)
	eventJSON, _ := json.Marshal(map[string]string{
		"type":    "harness_interrupt",
		"cause":   string(cause),
		"message": message,
	})
	s.manager.GetBroadcaster(sessionID).Send(string(eventJSON))
}

// sessionTurnActive reports whether the session has a turn running: its
// persisted activity state is "working" or "input_needed", or a relayed
// permission request or AskUserQuestion is pending. A pending tool call is
// exactly where an ESC becomes the CLI's "user does not want to proceed"
// rejection, so it counts as an active turn (#410 review round 3).
func (s *Server) sessionTurnActive(sessionID string) bool {
	if s.permissions != nil && s.permissions.Get(sessionID) != nil {
		return true
	}
	if s.pendingQuestions != nil && s.pendingQuestions.Get(sessionID) != nil {
		return true
	}
	sess, err := s.store.GetSession(sessionID)
	if err != nil || sess == nil {
		return false
	}
	return sess.ActivityState == "working" || sess.ActivityState == "input_needed"
}
