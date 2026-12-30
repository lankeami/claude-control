package managed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

var ErrInteractiveUnsupported = errors.New("interactive managed mode is not supported on this platform; set MANAGED_MODE=print")
var ErrPromptNotConfirmed = errors.New("prompt delivery not confirmed")

// interactiveCommands lists base commands that require interactive stdin input
// and cannot work properly in a managed PTY session.
var interactiveCommands = map[string]bool{
	// Cloud CLI interactive setup
	"aws configure": true,
	// Remote shells
	"ssh":    true,
	"telnet": true,
	"ftp":    true,
	"sftp":   true,
	// Password / credential prompts
	"passwd": true,
	// Interactive interpreters (bare invocation = REPL)
	"python":    true,
	"python3":   true,
	"node":      true,
	"irb":       true,
	"mongo":     true,
	"redis-cli": true,
	// Editors and pagers
	"vim":   true,
	"nano":  true,
	"less":  true,
	"vi":    true,
	"emacs": true,
	// System monitors
	"top":  true,
	"htop": true,
}

// interactiveFlagPatterns lists flags that make an otherwise safe command
// interactive (e.g. mysql -p prompts for a password).
var interactiveFlagPatterns = map[string][]string{
	"mysql": {"-p"},
	"psql":  {"-W"},
	"sudo":  {"-S"},
}

// IsInteractiveCommand returns true when cmd looks like it will require
// interactive stdin input (password prompts, REPLs, remote shells, editors)
// that cannot work in a managed PTY session. Used to warn the user before
// or instead of running the command.
func IsInteractiveCommand(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}

	fields := strings.Fields(cmd)
	base := fields[0]

	// Check exact multi-word commands first (e.g. "aws configure").
	if len(fields) >= 2 {
		twoWord := fields[0] + " " + fields[1]
		if interactiveCommands[twoWord] {
			return true
		}
	}

	// For interpreters (python, node, etc.), a bare invocation or one with
	// only flags (no script/file argument or -c/-e inline code) is a REPL.
	if interactiveCommands[base] {
		switch base {
		case "python", "python3", "node", "irb":
			// If there's a -c, -e, or a script argument, it's not a REPL.
			for _, arg := range fields[1:] {
				if arg == "-c" || arg == "-e" {
					return false
				}
				// A positional argument (not a flag) = script file.
				if !strings.HasPrefix(arg, "-") {
					return false
				}
			}
			return true
		default:
			return true
		}
	}

	// Check flag-based patterns (e.g. mysql -p).
	if flags, ok := interactiveFlagPatterns[base]; ok {
		for _, flag := range flags {
			for _, arg := range fields[1:] {
				// Match flag exactly, or flag as a prefix (e.g. "-p" in "-proot"
				// means password is inline, but bare "-p" is interactive). For
				// mysql -p specifically, bare "-p" is interactive but "-p''" or
				// "-pPASSWORD" is not. However, we also need to handle -e which
				// means the command has an inline query and may not be interactive
				// if combined with inline password.
				if arg == flag {
					// Bare flag: check that there isn't an -e inline query
					// that would make it non-interactive.
					if base == "mysql" && flag == "-p" {
						hasInlineQuery := false
						for _, a := range fields[1:] {
							if a == "-e" || strings.HasPrefix(a, "-e'") || strings.HasPrefix(a, "-e\"") {
								hasInlineQuery = true
								break
							}
						}
						if hasInlineQuery {
							continue
						}
					}
					return true
				}
			}
		}
	}

	return false
}

// InteractiveOpts configures a long-lived interactive Claude Code process.
type InteractiveOpts struct {
	Args []string // claude CLI args (no -p)
	CWD  string
	// OnTranscriptLine is called for each raw transcript JSONL line appended
	// after the process spawned (older entries are filtered by timestamp).
	OnTranscriptLine func(line string)
	// OnWorkflowEvent is called with a marshaled WorkflowRunSnapshot whenever
	// a Workflow tool run under this session changes state.
	OnWorkflowEvent func(line string)
	// OnDialogStuck is called when the watchdog detects a blocking TUI dialog
	// that could not be auto-accepted. The argument is the sanitized PTY ring
	// buffer content for diagnostics. If nil, the stuck condition is only logged.
	OnDialogStuck func(ptyOutput string)
}

// InteractiveProc is a persistent interactive Claude Code process driven via PTY.
type InteractiveProc struct {
	Cmd          *exec.Cmd
	PTY          *os.File
	Done         chan struct{}
	ExitCode     int
	SpawnedAt    time.Time
	LastActivity time.Time

	opts InteractiveOpts

	mu                sync.Mutex
	tailStarted       bool
	tailPath          string
	tailCancel        context.CancelFunc
	stopCh            chan struct{}
	lastOutput        []byte
	outTotal          int64
	lastOutputAt      time.Time
	readyDone         bool
	trustAnswered     bool
	trustAnsweredAt   time.Time
	trustSeen         bool      // sticky: set when ANY PTY read contains trust dialog text (survives ring buffer eviction)
	lastTrustRenderAt time.Time // when trust dialog text last appeared in a PTY read (a render after Enter = keystrokes rejected)
	trustAcceptDone   bool      // the slow accept goroutine has finished (successfully or not)
	splashDismissed   bool
	dialogsCleared    bool
	dialogStuck       bool // set by the watchdog when the trust dialog can't be cleared

	sendMu           sync.Mutex
	lastSendOutTotal int64
}

