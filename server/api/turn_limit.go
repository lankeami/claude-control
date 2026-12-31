package api

import (
	"encoding/json"
	"log"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// Turn-limit state machine for interactive managed sessions.
//
// interactiveTurnState (managed_interactive.go) carries the fields; this file
// holds every transition of the turn-limit ones. Who moves what:
//
//	event                              limitPending       interruptedFor
//	---------------------------------  -----------------  ---------------------------------
//	limit round proven tool-free       stays false        "" -> max_turns, ESC now
//	limit round may call tools         false -> true      unchanged (ESC held)
//	  (onTranscriptLine)
//	last held tool_result              true -> false      "" -> max_turns, ESC now
//	  (resolvePendingTools)
//	next model round starts            true -> false      "" -> max_turns, ESC now
//	  (onTranscriptLine)
//	hold outlives turnLimitHoldMax     true -> false      "" -> max_turns, ESC now
//	  (expireLimitHold)
//	turn-limit ESC fails               unchanged          max_turns -> "" (no limit stop)
//	  (interruptForTurnLimit)
//	other controller interrupt         -> false           "" -> cause; max_turns -> cause
//	  (cancelTurnLimitFor)                                  only for a user-initiated stop
//	kill / clear / resume / delete     -> false           -> teardown:<reason>
//	  (abandonInteractiveTurn)
//	that ESC / teardown fails          restored           restored
//	  (turnLimitUndo.restore)
//
// Every path that drops a hold also stops its timer (clearHoldLocked).
//
// Only interruptedFor == max_turns lets a turn auto-continue: the controller
// turn loop does it for its own turns, continueAfterInternalTurnLimit for a
// turn the CLI started itself (transcriptTurn opens it, endCLIInternalTurn
// ends it on its Stop hook).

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

// expireLimitHold ends hold gen when it is still pending, the turn is still
// open and it has not been interrupted otherwise. It returns when the hold
// started and the tool ids it was still waiting for (for the log line), and
// true when the ESC should be sent now.
func (t *interactiveTurnState) expireLimitHold(gen int) (time.Time, []string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || !t.limitPending || t.limitGen != gen || t.interruptedFor != "" {
		return time.Time{}, nil, false
	}
	ids := make([]string, 0, len(t.pendingToolIDs))
	for id := range t.pendingToolIDs {
		ids = append(ids, id)
	}
	t.clearHoldLocked()
	t.interruptedFor = interruptedTurnLimit
	return t.limitSince, ids, true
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
	t.clearHoldLocked()
	t.interruptedFor = interruptedTurnLimit
	return true
}

// clearHoldLocked drops a held turn-limit ESC and stops its turnLimitHoldMax
// timer: every path that ends a hold goes through here, so a timer can only
// fire for a hold that is still pending. t.mu must be held.
func (t *interactiveTurnState) clearHoldLocked() {
	t.limitPending = false
	t.pendingToolIDs = nil
	if t.limitTimer != nil {
		t.limitTimer.Stop()
		t.limitTimer = nil
	}
}

// turnLimitUndo is what a controller interrupt or a teardown took off a turn
// before its ESC or teardown ran (the held limit and the previous
// interruptedFor), so a failed ESC or teardown can put it back: the model
// was never interrupted, and the turn limit must stay in force.
type turnLimitUndo struct {
	turn            *interactiveTurnState
	prevWhy, setWhy string
	pending         bool
	toolIDs         map[string]bool
	timer           *time.Timer
	gen             int
}

// takeLimitLocked drops the held limit, sets interruptedFor to why and
// returns how to undo both. t.mu must be held.
func (t *interactiveTurnState) takeLimitLocked(why string) *turnLimitUndo {
	u := &turnLimitUndo{
		turn: t, prevWhy: t.interruptedFor, setWhy: why,
		pending: t.limitPending, toolIDs: t.pendingToolIDs, timer: t.limitTimer, gen: t.limitGen,
	}
	t.clearHoldLocked()
	t.interruptedFor = why
	return u
}

// restore puts back what takeLimitLocked removed: the previous
// interruptedFor and, for a held limit, the hold with its deadline timer
// re-armed for the time it had left. Nothing is restored when the turn moved
// on since (closed, interrupted otherwise, or a new hold). Nil-safe.
func (u *turnLimitUndo) restore() {
	if u == nil {
		return
	}
	t := u.turn
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.interruptedFor != u.setWhy || t.limitPending || t.limitGen != u.gen {
		return
	}
	t.interruptedFor = u.prevWhy
	if !u.pending {
		return
	}
	t.limitPending = true
	t.pendingToolIDs = u.toolIDs
	if t.pendingToolIDs == nil {
		t.pendingToolIDs = make(map[string]bool)
	}
	if u.timer != nil {
		// Reset re-runs an AfterFunc timer's func; expireLimitHold's gen
		// check still applies.
		u.timer.Reset(max(turnLimitHoldMax-time.Since(t.limitSince), 0))
		t.limitTimer = u.timer
	}
}

// cancelTurnLimitFor records a controller interrupt other than the turn limit
// on the current turn's interruptedFor (the first harness cause to interrupt
// the turn is kept, and it arms escStopFallback), and makes it win over the
// turn limit. A held turn-limit ESC is dropped: the ESC being sent now rejects
// the running tool, and that rejected tool_result must not release the held
// ESC or start an auto-continue. A stop someone asked for (stop button,
// workflow cancel) also replaces a turn-limit ESC already sent ("max_turns"),
// so the turn loop never auto-continues over it; an automatic cause (workflow
// timeout) leaves "max_turns" in place. The returned undo (nil when nothing
// changed) restores the turn when the ESC then fails to reach the PTY.
func (s *Server) cancelTurnLimitFor(sessionID string, cause managed.HarnessCause) *turnLimitUndo {
	if cause == managed.CauseTurnLimit || cause == managed.CausePermissionTimeout {
		return nil
	}
	v, ok := s.interactiveTurns.Load(sessionID)
	if !ok {
		return nil
	}
	t := v.(*interactiveTurnState)
	t.mu.Lock()
	defer t.mu.Unlock()
	why := t.interruptedFor
	if why == "" || (why == interruptedTurnLimit && cause.UserInitiated()) {
		why = string(cause)
	}
	return t.takeLimitLocked(why)
}

// teardownSession tears down a session's process for kill, clear, resume or
// delete. The current turn is marked torn down first, so no auto-continue
// (the turn loop's, or a CLI-internal turn's continuation waiting for its
// turn to end) sends a prompt afterwards: that prompt would spawn a new
// claude process for a session the user just stopped. When the teardown
// fails the process keeps running, so the turn is restored (held limit,
// interruptedFor). Once it succeeded, a CLI-internal turn is closed, which
// wakes a continuation waiting on it; a controller turn's loop closes its
// own turn.
func (s *Server) teardownSession(sessionID string, timeout time.Duration, reason string) error {
	undo := s.abandonInteractiveTurn(sessionID, reason)
	if err := s.manager.TeardownWithReason(sessionID, timeout, reason); err != nil {
		undo.restore()
		return err
	}
	if undo != nil && undo.turn.internal {
		undo.turn.close()
	}
	return nil
}

// abandonInteractiveTurn marks the session's current turn as torn down: it
// drops a held turn-limit ESC and replaces interruptedFor, so nothing
// auto-continues it. It returns how to undo that (nil with no turn).
func (s *Server) abandonInteractiveTurn(sessionID, reason string) *turnLimitUndo {
	v, ok := s.interactiveTurns.Load(sessionID)
	if !ok {
		return nil
	}
	t := v.(*interactiveTurnState)
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.takeLimitLocked(interruptedTeardownPrefix + reason)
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