const ptyRingSize = 8 * 1024

// Readiness tuning for the first prompt after spawn. The TUI takes a few
// seconds to boot; typing into it earlier loses the prompt. Variables so
// tests can shorten them.
var (
	interactiveReadyQuiescence = 600 * time.Millisecond
	interactiveReadyTimeout    = 15 * time.Second
	interactiveReadyPoll       = 25 * time.Millisecond

	sendPromptConfirmTimeout = 3 * time.Second
	sendPromptConfirmPoll    = 25 * time.Millisecond

	// dialogGracePeriod is how long after spawn SendPrompt will poll for
	// blocking TUI dialogs (trust-this-folder) before injecting the prompt.
	// Variable so tests can tune it.
	dialogGracePeriod = 5 * time.Second

	// transcriptReadyTimeout is how long awaitDialogsCleared waits for
	// transcript tailing to start after a trust dialog is auto-accepted.
	// The SessionStart hook fires after trust acceptance and delivers the
	// transcript path; without this wait the prompt races the hook and the
	// response is written before tailing begins, so it's never relayed.
	transcriptReadyTimeout = 10 * time.Second

	// dialogStuckTimeout is how long the watchdog waits after spawn before
	// checking whether the CLI completed startup (transcript tailing running).
	dialogStuckTimeout = 10 * time.Second

	// dialogStuckGrace is how much longer the watchdog allows the slow trust
	// accept attempts to keep retrying before declaring the dialog stuck.
	dialogStuckGrace = 60 * time.Second

	// dialogTailGrace is the final wait for transcript tailing to begin after
	// the accept attempts finish, before the watchdog declares the dialog stuck.
	dialogTailGrace = 5 * time.Second

	// trustAttemptSettle is the pause before each trust-accept attempt's
	// keystrokes. Claude Code 2.1+ guards the trust dialog against synthetic
	// input: keystrokes arriving too soon after the dialog renders are
	// discarded and the selection resets to "No, exit" (verified against CLI
	// 2.1.326). The first attempt uses timing proven to pass that guard;
	// later attempts escalate in case the machine is slow. The gap between
	// down-arrow and Enter is half the settle time.
	trustAttemptSettle = []time.Duration{3 * time.Second, 5 * time.Second, 8 * time.Second}

	// trustVerifyWait is how long after sending Enter to watch for a dialog
	// re-render (= the CLI rejected the keystrokes) before treating the
	// attempt as accepted.
	trustVerifyWait = 2500 * time.Millisecond
	trustVerifyPoll = 50 * time.Millisecond
)

// LastOutput returns the most recent raw PTY output (up to 8KB), useful for
// error reporting when the process dies unexpectedly.
func (p *InteractiveProc) LastOutput() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.lastOutput)
}

// IsDialogStuck returns true if the watchdog detected a blocking TUI dialog
// that could not be auto-accepted.
func (p *InteractiveProc) IsDialogStuck() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dialogStuck
}

// TrustSeen returns true if trust dialog text was detected in any PTY read.
func (p *InteractiveProc) TrustSeen() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.trustSeen
}

func (p *InteractiveProc) appendOutput(data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if containsTrustDialog(string(data)) {
		p.trustSeen = true
		p.lastTrustRenderAt = time.Now()
	}
	p.lastOutput = append(p.lastOutput, data...)
	if len(p.lastOutput) > ptyRingSize {
		p.lastOutput = p.lastOutput[len(p.lastOutput)-ptyRingSize:]
	}
	p.outTotal += int64(len(data))
	p.lastOutputAt = time.Now()
}

// autoHandleDialogs checks the ring buffer for known blocking TUI dialogs
// (trust-this-folder, welcome splash) and auto-dismisses them. Called from
// the PTY drain goroutine on each read so dialogs are handled immediately,
// regardless of whether waitReady has run or already completed. Uses the
// same trustAnswered/splashDismissed flags as waitReady to prevent
// double-sending.
func (p *InteractiveProc) autoHandleDialogs(sessionID string) {
	p.mu.Lock()
	ring := string(p.lastOutput)
	answered := p.trustAnswered
	seen := p.trustSeen
	splashed := p.splashDismissed
	p.mu.Unlock()

	if !answered && (containsTrustDialog(ring) || seen) {
		p.acceptTrustDialog(sessionID)
		return
	}

	if !splashed && containsWelcomeSplash(ring) {
		p.mu.Lock()
		if !p.splashDismissed {
			p.splashDismissed = true
			p.mu.Unlock()
			log.Printf("session %s: welcome splash detected (drain), dismissing", sessionID)
			p.PTY.Write([]byte("\x1b"))
		} else {
			p.mu.Unlock()
		}
	}
}

var ansiSeq = regexp.MustCompile(`\x1b\[[0-9;?>]*[a-zA-Z]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][0-9A-Z]|\x1b.`)

// compactTerminalText strips ANSI escape sequences and all whitespace so
// dialog text can be matched even when the TUI interleaves styling or cursor
// movement mid-phrase.
func compactTerminalText(s string) string {
	s = ansiSeq.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func containsTrustDialog(out string) bool {
	c := compactTerminalText(out)
	// Match several known wordings of the trust prompt across Claude Code versions:
	//   "Yes, I trust this folder"       → trustthisfolder
	//   "Do you trust the files"          → Doyoutrustthefiles
	//   "trust this project"              → trustthisproject
	//   "Do you trust this workspace"     → trustthisworkspace
	//   "Do you want to trust"            → Doyouwanttotrust
	return strings.Contains(c, "trustthisfolder") ||
		strings.Contains(c, "Doyoutrustthefiles") ||
		strings.Contains(c, "trustthisproject") ||
		strings.Contains(c, "trustthisworkspace") ||
		strings.Contains(c, "Doyouwanttotrust")
}

func containsWelcomeSplash(out string) bool {
	c := compactTerminalText(out)
	return strings.Contains(c, "Welcomeback") || strings.Contains(c, "What'snew")
}

// acceptTrustDialog selects "Yes, I trust this folder" on the trust dialog.
// Claude Code 2.1+ rejects keystrokes arriving too quickly after the dialog
// renders (anti-injection guard): the selection silently resets to "No, exit"
// and the dialog stays up forever. Each attempt therefore settles, sends
// down-arrow + Enter at human-ish speed, then watches for a dialog re-render
// (= the keystrokes were rejected) before retrying slower. Runs in its own
// goroutine so the PTY drain loop is never blocked; the first caller wins.
func (p *InteractiveProc) acceptTrustDialog(sessionID string) {
	p.mu.Lock()
	if p.trustAnswered {
		p.mu.Unlock()
		return
	}
	p.trustAnswered = true
	p.trustAnsweredAt = time.Now()
	p.mu.Unlock()
	log.Printf("session %s: trust dialog detected, auto-accepting (anti-injection-guard timing)", sessionID)

	go func() {
		defer func() {
			p.mu.Lock()
			p.trustAcceptDone = true
			p.mu.Unlock()
		}()
		for i, settle := range trustAttemptSettle {
			select {
			case <-p.Done:
				return
			default:
			}
			time.Sleep(settle)
			p.PTY.Write([]byte("\x1b[B")) // move selection from "No, exit" to "Yes, I trust this folder"
			time.Sleep(settle / 2)
			enterAt := time.Now()
			p.PTY.Write([]byte("\r"))
			p.mu.Lock()
			p.trustAnsweredAt = enterAt
			p.mu.Unlock()

			rejected := false
			deadline := time.Now().Add(trustVerifyWait)
			for time.Now().Before(deadline) {
				p.mu.Lock()
				tailing := p.tailStarted
				rerender := p.lastTrustRenderAt.After(enterAt)
				p.mu.Unlock()
				if tailing {
					log.Printf("session %s: trust dialog accepted (attempt %d)", sessionID, i+1)
					return
				}
				if rerender {
					rejected = true
					break
				}
				time.Sleep(trustVerifyPoll)
			}
			if !rejected {
				log.Printf("session %s: trust dialog accept sent, no re-render (attempt %d)", sessionID, i+1)
				return
			}
			log.Printf("session %s: trust dialog rejected the accept keystrokes (attempt %d/%d), retrying slower", sessionID, i+1, len(trustAttemptSettle))
		}
		log.Printf("session %s: trust dialog still up after %d accept attempts", sessionID, len(trustAttemptSettle))
	}()
}

// waitReady blocks until the TUI looks ready for input: the process has
// produced output and then gone quiet. Auto-accepts the folder trust dialog
// and dismisses the post-update "Welcome back" splash screen. Gives up at
// interactiveReadyTimeout and proceeds best-effort. Sticky per process —
// only the first prompt after spawn pays this wait.
func (p *InteractiveProc) waitReady(sessionID string) {
	p.mu.Lock()
	if p.readyDone {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	deadline := time.Now().Add(interactiveReadyTimeout)
	for {
		select {
		case <-p.Done:
			return
		default:
		}

		p.mu.Lock()
		total, last := p.outTotal, p.lastOutputAt
		ring := string(p.lastOutput)
		answered := p.trustAnswered
		seen := p.trustSeen
		p.mu.Unlock()

		if !answered && (containsTrustDialog(ring) || seen) {
			p.acceptTrustDialog(sessionID)
			time.Sleep(interactiveReadyPoll)
			continue
		}

		p.mu.Lock()
		splashed := p.splashDismissed
		p.mu.Unlock()
		if !splashed && containsWelcomeSplash(ring) {
			log.Printf("session %s: welcome splash detected, dismissing", sessionID)
			p.PTY.Write([]byte("\x1b"))
			p.mu.Lock()
			p.splashDismissed = true
			p.mu.Unlock()
			time.Sleep(interactiveReadyPoll)
			continue
		}

		if total > 0 && time.Since(last) >= interactiveReadyQuiescence {
			break
		}
		if time.Now().After(deadline) {
			log.Printf("session %s: TUI not quiescent after %s, sending prompt anyway", sessionID, interactiveReadyTimeout)
			break
		}
		time.Sleep(interactiveReadyPoll)
	}
	p.mu.Lock()
	p.readyDone = true
	p.mu.Unlock()
}

// EnsureInteractive returns the session's running interactive process, or
// spawns a new one under a PTY.

// preTrustDirectory writes hasTrustDialogAccepted for the given directory
// so the trust dialog never appears. Uses EvalSymlinks because the CLI
// resolves symlinks before looking up the project key. Best-effort.
//
// claudeEnv is the extra environment appended to spawned CLI processes
// (cfg.ClaudeEnv, from the CLAUDE_ENV setting). It takes precedence over the
// server's own environment because exec appends it after os.Environ(), so a
// CLAUDE_CONFIG_DIR in it is what the spawned CLI actually reads. Writing to
// any other config file silently fails to pre-trust the directory.
func preTrustDirectory(cwd string, claudeEnv []string) {
	resolved := cwd
	if r, err := filepath.EvalSymlinks(cwd); err == nil {
		resolved = r
	}

	configDir := ""
	for _, e := range claudeEnv {
		if v, ok := strings.CutPrefix(e, "CLAUDE_CONFIG_DIR="); ok {
			configDir = strings.TrimSpace(v)
		}
	}
	if configDir == "" {
		configDir = os.Getenv("CLAUDE_CONFIG_DIR")
	}
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		configDir = filepath.Join(home, ".claude")
	}
	configPath := filepath.Join(configDir, ".claude.json")

	var config map[string]interface{}
	data, err := os.ReadFile(configPath)
	if err != nil {
		config = map[string]interface{}{}
	} else if json.Unmarshal(data, &config) != nil {
		return
	}

	projects, _ := config["projects"].(map[string]interface{})
	if projects == nil {
		projects = map[string]interface{}{}
	}
	proj, _ := projects[resolved].(map[string]interface{})
	if proj == nil {
		proj = map[string]interface{}{}
	}
	if proj["hasTrustDialogAccepted"] == true {
		return
	}
	proj["hasTrustDialogAccepted"] = true
	projects[resolved] = proj
	config["projects"] = projects

	out, err := json.Marshal(config)
	if err != nil {
		return
	}
	if err := os.WriteFile(configPath, out, 0600); err != nil {
		log.Printf("preTrustDirectory: failed to write %s: %v", configPath, err)
	} else {
		log.Printf("preTrustDirectory: trusted %s in %s", resolved, configPath)
	}
}

func (m *Manager) EnsureInteractive(sessionID string, opts InteractiveOpts) (*InteractiveProc, error) {
	mu := m.sessionMutex(sessionID)
	mu.Lock()
	defer mu.Unlock()

	m.mu.Lock()
	if proc, ok := m.iprocs[sessionID]; ok {
		proc.LastActivity = time.Now()
		m.mu.Unlock()
		return proc, nil
	}
	cfg := m.cfg
	m.mu.Unlock()

	preTrustDirectory(opts.CWD, cfg.ClaudeEnv)

	args := append(append([]string{}, cfg.ClaudeArgs...), opts.Args...)
	cmd := exec.Command(cfg.ClaudeBin, args...)
	cmd.Dir = opts.CWD
	cmd.Env = append(cleanEnvForChild(), cfg.ClaudeEnv...)
	cmd.Env = append(cmd.Env, "CLAUDE_CONTROLLER_MANAGED=1", "TERM=xterm-256color")

	ptmx, err := startPTY(cmd)
	if err != nil {
		return nil, fmt.Errorf("start pty: %w", err)
	}

	now := time.Now()
	proc := &InteractiveProc{
		Cmd:          cmd,
		PTY:          ptmx,
		Done:         make(chan struct{}),
		SpawnedAt:    now,
		LastActivity: now,
		opts:         opts,
		stopCh:       make(chan struct{}, 4),
	}

	m.mu.Lock()
	m.iprocs[sessionID] = proc
	m.mu.Unlock()

	// Drain PTY output continuously — the child blocks if the master fills up.
	// After each read, check for blocking TUI dialogs (trust-this-folder,
	// welcome splash) and auto-dismiss them immediately so the session doesn't
	// hang even if waitReady has already declared quiescence.
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				proc.appendOutput(buf[:n])
				proc.autoHandleDialogs(sessionID)
			}
			if err != nil {
				return
			}
		}
	}()

	// Watchdog: if transcript tailing hasn't started within dialogStuckTimeout,
	// the CLI never completed startup (e.g. a blocking dialog). The slow trust
	// accept goroutine may still be retrying, so give it up to dialogStuckGrace
	// to finish before declaring the dialog stuck and reporting it. ESC is
	// never sent at a trust dialog — ESC means "cancel" there and exits the CLI.
	go func() {
		select {
		case <-time.After(dialogStuckTimeout):
		case <-proc.Done:
			return
		}
		deadline := time.Now().Add(dialogStuckGrace)
		for time.Now().Before(deadline) {
			select {
			case <-proc.Done:
				return
			default:
			}
			proc.mu.Lock()
			tailing := proc.tailStarted
			seen := proc.trustSeen
			acceptDone := proc.trustAcceptDone
			proc.mu.Unlock()
			if tailing {
				return
			}
			if !seen || acceptDone {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		// A successful accept still needs the SessionStart hook to fire before
		// tailing starts — allow a short grace before declaring stuck.
		tailGrace := time.Now().Add(dialogTailGrace)
		for time.Now().Before(tailGrace) {
			proc.mu.Lock()
			tailing := proc.tailStarted
			proc.mu.Unlock()
			if tailing {
				return
			}
			select {
			case <-proc.Done:
				return
			default:
			}
			time.Sleep(200 * time.Millisecond)
		}
		proc.mu.Lock()
		if proc.tailStarted {
			proc.mu.Unlock()
			return
		}
		proc.dialogStuck = true
		seen := proc.trustSeen
		ring := compactTerminalText(string(proc.lastOutput))
		rawRing := string(proc.lastOutput)
		proc.mu.Unlock()
		log.Printf("session %s: watchdog: dialog stuck (trustSeen=%v), ring buffer (compact): %q", sessionID, seen, ring)
		if opts.OnDialogStuck != nil {
			sanitized := ansiSeq.ReplaceAllString(rawRing, "")
			opts.OnDialogStuck(sanitized)
		}
	}()

	go func() {
		cmd.Wait()
		if cmd.ProcessState != nil {
			proc.ExitCode = cmd.ProcessState.ExitCode()
		}
		proc.mu.Lock()
		ring := string(proc.lastOutput)
		if proc.tailCancel != nil {
			proc.tailCancel()
		}
		proc.mu.Unlock()
		log.Printf("session %s: process exited (code %d), last PTY output:\n%s", sessionID, proc.ExitCode, ring)
		ptmx.Close()
		m.mu.Lock()
		if m.iprocs[sessionID] == proc {
			delete(m.iprocs, sessionID)
		}
		m.mu.Unlock()
		close(proc.Done)
	}()

	return proc, nil
}

// TouchInteractive marks the session's interactive process as recently active
// so the idle reaper doesn't kill it while a turn is in flight.
func (m *Manager) TouchInteractive(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if proc, ok := m.iprocs[sessionID]; ok {
		proc.LastActivity = time.Now()
	}
}

// MarkInteractiveRequest records that a new user message is about to be
// handled for the session. It takes the per-session lock (issue #390), so:
//
//   - if the idle reaper has not yet re-checked the session, the touch keeps
//     the process alive and the reap is skipped; and
//   - if a reap is already in progress, it blocks until the shutdown and the
//     reap callback (idle reset, reap notice) have finished, so the caller's
//     own state writes ("working", the user message) always land after them.
func (m *Manager) MarkInteractiveRequest(sessionID string) {
	mu := m.sessionMutex(sessionID)
	mu.Lock()
	defer mu.Unlock()
	m.TouchInteractive(sessionID)
}

func (m *Manager) getInteractive(sessionID string) *InteractiveProc {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.iprocs[sessionID]
}

func (m *Manager) IsInteractiveRunning(sessionID string) bool {
	return m.getInteractive(sessionID) != nil
}

// GetInteractiveOutput returns the last PTY output ring buffer (stripped of ANSI)
// for the given session. Used for debugging.
func (m *Manager) GetInteractiveOutput(sessionID string) string {
	proc := m.getInteractive(sessionID)
	if proc == nil {
		return ""
	}
	return proc.LastOutput()
}

// awaitDialogsCleared gives the CLI a grace period after spawn for blocking
// TUI dialogs (trust-this-folder, welcome splash) to appear and be auto-
// dismissed before the first prompt is injected. Without this, a prompt
// written during the gap between quiescence and dialog appearance gets
// consumed by the dialog and never reaches the main input, wedging the
// session. Sticky: only the first prompt after spawn pays this wait.
//
// Crucially, the wait only applies when the CLI is quiet — if the process is
// actively producing output, the drain goroutine's autoHandleDialogs will
// catch any dialog in real time, so we proceed immediately.
func (p *InteractiveProc) awaitDialogsCleared(sessionID string) {
	p.mu.Lock()
	if p.dialogsCleared {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	grace := p.SpawnedAt.Add(dialogGracePeriod)
	if time.Now().After(grace) {
		p.mu.Lock()
		p.dialogsCleared = true
		p.mu.Unlock()
		return
	}

	for time.Now().Before(grace) {
		select {
		case <-p.Done:
			return
		default:
		}

		p.mu.Lock()
		answered := p.trustAnswered
		answeredAt := p.trustAnsweredAt
		ring := string(p.lastOutput)
		last := p.lastOutputAt
		p.mu.Unlock()

		p.mu.Lock()
		seen := p.trustSeen
		stuck := p.dialogStuck
		p.mu.Unlock()

		// If the watchdog has flagged the dialog as stuck, stop waiting —
		// proceed best-effort so SendPrompt can at least try.
		if stuck {
			log.Printf("session %s: dialog stuck, proceeding best-effort", sessionID)
			break
		}

		// Trust dialog is visible but not yet auto-accepted — wait for
		// the drain goroutine's autoHandleDialogs to send Enter.
		if !answered && (containsTrustDialog(ring) || seen) {
			log.Printf("session %s: trust dialog visible, waiting for auto-accept before prompt", sessionID)
			for time.Now().Before(grace) {
				p.mu.Lock()
				answered = p.trustAnswered
				answeredAt = p.trustAnsweredAt
				p.mu.Unlock()
				if answered {
					break
				}
				time.Sleep(interactiveReadyPoll)
			}
		}

		// Trust dialog was just handled — wait for the CLI to produce
		// post-acceptance output and go quiet so we don't inject the
		// prompt into a transitional state.
		if answered {
			log.Printf("session %s: trust dialog accepted, waiting for post-acceptance quiescence", sessionID)
			for time.Now().Before(grace) {
				p.mu.Lock()
				lastNow := p.lastOutputAt
				p.mu.Unlock()
				if lastNow.After(answeredAt) && time.Since(lastNow) >= interactiveReadyQuiescence {
					break
				}
				time.Sleep(interactiveReadyPoll)
			}
			// The trust dialog blocks before the SessionStart hook fires,
			// so transcript tailing hasn't started yet. Wait for it before
			// injecting the prompt — otherwise the response lands in the
			// transcript before tailing begins and is never relayed to the UI.
			log.Printf("session %s: waiting for transcript tailing to start", sessionID)
			deadline := time.Now().Add(transcriptReadyTimeout)
			for time.Now().Before(deadline) {
				select {
				case <-p.Done:
					return
				default:
				}
				p.mu.Lock()
				ready := p.tailStarted
				p.mu.Unlock()
				if ready {
					log.Printf("session %s: transcript tailing ready", sessionID)
					break
				}
				time.Sleep(interactiveReadyPoll)
			}
			break
		}

		// No dialog visible. If the CLI is actively producing output, the
		// drain goroutine will catch any dialog in real time — proceed
		// immediately instead of blocking on the full grace period.
		if !last.IsZero() && time.Since(last) < interactiveReadyQuiescence {
			break
		}

		// CLI is quiet and within the grace period — keep polling for
		// a dialog that might appear after a delayed config load.
		time.Sleep(interactiveReadyPoll)
	}

	p.mu.Lock()
	p.dialogsCleared = true
	p.mu.Unlock()
}

// SendPrompt types a prompt into the interactive session using bracketed
// paste (so multi-line text isn't interpreted as separate submissions),
// followed by Enter. Serialized per-process to prevent PTY buffer
// concatenation. Returns ErrPromptNotConfirmed if the CLI does not
// produce any output within sendPromptConfirmTimeout.
func (m *Manager) SendPrompt(sessionID, text string) error {
	proc := m.getInteractive(sessionID)
	if proc == nil {
		return fmt.Errorf("no interactive process for session %s", sessionID)
	}
	proc.LastActivity = time.Now()
	proc.waitReady(sessionID)
	proc.awaitDialogsCleared(sessionID)

	proc.sendMu.Lock()
	defer proc.sendMu.Unlock()

	// Detect unconsumed input from a previous send: if outTotal hasn't
	// changed since the last write, the CLI never read the previous prompt.
	proc.mu.Lock()
	stale := proc.lastSendOutTotal > 0 && proc.outTotal == proc.lastSendOutTotal
	proc.mu.Unlock()
	if stale {
		log.Printf("session %s: stale input detected, clearing input line", sessionID)
		proc.PTY.Write([]byte("\x1b"))
		time.Sleep(30 * time.Millisecond)
		proc.PTY.Write([]byte("\x15")) // Ctrl-U kill-line
		time.Sleep(30 * time.Millisecond)
	}

	// ESC: closes any leftover TUI overlay. Not a harness interrupt: the
	// prompt is only sent after waitReady/awaitDialogsCleared, when no turn
	// (and so no tool call) is in flight. The same holds for the stale-input
	// clear above and the startup welcome-splash dismissals.
	if _, err := proc.PTY.Write([]byte("\x1b")); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)

	// Snapshot output counter before writing the prompt.
	proc.mu.Lock()
	beforeTotal := proc.outTotal
	proc.mu.Unlock()

	if _, err := proc.PTY.Write([]byte("\x1b[200~" + text + "\x1b[201~")); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := proc.PTY.Write([]byte("\r")); err != nil {
		return err
	}

	// Wait for delivery confirmation: any new PTY output means the
	// terminal processed the input (echo in cooked mode, TUI redraw
	// in raw mode). The real CLI runs raw/no-echo, so output only
	// appears when it actually reads and acts on the input.
	deadline := time.Now().Add(sendPromptConfirmTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-proc.Done:
			return fmt.Errorf("process exited during prompt delivery: %w", ErrPromptNotConfirmed)
		default:
		}
		proc.mu.Lock()
		now := proc.outTotal
		proc.mu.Unlock()
		if now > beforeTotal {
			proc.mu.Lock()
			proc.lastSendOutTotal = now
			proc.mu.Unlock()
			return nil
		}
		time.Sleep(sendPromptConfirmPoll)
	}

	log.Printf("session %s: prompt delivery not confirmed after %s", sessionID, sendPromptConfirmTimeout)
	proc.mu.Lock()
	proc.lastSendOutTotal = proc.outTotal
	proc.mu.Unlock()
	return fmt.Errorf("no output within %s: %w", sendPromptConfirmTimeout, ErrPromptNotConfirmed)
}

// SendKeys writes a raw key sequence to the session's PTY.
func (m *Manager) SendKeys(sessionID, seq string) error {
	proc := m.getInteractive(sessionID)
	if proc == nil {
		return fmt.Errorf("no interactive process for session %s", sessionID)
	}
	_, err := proc.PTY.Write([]byte(seq))
	return err
}

// HarnessCause names why the claude-controller harness (rather than the user)
// interrupted a managed interactive session. An ESC delivered while a tool
// call is pending makes the CLI report the standard "the user does not want
// to proceed" rejection, so every controller-originated ESC carries one of
// these causes and is later relabeled for the model and the web UI.
type HarnessCause string

const (
	CauseTurnLimit               HarnessCause = "turn_limit"
	CauseBudgetCap               HarnessCause = "budget_cap"
	CauseStopButton              HarnessCause = "stop_button"
	CausePermissionTimeout       HarnessCause = "permission_timeout"
	CausePermissionRelayError    HarnessCause = "permission_relay_error"
	CauseQuestionDeliveryFailure HarnessCause = "question_delivery_failure"
	CauseSessionReaped           HarnessCause = "session_reaped"
	CauseSessionExit             HarnessCause = "session_exit"
	CauseWorkflowCancel          HarnessCause = "workflow_cancel"
)

// Valid reports whether c is one of the known harness causes.
func (c HarnessCause) Valid() bool {
	switch c {
	case CauseTurnLimit, CauseBudgetCap, CauseStopButton, CausePermissionTimeout,
		CausePermissionRelayError, CauseQuestionDeliveryFailure, CauseSessionReaped,
		CauseSessionExit, CauseWorkflowCancel:
		return true
	}
	return false
}

// Description returns a short human-readable explanation of the cause.
func (c HarnessCause) Description() string {
	switch c {
	case CauseTurnLimit:
		return "the session hit its configured turn limit"
	case CauseBudgetCap:
		return "the session hit its configured budget cap"
	case CauseStopButton:
		return "the stop button was pressed in the controller app"
	case CausePermissionTimeout:
		return "a relayed permission request timed out with no answer"
	case CausePermissionRelayError:
		return "the permission relay failed"
	case CauseQuestionDeliveryFailure:
		return "delivering an AskUserQuestion answer failed"
	case CauseSessionReaped:
		return "the idle session process was reaped"
	case CauseSessionExit:
		return "the session process was shut down"
	case CauseWorkflowCancel:
		return "a workflow cancelled this agent"
	}
	return "an unspecified controller action"
}

// HarnessInterruptContext is the text injected into the model's context
// after a controller-originated interrupt, so the CLI's standard "the user
// does not want to proceed" rejection is not mistaken for a user decision.
func HarnessInterruptContext(cause HarnessCause) string {
	return fmt.Sprintf("Note from the claude-controller harness: the most recent tool rejection or "+
		"\"Request interrupted by user\" message was caused by the claude-controller harness, "+
		"not the user (cause: %s - %s). It was NOT the user's decision. Do not treat it as the "+
		"user declining; check with the user before treating it as a decision, and otherwise "+
		"continue with the task.", string(cause), cause.Description())
}

// NeedsFollowUp reports whether an interrupt with this cause should be
// labeled by a proactive follow-up message once the session goes idle. The
// UserPromptSubmit hook only fires on the user's next prompt; for relay
// failures the user never asked the agent to stop, so waiting for that prompt
// would leave the model believing the user declined. Stop-like causes (turn
// limit, budget cap, stop button, workflow cancel, reap/exit) must not start
// a new turn and are labeled on the next UserPromptSubmit instead.
func (c HarnessCause) NeedsFollowUp() bool {
	switch c {
	case CausePermissionTimeout, CausePermissionRelayError, CauseQuestionDeliveryFailure:
		return true
	}
	return false
}

// HarnessInterruptFollowUp is the short labeled message sent as a new prompt
// when hook additionalContext cannot reach the model in time.
func HarnessInterruptFollowUp(cause HarnessCause) string {
	return fmt.Sprintf("[claude-controller harness notice] Your last tool call was interrupted by the "+
		"claude-controller harness, not the user (cause: %s - %s). The \"user does not want to proceed\" "+
		"text was NOT the user's decision. Do not treat it as a rejection: check with the user before "+
		"treating it as a decision, then continue.", string(cause), cause.Description())
}

// InterruptInteractive sends ESC, which gracefully interrupts the current
// turn in interactive Claude Code without killing the process. It records no
// harness cause; server-originated interrupts must use
// InterruptInteractiveWithCause instead.
func (m *Manager) InterruptInteractive(sessionID string) error {
	return m.SendKeys(sessionID, "\x1b")
}

// InterruptInteractiveWithCause sends ESC like InterruptInteractive, but marks
// the interrupt as originating from the claude-controller harness (turn limit,
// budget cap, relay failure, ...) rather than the user. On success the cause
// is recorded as the session's pending harness interrupt so it can later be
// surfaced to the model and the web UI. Nothing is recorded if the ESC could
// not be delivered.
func (m *Manager) InterruptInteractiveWithCause(sessionID string, cause HarnessCause) error {
	if err := m.InterruptInteractive(sessionID); err != nil {
		return err
	}
	m.recordHarnessInterrupt(sessionID, cause)
	return nil
}

func (m *Manager) recordHarnessInterrupt(sessionID string, cause HarnessCause) {
	m.mu.Lock()
	m.harnessInterrupts[sessionID] = cause
	m.mu.Unlock()
}

// PendingHarnessInterrupt reports the cause of the session's pending harness
// interrupt without clearing it.
func (m *Manager) PendingHarnessInterrupt(sessionID string) (HarnessCause, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cause, ok := m.harnessInterrupts[sessionID]
	return cause, ok
}

// ConsumeHarnessInterrupt returns and clears the session's pending harness
// interrupt cause.
func (m *Manager) ConsumeHarnessInterrupt(sessionID string) (HarnessCause, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cause, ok := m.harnessInterrupts[sessionID]
	if ok {
		delete(m.harnessInterrupts, sessionID)
	}
	return cause, ok
}

// ConsumeHarnessFollowUp returns and clears the session's pending harness
// interrupt only when its cause needs a proactive follow-up message;
// other causes stay pending for the next UserPromptSubmit hook.
func (m *Manager) ConsumeHarnessFollowUp(sessionID string) (HarnessCause, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cause, ok := m.harnessInterrupts[sessionID]
	if !ok || !cause.NeedsFollowUp() {
		return "", false
	}
	delete(m.harnessInterrupts, sessionID)
	return cause, true
}

// SignalStop records a Stop-hook event for the session (non-blocking).
func (m *Manager) SignalStop(sessionID string) {
	proc := m.getInteractive(sessionID)
	if proc == nil {
		return
	}
	select {
	case proc.stopCh <- struct{}{}:
	default:
	}
}

// StopEvents returns the channel signaled on each Stop hook, or nil if the
// session has no interactive process.
func (m *Manager) StopEvents(sessionID string) <-chan struct{} {
	proc := m.getInteractive(sessionID)
	if proc == nil {
		return nil
	}
	return proc.stopCh
}

// SetTranscript starts tailing the given transcript JSONL. Idempotent for the
// same path — repeated calls are no-ops. When the path CHANGES (the CLI
// session id rotated, e.g. after /clear or compaction), the old tailer and
// workflow-run watcher are cancelled and restarted against the new path, so
// the workflows sidecar dir is re-derived and runs under the new session dir
// keep surfacing. Called when the SessionStart hook reports the real
// transcript path. Entries timestamped before the process spawned are
// filtered so resumed sessions don't replay history.
func (m *Manager) SetTranscript(sessionID, path string) {
	proc := m.getInteractive(sessionID)
	if proc == nil {
		return
	}
	proc.mu.Lock()
	if proc.tailStarted && proc.tailPath == path {
		proc.mu.Unlock()
		return
	}
	if proc.tailCancel != nil {
		proc.tailCancel() // transcript path rotated — stop the old tail + workflow watcher
	}
	proc.tailStarted = true
	proc.tailPath = path
	ctx, cancel := context.WithCancel(context.Background())
	proc.tailCancel = cancel
	proc.mu.Unlock()

	var offset int64
	if fi, err := os.Stat(path); err == nil {
		offset = fi.Size()
	}
	cutoff := proc.SpawnedAt.Add(-5 * time.Second)
	emit := func(line string) {
		var meta struct {
			Timestamp string `json:"timestamp"`
		}
		if json.Unmarshal([]byte(line), &meta) == nil && meta.Timestamp != "" {
			if ts, err := time.Parse(time.RFC3339, meta.Timestamp); err == nil && ts.Before(cutoff) {
				return
			}
		}
		if proc.opts.OnTranscriptLine != nil {
			proc.opts.OnTranscriptLine(line)
		}
	}
	go TailTranscript(ctx, path, offset, emit)
	if proc.opts.OnWorkflowEvent != nil {
		wfDir := WorkflowsDirForTranscript(path)
		go WatchWorkflowRuns(ctx, wfDir, func(snap WorkflowRunSnapshot) {
			if data, err := json.Marshal(snap); err == nil {
				proc.opts.OnWorkflowEvent(string(data))
			}
		})
	}
	log.Printf("session %s: tailing transcript %s from offset %d", sessionID, path, offset)
}

// ShutdownInteractive ends the interactive session gracefully by typing
// /exit, then kills the process if it doesn't exit within timeout.
// No-op if no interactive process is running.
//
// The per-session lock is held from the /exit keystroke until the process has
// exited and its iprocs entry is gone (issue #390), so a concurrent
// EnsureInteractive waits and spawns a fresh process instead of being handed
// the dying one.
func (m *Manager) ShutdownInteractive(sessionID string, timeout time.Duration) error {
	mu := m.sessionMutex(sessionID)
	mu.Lock()
	defer mu.Unlock()
	return m.shutdownInteractiveLocked(sessionID, m.getInteractive(sessionID), timeout, CauseSessionExit)
}

// reapInteractiveIfIdle shuts the session's interactive process down only if
// it is still idle past maxIdle once the per-session lock is held, so a
// message that touched the session after ReapIdle picked it as a candidate is
// not lost to a stale reap (issue #390). onReap, if non-nil, runs before the
// lock is released so a message waiting in MarkInteractiveRequest or
// EnsureInteractive only proceeds after the reap's side effects. Reports
// whether it reaped.
func (m *Manager) reapInteractiveIfIdle(sessionID string, maxIdle time.Duration, onReap func()) bool {
	mu := m.sessionMutex(sessionID)
	mu.Lock()
	defer mu.Unlock()
	m.mu.Lock()
	proc := m.iprocs[sessionID]
	stillIdle := proc != nil && time.Since(proc.LastActivity) > maxIdle
	m.mu.Unlock()
	if !stillIdle {
		return false
	}
	_ = m.shutdownInteractiveLocked(sessionID, proc, 10*time.Second, CauseSessionReaped)
	if onReap != nil {
		onReap()
	}
	return true
}

// shutdownInteractiveLocked types /exit and waits for proc to exit, killing
// it after timeout. The caller holds the per-session lock. On return the
// process has exited and its iprocs entry has been removed (the Wait
// goroutine deletes it before closing Done). The clearing ESC can hit an
// in-flight tool call, so it is recorded as a harness interrupt with cause.
func (m *Manager) shutdownInteractiveLocked(sessionID string, proc *InteractiveProc, timeout time.Duration, cause HarnessCause) error {
	if proc == nil {
		return nil
	}
	if _, err := proc.PTY.Write([]byte("\x1b")); err == nil { // clear any in-progress turn or input
		m.recordHarnessInterrupt(sessionID, cause)
	}
	time.Sleep(50 * time.Millisecond)
	proc.PTY.Write([]byte("/exit\r"))

	select {
	case <-proc.Done:
		return nil
	case <-time.After(timeout):
		proc.Cmd.Process.Kill()
		<-proc.Done
		return nil
	}
}
