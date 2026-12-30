//go:build !windows

package managed

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestManager(bin string, args ...string) *Manager {
	return NewManager(Config{ClaudeBin: bin, ClaudeArgs: args, Mode: "interactive"})
}

func waitFor(t *testing.T, dur time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(dur)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestEnsureInteractiveSpawnsOnce(t *testing.T) {
	m := newTestManager("cat")
	p1, err := m.EnsureInteractive("s1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s1", time.Second)
	p2, err := m.EnsureInteractive("s1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if p1 != p2 {
		t.Fatal("expected same process on second EnsureInteractive")
	}
	if !m.IsInteractiveRunning("s1") {
		t.Fatal("expected IsInteractiveRunning true")
	}
}

// fastReady shortens readiness tuning so tests with silent fake binaries
// (cat) don't block on the ready gate.
func fastReady(t *testing.T) {
	t.Helper()
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 30 * time.Millisecond
	interactiveReadyTimeout = 100 * time.Millisecond
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})
}

func fastConfirm(t *testing.T) {
	t.Helper()
	oldCT, oldCP := sendPromptConfirmTimeout, sendPromptConfirmPoll
	sendPromptConfirmTimeout = 200 * time.Millisecond
	sendPromptConfirmPoll = 10 * time.Millisecond
	t.Cleanup(func() {
		sendPromptConfirmTimeout = oldCT
		sendPromptConfirmPoll = oldCP
	})
}

// shortTrustTiming shrinks the human-speed trust accept delays so tests run
// fast. Two attempts: the first at settle, the second 4x slower (for guard
// simulations that reject the first attempt).
func shortTrustTiming(t *testing.T, settle time.Duration) {
	t.Helper()
	oldSettle, oldWait, oldPoll := trustAttemptSettle, trustVerifyWait, trustVerifyPoll
	trustAttemptSettle = []time.Duration{settle, settle * 4}
	trustVerifyWait = 300 * time.Millisecond
	trustVerifyPoll = 10 * time.Millisecond
	t.Cleanup(func() {
		trustAttemptSettle, trustVerifyWait, trustVerifyPoll = oldSettle, oldWait, oldPoll
	})
}

func writeScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-claude.sh")
	if err := os.WriteFile(path, []byte("#!/bin/bash\n"+body), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSendPromptWaitsForBootQuiescence(t *testing.T) {
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 250 * time.Millisecond
	interactiveReadyTimeout = 5 * time.Second
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})

	// Fake TUI: streams boot output for ~800ms, then goes quiet and echoes stdin.
	script := writeScript(t, `for i in $(seq 1 8); do echo "boot $i"; sleep 0.1; done
exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("rq1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("rq1", time.Second)

	start := time.Now()
	if err := m.SendPrompt("rq1", "hello"); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if elapsed < 850*time.Millisecond {
		t.Fatalf("SendPrompt returned after %v; expected it to wait for boot output to go quiet (~1s)", elapsed)
	}
	waitFor(t, 2*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "\x1b[200~hello\x1b[201~")
	})
}

func TestSendPromptAutoAcceptsTrustDialog(t *testing.T) {
	shortTrustTiming(t, 50*time.Millisecond)
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 150 * time.Millisecond
	interactiveReadyTimeout = 5 * time.Second
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})
	oldTxReady := transcriptReadyTimeout
	transcriptReadyTimeout = 0
	t.Cleanup(func() { transcriptReadyTimeout = oldTxReady })

	// Fake trust dialog with ANSI styling interleaved mid-phrase, waiting for
	// Enter before showing the input screen.
	script := writeScript(t, `printf 'Is this a project you created or one you \x1b[1mtrust\x1b[0m?\n'
printf '> 1. Yes, I \x1b[32mtrust this folder\x1b[0m\n  2. No, exit\n'
read -r _
echo "TRUSTED"
exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("rq2", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("rq2", time.Second)

	if err := m.SendPrompt("rq2", "hello"); err != nil {
		t.Fatal(err)
	}
	out := proc.LastOutput()
	if !strings.Contains(out, "TRUSTED") {
		t.Fatalf("trust dialog was not auto-accepted; output: %q", out)
	}
	waitFor(t, 2*time.Second, func() bool {
		out := proc.LastOutput()
		return strings.Index(out, "TRUSTED") < strings.Index(out, "\x1b[200~hello\x1b[201~")
	})
}

func TestSendPromptDismissesWelcomeSplash(t *testing.T) {
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 150 * time.Millisecond
	interactiveReadyTimeout = 5 * time.Second
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})

	// Fake welcome splash with ANSI styling, dismissed by any keystroke.
	script := writeScript(t, `printf '\x1b[1mWelcome back\x1b[0m Jay!\nWhat'"'"'s new\n'
read -n1 _
echo "DISMISSED"
exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("splash1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("splash1", time.Second)

	if err := m.SendPrompt("splash1", "hello"); err != nil {
		t.Fatal(err)
	}
	out := proc.LastOutput()
	if !strings.Contains(out, "DISMISSED") {
		t.Fatalf("welcome splash was not dismissed; output: %q", out)
	}
	waitFor(t, 2*time.Second, func() bool {
		out := proc.LastOutput()
		return strings.Index(out, "DISMISSED") < strings.Index(out, "\x1b[200~hello\x1b[201~")
	})
}

func TestSendPromptProceedsAfterReadyTimeout(t *testing.T) {
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 100 * time.Millisecond
	interactiveReadyTimeout = 300 * time.Millisecond
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})

	// Fake TUI that never goes quiet: readiness must give up at the timeout
	// rather than block forever.
	script := writeScript(t, `while true; do echo busy; sleep 0.05; done`)
	m := newTestManager("/bin/bash", script)
	if _, err := m.EnsureInteractive("rq3", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("rq3", time.Second)

	start := time.Now()
	if err := m.SendPrompt("rq3", "hello"); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("SendPrompt blocked %v; expected it to proceed at the ready timeout", elapsed)
	}
}

func TestSendPromptReadyGateIsStickyPerProcess(t *testing.T) {
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 300 * time.Millisecond
	interactiveReadyTimeout = 5 * time.Second
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})

	script := writeScript(t, `echo ready
exec cat`)
	m := newTestManager("/bin/bash", script)
	if _, err := m.EnsureInteractive("rq4", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("rq4", time.Second)

	if err := m.SendPrompt("rq4", "first"); err != nil {
		t.Fatal(err)
	}
	// Second prompt must not pay the quiescence wait again (echo of the first
	// prompt counts as fresh output, so a non-sticky gate would re-block).
	start := time.Now()
	if err := m.SendPrompt("rq4", "second"); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("second SendPrompt waited %v; readiness must be sticky", elapsed)
	}
}

func TestSendPromptWritesBracketedPaste(t *testing.T) {
	fastReady(t)
	m := newTestManager("cat")
	proc, err := m.EnsureInteractive("s2", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s2", time.Second)

	if err := m.SendPrompt("s2", "hello world"); err != nil {
		t.Fatal(err)
	}
	// cat echoes PTY input back to the master; ring buffer captures it.
	waitFor(t, 2*time.Second, func() bool {
		out := proc.LastOutput()
		return strings.Contains(out, "\x1b[200~hello world\x1b[201~")
	})
}

func TestSendKeysWritesRaw(t *testing.T) {
	m := newTestManager("cat")
	proc, err := m.EnsureInteractive("s3", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s3", time.Second)

	if err := m.SendKeys("s3", "xyz"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "xyz")
	})
	// InterruptInteractive sends ESC; the TTY echoes it as caret notation
	// ("^[") so just verify it writes without error against a live PTY.
	if err := m.InterruptInteractive("s3"); err != nil {
		t.Fatal(err)
	}
}

func TestHarnessInterruptRecordsCause(t *testing.T) {
	m := newTestManager("cat")
	_, err := m.EnsureInteractive("s-harness", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s-harness", time.Second)

	if cause, ok := m.PendingHarnessInterrupt("s-harness"); ok {
		t.Fatalf("expected no pending harness interrupt before interrupting, got %q", cause)
	}

	// A plain (user-originated) interrupt must not record a harness cause.
	if err := m.InterruptInteractive("s-harness"); err != nil {
		t.Fatal(err)
	}
	if cause, ok := m.PendingHarnessInterrupt("s-harness"); ok {
		t.Fatalf("plain interrupt recorded a harness cause %q", cause)
	}

	if err := m.InterruptInteractiveWithCause("s-harness", CauseTurnLimit); err != nil {
		t.Fatal(err)
	}
	cause, ok := m.PendingHarnessInterrupt("s-harness")
	if !ok || cause != CauseTurnLimit {
		t.Fatalf("PendingHarnessInterrupt = (%q, %v), want (%q, true)", cause, ok, CauseTurnLimit)
	}

	// Consuming returns the cause once and clears it.
	cause, ok = m.ConsumeHarnessInterrupt("s-harness")
	if !ok || cause != CauseTurnLimit {
		t.Fatalf("ConsumeHarnessInterrupt = (%q, %v), want (%q, true)", cause, ok, CauseTurnLimit)
	}
	if cause, ok := m.PendingHarnessInterrupt("s-harness"); ok {
		t.Fatalf("cause still pending after consume: %q", cause)
	}

	// No process: the interrupt fails and no cause is recorded.
	if err := m.InterruptInteractiveWithCause("no-such-session", CauseStopButton); err == nil {
		t.Fatal("expected error interrupting a session with no process")
	}
	if cause, ok := m.PendingHarnessInterrupt("no-such-session"); ok {
		t.Fatalf("failed interrupt recorded a harness cause %q", cause)
	}
}

func TestSignalStopDelivers(t *testing.T) {
	m := newTestManager("cat")
	_, err := m.EnsureInteractive("s4", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s4", time.Second)

	m.SignalStop("s4")
	select {
	case <-m.StopEvents("s4"):
	case <-time.After(time.Second):
		t.Fatal("stop signal not delivered")
	}
}

func TestTouchInteractiveUpdatesLastActivity(t *testing.T) {
	m := newTestManager("cat")
	_, err := m.EnsureInteractive("s-touch", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s-touch", time.Second)

	old := time.Now().Add(-time.Hour)
	m.mu.Lock()
	m.iprocs["s-touch"].LastActivity = old
	m.mu.Unlock()

	m.TouchInteractive("s-touch")

	m.mu.Lock()
	got := m.iprocs["s-touch"].LastActivity
	m.mu.Unlock()
	if !got.After(old) {
		t.Fatalf("LastActivity not updated: %v", got)
	}
}

func TestTouchInteractiveNoProcessIsNoop(t *testing.T) {
	m := newTestManager("cat")
	m.TouchInteractive("nope") // must not panic
}

func TestSignalStopNoProcessIsNoop(t *testing.T) {
	m := newTestManager("cat")
	m.SignalStop("nope") // must not panic
	if ch := m.StopEvents("nope"); ch != nil {
		t.Fatal("expected nil StopEvents for unknown session")
	}
}

func TestSetTranscriptStartsTailerAndFiltersOldEntries(t *testing.T) {
	old := TranscriptPollInterval
	TranscriptPollInterval = 20 * time.Millisecond
	defer func() { TranscriptPollInterval = old }()

	dir := t.TempDir()
	path := filepath.Join(dir, "t.jsonl")

	var mu sync.Mutex
	var lines []string
	m := newTestManager("cat")
	_, err := m.EnsureInteractive("s5", InteractiveOpts{
		CWD: dir,
		OnTranscriptLine: func(line string) {
			mu.Lock()
			lines = append(lines, line)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s5", time.Second)

	m.SetTranscript("s5", path)
	// Second SetTranscript must not start a second tailer (no duplicate lines).
	m.SetTranscript("s5", path)

	oldEntry, _ := json.Marshal(map[string]any{"type": "assistant", "timestamp": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	newEntry, _ := json.Marshal(map[string]any{"type": "assistant", "timestamp": time.Now().UTC().Format(time.RFC3339)})
	noTS, _ := json.Marshal(map[string]any{"type": "assistant"})
	os.WriteFile(path, []byte(fmt.Sprintf("%s\n%s\n%s\n", oldEntry, newEntry, noTS)), 0644)

	waitFor(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(lines) >= 2
	})
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines (old entry filtered, no-timestamp kept), got %d: %v", len(lines), lines)
	}
}

func TestShutdownInteractiveKillsAfterTimeout(t *testing.T) {
	m := newTestManager("sleep", "60")
	proc, err := m.EnsureInteractive("s6", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := m.ShutdownInteractive("s6", 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	select {
	case <-proc.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("process did not die")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("shutdown took too long")
	}
	if m.IsInteractiveRunning("s6") {
		t.Fatal("still marked running")
	}
}

func TestInteractiveDoesNotBlockShellGuard(t *testing.T) {
	m := newTestManager("cat")
	_, err := m.EnsureInteractive("s7", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s7", time.Second)
	if m.IsRunning("s7") {
		t.Fatal("interactive proc must not count as a one-shot process (shell guard)")
	}
}

func TestSendPromptSendsEscBeforePaste(t *testing.T) {
	fastReady(t)
	script := writeScript(t, `exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("esc1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("esc1", time.Second)

	if err := m.SendPrompt("esc1", "hello"); err != nil {
		t.Fatal(err)
	}
	// ESC must immediately precede the bracketed paste: it closes any
	// leftover TUI overlay (e.g. the slash-command suggestion dropdown
	// after an unknown command) that would otherwise swallow the paste.
	waitFor(t, 2*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "\x1b\x1b[200~hello\x1b[201~")
	})
}

func TestSendPromptDeliveryConfirmation(t *testing.T) {
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 100 * time.Millisecond
	interactiveReadyTimeout = 500 * time.Millisecond
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})
	fastConfirm(t)

	// Process that produces boot output then disables echo and sleeps.
	// With echo off, writing to the PTY produces no output change.
	script := writeScript(t, `echo "ready"
stty -echo raw 2>/dev/null
exec sleep 60`)
	m := newTestManager("/bin/bash", script)
	_, err := m.EnsureInteractive("dc1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("dc1", time.Second)

	err = m.SendPrompt("dc1", "hello")
	if err == nil {
		t.Fatal("expected error when CLI does not consume prompt")
	}
	if !errors.Is(err, ErrPromptNotConfirmed) {
		t.Fatalf("expected ErrPromptNotConfirmed, got: %v", err)
	}
}

func TestSendPromptStaleBuffer(t *testing.T) {
	fastReady(t)
	fastConfirm(t)

	// Raw mode so Ctrl-U passes through as a literal byte.
	script := writeScript(t, `stty raw; exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("sb1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("sb1", time.Second)

	// First send succeeds (cat echoes in raw mode).
	if err := m.SendPrompt("sb1", "first"); err != nil {
		t.Fatal(err)
	}

	// Simulate stale: set lastSendOutTotal = current outTotal so the
	// next send thinks no output occurred since the previous write.
	time.Sleep(100 * time.Millisecond)
	proc.mu.Lock()
	proc.lastSendOutTotal = proc.outTotal
	proc.mu.Unlock()

	// Second send should detect stale and clear before writing.
	if err := m.SendPrompt("sb1", "second"); err != nil {
		t.Fatal(err)
	}

	// Ctrl-U (\x15) from the clearing must appear before the second paste.
	waitFor(t, 2*time.Second, func() bool {
		out := proc.LastOutput()
		clearIdx := strings.Index(out, "\x15")
		pasteIdx := strings.LastIndex(out, "\x1b[200~second\x1b[201~")
		return clearIdx >= 0 && pasteIdx >= 0 && clearIdx < pasteIdx
	})
}

func TestSendPromptSerialization(t *testing.T) {
	fastReady(t)
	fastConfirm(t)

	script := writeScript(t, `exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("ser1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("ser1", time.Second)

	// Get past the ready gate.
	if err := m.SendPrompt("ser1", "init"); err != nil {
		t.Fatal(err)
	}

	// Concurrent sends must serialize, not interleave.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		errs[0] = m.SendPrompt("ser1", "AAAA")
	}()
	go func() {
		defer wg.Done()
		errs[1] = m.SendPrompt("ser1", "BBBB")
	}()
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent send %d failed: %v", i, err)
		}
	}

	// Both pastes must appear intact (no byte interleaving).
	waitFor(t, 2*time.Second, func() bool {
		out := proc.LastOutput()
		return strings.Contains(out, "\x1b[200~AAAA\x1b[201~") &&
			strings.Contains(out, "\x1b[200~BBBB\x1b[201~")
	})
}

// Bug 1 (issue #307): when the CLI session id rotates, SetTranscript is called
// with a new transcript path. The workflow-run watcher must re-derive the
// workflows sidecar dir from the new path instead of scanning the old one
// forever.
func TestSetTranscriptRotationRediscoversWorkflowsDir(t *testing.T) {
	oldT := TranscriptPollInterval
	TranscriptPollInterval = 20 * time.Millisecond
	defer func() { TranscriptPollInterval = oldT }()
	oldW := WorkflowRunPollInterval
	WorkflowRunPollInterval = 20 * time.Millisecond
	defer func() { WorkflowRunPollInterval = oldW }()

	dir := t.TempDir()
	pathA := filepath.Join(dir, "session-a.jsonl")
	pathB := filepath.Join(dir, "session-b.jsonl")
	os.WriteFile(pathA, nil, 0644)
	os.WriteFile(pathB, nil, 0644)

	var mu sync.Mutex
	var events []string
	m := newTestManager("cat")
	_, err := m.EnsureInteractive("s-rotate", InteractiveOpts{
		CWD: dir,
		OnWorkflowEvent: func(line string) {
			mu.Lock()
			events = append(events, line)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("s-rotate", time.Second)

	m.SetTranscript("s-rotate", pathA)
	runA := filepath.Join(WorkflowsDirForTranscript(pathA), "wf_runA")
	if err := os.MkdirAll(runA, 0o755); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(events) > 0 && strings.Contains(events[len(events)-1], "wf_runA")
	})

	// Session id rotates: a new transcript path arrives. Runs written under
	// the NEW session's workflows dir must surface.
	m.SetTranscript("s-rotate", pathB)
	runB := filepath.Join(WorkflowsDirForTranscript(pathB), "wf_runB")
	if err := os.MkdirAll(runB, 0o755); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, e := range events {
			if strings.Contains(e, "wf_runB") {
				return true
			}
		}
		return false
	})
}

// TestTrustDialogAutoAcceptedAfterQuiescence verifies that the trust dialog is
// auto-accepted even when it appears AFTER the quiescence window has elapsed.
// This reproduces the bug where a managed session hangs because Claude Code
// takes time to initialize before showing the trust dialog, so waitReady
// declares quiescence and sets readyDone=true before the dialog ever appears.
// The drain goroutine must detect and auto-accept the dialog independently.
func TestTrustDialogAutoAcceptedAfterQuiescence(t *testing.T) {
	shortTrustTiming(t, 50*time.Millisecond)
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 100 * time.Millisecond
	interactiveReadyTimeout = 300 * time.Millisecond
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})

	// Simulate delayed trust dialog: initial output, then pause (longer than
	// quiescence timeout), then trust dialog appears. The trust dialog blocks
	// on `read` until Enter is received, then prints TRUSTED.
	script := writeScript(t, `echo "initializing..."
sleep 0.5
printf '> Yes, I \x1b[32mtrust this folder\x1b[0m\n  2. No, exit\n'
read -r _
echo "TRUSTED"
exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("trust-delayed", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("trust-delayed", time.Second)

	// The trust dialog appears ~500ms after boot — well after quiescence
	// (100ms) would have declared the TUI ready. The drain goroutine must
	// detect and auto-accept it without waiting for SendPrompt.
	waitFor(t, 3*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "TRUSTED")
	})
}

// TestSendPromptSucceedsAfterDelayedTrustDialog verifies that a prompt sent
// after a delayed trust dialog is accepted gets through to the CLI normally.
func TestSendPromptSucceedsAfterDelayedTrustDialog(t *testing.T) {
	shortTrustTiming(t, 50*time.Millisecond)
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 100 * time.Millisecond
	interactiveReadyTimeout = 300 * time.Millisecond
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})
	oldTxReady := transcriptReadyTimeout
	transcriptReadyTimeout = 0
	t.Cleanup(func() { transcriptReadyTimeout = oldTxReady })

	script := writeScript(t, `echo "initializing..."
sleep 0.5
printf '> Yes, I \x1b[32mtrust this folder\x1b[0m\n  2. No, exit\n'
read -r _
echo "TRUSTED"
exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("trust-delayed-prompt", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("trust-delayed-prompt", time.Second)

	// Wait for trust dialog to be auto-accepted by the drain goroutine.
	waitFor(t, 3*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "TRUSTED")
	})

	// Now send a prompt — it should go through without hanging.
	if err := m.SendPrompt("trust-delayed-prompt", "hello after trust"); err != nil {
		t.Fatalf("SendPrompt failed after delayed trust dialog: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "\x1b[200~hello after trust\x1b[201~")
	})
}

// TestAwaitDialogsClearedWaitsForTranscript verifies that when a trust dialog
// is auto-accepted, awaitDialogsCleared blocks until transcript tailing has
// started (tailStarted == true). This prevents the prompt from being injected
// before the SessionStart hook fires, which would cause the response to be
// written to the transcript before tailing begins — missing it entirely.
func TestAwaitDialogsClearedWaitsForTranscript(t *testing.T) {
	shortTrustTiming(t, 50*time.Millisecond)
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 50 * time.Millisecond
	interactiveReadyTimeout = 200 * time.Millisecond
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ; interactiveReadyTimeout = oldT
	})

	oldGrace := dialogGracePeriod
	dialogGracePeriod = 2 * time.Second
	t.Cleanup(func() { dialogGracePeriod = oldGrace })

	oldTxReady := transcriptReadyTimeout
	transcriptReadyTimeout = 3 * time.Second
	t.Cleanup(func() { transcriptReadyTimeout = oldTxReady })

	script := writeScript(t, `echo "init"
sleep 0.3
printf '> Yes, I trust this folder\n  2. No\n'
read -r _
echo "TRUSTED"
exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("tx-wait", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("tx-wait", time.Second)

	// awaitDialogsCleared is called inside SendPrompt. Run it in a goroutine
	// so we can observe whether it blocks waiting for tailStarted.
	promptDone := make(chan struct{})
	go func() {
		_ = m.SendPrompt("tx-wait", "after-transcript-ready")
		close(promptDone)
	}()

	// Wait long enough for trust dialog to be auto-accepted and quiescence
	// to pass, but DON'T set tailStarted yet. The prompt should be blocked.
	time.Sleep(800 * time.Millisecond)
	select {
	case <-promptDone:
		t.Fatal("SendPrompt returned before tailStarted was set — transcript race not prevented")
	default:
		// Good: still blocked
	}

	// Simulate the SessionStart hook firing by setting tailStarted.
	proc.mu.Lock()
	proc.tailStarted = true
	proc.mu.Unlock()

	// Now SendPrompt should unblock.
	select {
	case <-promptDone:
		// Good
	case <-time.After(5 * time.Second):
		t.Fatal("SendPrompt did not unblock after tailStarted was set")
	}

	// Verify the prompt was delivered after trust acceptance.
	waitFor(t, 3*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "\x1b[200~after-transcript-ready\x1b[201~")
	})
}

// TestSendPromptDuringDelayedTrustDialog verifies that when SendPrompt is
// called immediately after EnsureInteractive (as the real code does in
// runInteractiveTurns), and the trust dialog appears AFTER waitReady has
// declared quiescence, the prompt is still delivered successfully. This
// reproduces the new-project-directory bug where the prompt data gets
// consumed by the trust dialog, wedging the session.
func TestSendPromptDuringDelayedTrustDialog(t *testing.T) {
	shortTrustTiming(t, 50*time.Millisecond)
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 100 * time.Millisecond
	interactiveReadyTimeout = 300 * time.Millisecond
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})

	oldGrace := dialogGracePeriod
	dialogGracePeriod = 3 * time.Second
	t.Cleanup(func() { dialogGracePeriod = oldGrace })

	oldTxReady := transcriptReadyTimeout
	transcriptReadyTimeout = 0
	t.Cleanup(func() { transcriptReadyTimeout = oldTxReady })

	// Script: initial output, pause longer than quiescence (so waitReady
	// declares ready), then trust dialog appears. After trust acceptance,
	// it enters cat mode to echo the prompt.
	script := writeScript(t, `echo "initializing..."
sleep 0.5
printf '> Yes, I \x1b[32mtrust this folder\x1b[0m\n  2. No, exit\n'
read -r _
echo "TRUSTED"
exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("trust-race", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("trust-race", time.Second)

	// Call SendPrompt IMMEDIATELY (like runInteractiveTurns does) — do NOT
	// wait for trust acceptance first. This is the scenario that wedges.
	if err := m.SendPrompt("trust-race", "hello during trust"); err != nil {
		t.Fatalf("SendPrompt failed: %v", err)
	}

	// The trust dialog must have been auto-accepted and the prompt delivered.
	waitFor(t, 5*time.Second, func() bool {
		out := proc.LastOutput()
		return strings.Contains(out, "TRUSTED") &&
			strings.Contains(out, "\x1b[200~hello during trust\x1b[201~")
	})

	// Verify ordering: TRUSTED must appear before the prompt paste.
	out := proc.LastOutput()
	trustIdx := strings.Index(out, "TRUSTED")
	promptIdx := strings.Index(out, "\x1b[200~hello during trust\x1b[201~")
	if trustIdx < 0 || promptIdx < 0 || trustIdx > promptIdx {
		t.Fatalf("expected TRUSTED before prompt; trust@%d prompt@%d output: %q",
			trustIdx, promptIdx, out)
	}
}

func TestTrustDialogRingBufferOverflow(t *testing.T) {
	shortTrustTiming(t, 50*time.Millisecond)
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 150 * time.Millisecond
	interactiveReadyTimeout = 5 * time.Second
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})
	oldTxReady := transcriptReadyTimeout
	transcriptReadyTimeout = 0
	t.Cleanup(func() { transcriptReadyTimeout = oldTxReady })

	oldGrace := dialogGracePeriod
	dialogGracePeriod = 3 * time.Second
	t.Cleanup(func() { dialogGracePeriod = oldGrace })

	// Emit >8KB of ANSI init output BEFORE the trust dialog so the trust
	// text is pushed out of the ring buffer. The sticky trustSeen flag in
	// appendOutput must still detect it.
	script := writeScript(t, `
# Emit >8KB of ANSI escape sequences (cursor movement, color setup)
for i in $(seq 1 500); do
  printf '\x1b[2J\x1b[H\x1b[38;5;%dm  Loading TUI component %d...\x1b[0m\n' "$i" "$i"
done
# Now show the trust dialog
printf '> 1. Yes, I \x1b[32mtrust this folder\x1b[0m\n  2. No, exit\n'
read -r _
echo "TRUSTED"
exec cat`)
	m := newTestManager("/bin/bash", script)
	proc, err := m.EnsureInteractive("overflow1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("overflow1", time.Second)

	if err := m.SendPrompt("overflow1", "hello after overflow"); err != nil {
		t.Fatal(err)
	}

	waitFor(t, 5*time.Second, func() bool {
		out := proc.LastOutput()
		return strings.Contains(out, "TRUSTED") && strings.Contains(out, "hello after overflow")
	})

	if !proc.TrustSeen() {
		t.Fatal("trustSeen flag was not set despite trust dialog appearing in PTY output")
	}

	out := proc.LastOutput()
	trustIdx := strings.Index(out, "TRUSTED")
	promptIdx := strings.Index(out, "hello after overflow")
	if trustIdx < 0 || promptIdx < 0 || trustIdx > promptIdx {
		t.Fatalf("expected TRUSTED before prompt; trust@%d prompt@%d output tail: %q",
			trustIdx, promptIdx, out[max(0, len(out)-500):])
	}
}

func TestTrustDialogTimeoutFallback(t *testing.T) {
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 100 * time.Millisecond
	interactiveReadyTimeout = 300 * time.Millisecond
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})

	oldGrace := dialogGracePeriod
	dialogGracePeriod = 3 * time.Second
	t.Cleanup(func() { dialogGracePeriod = oldGrace })

	oldTxReady := transcriptReadyTimeout
	transcriptReadyTimeout = 0
	t.Cleanup(func() { transcriptReadyTimeout = oldTxReady })

	oldStuck := dialogStuckTimeout
	dialogStuckTimeout = 1 * time.Second
	t.Cleanup(func() { dialogStuckTimeout = oldStuck })

	shortTrustTiming(t, 100*time.Millisecond)
	oldStuckGrace, oldTailGrace := dialogStuckGrace, dialogTailGrace
	dialogStuckGrace = 3 * time.Second
	dialogTailGrace = 200 * time.Millisecond
	t.Cleanup(func() {
		dialogStuckGrace = oldStuckGrace
		dialogTailGrace = oldTailGrace
	})

	// Script shows the trust dialog but ignores \r (simulating a TUI that
	// requires a different keystroke). The watchdog should detect the stuck
	// condition and call OnDialogStuck.
	script := writeScript(t, `
printf '> 1. Yes, I \x1b[32mtrust this folder\x1b[0m\n  2. No, exit\n'
# Ignore all input — simulate stuck dialog that doesn't respond to Enter
while true; do
  read -t 0.1 -r _ 2>/dev/null || true
  sleep 0.1
done`)

	var stuckCalled sync.WaitGroup
	stuckCalled.Add(1)
	var stuckOutput string

	m := newTestManager("/bin/bash", script)
	_, err := m.EnsureInteractive("stuck1", InteractiveOpts{
		CWD: t.TempDir(),
		OnDialogStuck: func(ptyOutput string) {
			stuckOutput = ptyOutput
			stuckCalled.Done()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("stuck1", time.Second)

	// Wait for the watchdog to fire (dialogStuckTimeout=1s + retries)
	done := make(chan struct{})
	go func() {
		stuckCalled.Wait()
		close(done)
	}()

	select {
	case <-done:
		// OnDialogStuck was called
	case <-time.After(10 * time.Second):
		t.Fatal("OnDialogStuck was never called; watchdog did not fire")
	}

	if stuckOutput == "" {
		t.Fatal("OnDialogStuck was called with empty PTY output")
	}
	if !strings.Contains(stuckOutput, "trust this folder") {
		t.Fatalf("stuck output should contain trust dialog text; got: %q", stuckOutput)
	}
}

func TestInteractiveStdinWarning(t *testing.T) {
	// Commands that require interactive stdin input and should be flagged.
	interactive := []string{
		"aws configure",
		"aws configure --profile prod",
		"ssh user@host",
		"ssh -i key.pem ec2-user@10.0.0.1",
		"passwd",
		"mysql -p",
		"mysql -u root -p",
		"psql -W",
		"sudo -S apt install foo",
		"python",
		"python3",
		"node",
		"irb",
		"ftp server.example.com",
		"telnet host 23",
		"sftp user@host",
		"mongo",
		"redis-cli",
		"vim file.txt",
		"nano file.txt",
		"less file.txt",
		"top",
		"htop",
	}
	for _, cmd := range interactive {
		if !IsInteractiveCommand(cmd) {
			t.Errorf("expected IsInteractiveCommand(%q) = true", cmd)
		}
	}

	// Commands that are safe and should NOT be flagged.
	safe := []string{
		"ls",
		"ls -la",
		"cat file.txt",
		"aws s3 ls",
		"aws s3 cp file s3://bucket/",
		"aws ec2 describe-instances",
		"echo hello",
		"grep pattern file",
		"curl https://example.com",
		"git status",
		"go test ./...",
		"npm install",
		"python script.py",
		"python3 -c 'print(1)'",
		"node -e 'console.log(1)'",
		"node script.js",
		"mysql -u root -p'' -e 'SELECT 1'",
		"ssh-keygen -t rsa",
		"sshpass -p pass ssh user@host",
	}
	for _, cmd := range safe {
		if IsInteractiveCommand(cmd) {
			t.Errorf("expected IsInteractiveCommand(%q) = false", cmd)
		}
	}
}

// TestTrustDialogAntiInjectionGuard simulates Claude Code 2.1+'s trust dialog
// keystroke guard: Enter arriving too soon after the dialog renders is
// rejected and the dialog re-renders with the selection reset to "No, exit".
// The slow accept must detect the re-render and retry with slower timing.
func TestTrustDialogAntiInjectionGuard(t *testing.T) {
	oldQ, oldT := interactiveReadyQuiescence, interactiveReadyTimeout
	interactiveReadyQuiescence = 150 * time.Millisecond
	interactiveReadyTimeout = 10 * time.Second
	t.Cleanup(func() {
		interactiveReadyQuiescence = oldQ
		interactiveReadyTimeout = oldT
	})
	oldTxReady := transcriptReadyTimeout
	transcriptReadyTimeout = 0
	t.Cleanup(func() { transcriptReadyTimeout = oldTxReady })
	oldGrace := dialogGracePeriod
	dialogGracePeriod = 8 * time.Second
	t.Cleanup(func() { dialogGracePeriod = oldGrace })

	// Attempt 1: enter ~150ms after render -> rejected by the 400ms guard.
	// Attempt 2: enter ~600ms after the re-render -> accepted.
	shortTrustTiming(t, 100*time.Millisecond)

	py := filepath.Join(t.TempDir(), "guarded-claude.py")
	if err := os.WriteFile(py, []byte(`
import sys, time

GUARD = 0.4

def render():
    sys.stdout.write("\x1b[2G\xe2\x9d\xaf\x1b[4GNo,\x1b[8Gexit\r\n\x1b[4GYes,\x1b[9GI\x1b[11Gtrust\x1b[17Gthis\x1b[22Gfolder\r\n")
    sys.stdout.flush()
    return time.time()

rendered = render()
while True:
    line = sys.stdin.readline()
    if not line:
        sys.exit(0)
    if time.time() - rendered < GUARD:
        # too fast: reject and re-render with selection reset
        rendered = render()
        continue
    break

sys.stdout.write("TRUSTED\r\n")
sys.stdout.flush()
while True:
    line = sys.stdin.readline()
    if not line:
        sys.exit(0)
    sys.stdout.write(line)
    sys.stdout.flush()
`), 0755); err != nil {
		t.Fatal(err)
	}

	m := newTestManager("/usr/bin/python3", "-u", py)
	proc, err := m.EnsureInteractive("guard1", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.ShutdownInteractive("guard1", time.Second)

	// The drain goroutine's auto-accept must get past the guard on its own:
	// attempt 1 is rejected, attempt 2 (slower) is accepted.
	waitFor(t, 10*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "TRUSTED")
	})

	if err := m.SendPrompt("guard1", "hello past guard"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, func() bool {
		return strings.Contains(proc.LastOutput(), "hello past guard")
	})

	// The guard must have rejected at least one attempt: the dialog rendered
	// more than once.
	out := compactTerminalText(proc.LastOutput())
	if strings.Count(out, "trustthisfolder") < 2 {
		t.Fatalf("expected the guard to force a re-render (>=2 dialog renders); output: %q", out)
	}
	if proc.IsDialogStuck() {
		t.Fatal("dialog reported stuck despite successful slow accept")
	}
}

// TestPreTrustDirectoryUsesClaudeEnvConfigDir verifies the pre-trust write
// lands in the config dir the spawned CLI will actually read: CLAUDE_ENV's
// CLAUDE_CONFIG_DIR takes precedence over the server's own environment.
func TestPreTrustDirectoryUsesClaudeEnvConfigDir(t *testing.T) {
	envDir := t.TempDir()
	claudeEnvDir := t.TempDir()
	project := t.TempDir()

	t.Setenv("CLAUDE_CONFIG_DIR", envDir)
	preTrustDirectory(project, []string{"CLAUDE_CONFIG_DIR=" + claudeEnvDir})

	data, err := os.ReadFile(filepath.Join(claudeEnvDir, ".claude.json"))
	if err != nil {
		t.Fatalf("expected .claude.json in CLAUDE_ENV config dir: %v", err)
	}
	resolved := project
	if r, err := filepath.EvalSymlinks(project); err == nil {
		resolved = r
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	projects, _ := cfg["projects"].(map[string]any)
	proj, _ := projects[resolved].(map[string]any)
	if proj == nil || proj["hasTrustDialogAccepted"] != true {
		t.Fatalf("trust flag not written for %s: %v", resolved, cfg)
	}

	if _, err := os.Stat(filepath.Join(envDir, ".claude.json")); !os.IsNotExist(err) {
		t.Fatalf("pre-trust leaked into the server's own CLAUDE_CONFIG_DIR (%s)", envDir)
	}

	// Without a CLAUDE_ENV override, the server env is used.
	preTrustDirectory(project, nil)
	if _, err := os.Stat(filepath.Join(envDir, ".claude.json")); err != nil {
		t.Fatalf("expected fallback write to env config dir: %v", err)
	}
}

// slowExitScript returns a fake interactive CLI that touches marker when it
// reads /exit, then lingers briefly before exiting, modelling the real CLI's
// shutdown window. Tests poll for marker instead of sleeping a fixed time.
func slowExitScript(marker string) string {
	return fmt.Sprintf(`while IFS= read -r line; do
  case "$line" in *"/exit"*) : > %q; sleep 0.4; exit 0;; esac
done
`, marker)
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	waitFor(t, 5*time.Second, func() bool {
		_, err := os.Stat(path)
		return err == nil
	})
}

// Issue #390: a message that arrives while the reaper is shutting a session
// down must not be handed the dying process — EnsureInteractive has to wait
// for the shutdown to finish and spawn a fresh one.
func TestEnsureInteractiveDuringShutdownSpawnsFreshProcess(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "exit-seen")
	m := newTestManager(writeScript(t, slowExitScript(marker)))
	old, err := m.EnsureInteractive("s390a", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.ShutdownInteractive("s390a", time.Second) })

	shutdownDone := make(chan struct{})
	go func() {
		_ = m.ShutdownInteractive("s390a", 5*time.Second)
		close(shutdownDone)
	}()
	waitForFile(t, marker) // /exit typed and read, process still exiting

	proc, err := m.EnsureInteractive("s390a", InteractiveOpts{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-old.Done:
	default:
		t.Fatal("EnsureInteractive returned before the old process finished exiting")
	}
	if proc == old {
		t.Fatal("EnsureInteractive returned the process being shut down")
	}
	<-shutdownDone
	select {
	case <-proc.Done:
		t.Fatal("respawned process exited")
	case <-time.After(300 * time.Millisecond):
	}
	if !m.IsInteractiveRunning("s390a") {
		t.Fatal("respawned process not registered")
	}
}

// Issue #390 (review round 1): a message that arrives while the reaper is
// shutting an interactive session down must observe the reap callback's side
// effects (idle reset, reap notice) BEFORE it proceeds, never after.
// MarkInteractiveRequest blocks until the reap, including its callback, has
// finished.
func TestMarkInteractiveRequestWaitsForReapCallback(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "exit-seen")
	m := newTestManager(writeScript(t, slowExitScript(marker)))
	if _, err := m.EnsureInteractive("s390c", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.ShutdownInteractive("s390c", time.Second) })

	var mu sync.Mutex
	var order []string
	record := func(s string) { mu.Lock(); order = append(order, s); mu.Unlock() }
	m.SetReapCallback(func(string, time.Duration) {
		time.Sleep(100 * time.Millisecond) // slow DB write + broadcast
		record("reap-callback")
	})

	time.Sleep(20 * time.Millisecond)
	reapDone := make(chan struct{})
	go func() { m.ReapIdle(10 * time.Millisecond); close(reapDone) }()
	waitForFile(t, marker)

	m.MarkInteractiveRequest("s390c")
	record("request")
	<-reapDone

	mu.Lock()
	defer mu.Unlock()
	if len(order) != 2 || order[0] != "reap-callback" || order[1] != "request" {
		t.Fatalf("order = %v, want [reap-callback request]", order)
	}
}

// Issue #390 (review round 1): a request marked before the reaper takes the
// session lock keeps the process alive and fires no reap callback.
func TestMarkInteractiveRequestBeforeReapPreventsReap(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "exit-seen")
	m := newTestManager(writeScript(t, slowExitScript(marker)))
	if _, err := m.EnsureInteractive("s390d", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.ShutdownInteractive("s390d", time.Second) })

	m.SetBackgroundActivityFn(func(id string) time.Time {
		m.MarkInteractiveRequest(id) // message lands after candidate selection
		return time.Time{}
	})
	reaped := false
	m.SetReapCallback(func(string, time.Duration) { reaped = true })

	time.Sleep(20 * time.Millisecond)
	m.ReapIdle(10 * time.Millisecond)

	if reaped {
		t.Fatal("reap callback fired for a session with a pending request")
	}
	if !m.IsInteractiveRunning("s390d") {
		t.Fatal("session with a pending request was reaped")
	}
}

// Issue #390: ReapIdle must re-check idleness under the session lock so a
// message that touches the session after candidate selection is not lost to
// a stale reap.
func TestReapIdleSkipsInteractiveTouchedAfterSelection(t *testing.T) {
	m := newTestManager(writeScript(t, slowExitScript(filepath.Join(t.TempDir(), "exit-seen"))))
	if _, err := m.EnsureInteractive("s390b", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.ShutdownInteractive("s390b", time.Second) })

	m.SetBackgroundActivityFn(func(id string) time.Time {
		m.TouchInteractive(id) // a message lands between selection and reap
		return time.Time{}
	})
	reaped := false
	m.SetReapCallback(func(string, time.Duration) { reaped = true })

	time.Sleep(20 * time.Millisecond)
	m.ReapIdle(10 * time.Millisecond)

	if reaped {
		t.Fatal("reap callback fired for a session touched after selection")
	}
	if !m.IsInteractiveRunning("s390b") {
		t.Fatal("session touched after selection was reaped")
	}
}

func TestHarnessCauseValues(t *testing.T) {
	want := map[HarnessCause]string{
		CauseTurnLimit:         "turn_limit",
		CauseStopButton:        "stop_button",
		CausePermissionTimeout: "permission_timeout",
		CauseWorkflowCancel:    "workflow_cancel",
		CauseWorkflowTimeout:   "workflow_timeout",
		// Literal: the string is persisted in harness_interrupt rows (#414).
		HarnessCause("message_dismissed_prompt"): "message_dismissed_prompt",
	}
	for c, s := range want {
		if string(c) != s {
			t.Errorf("cause %q, want %q", c, s)
		}
		if !c.Valid() {
			t.Errorf("cause %q not Valid", c)
		}
	}
	if HarnessCause("bogus").Valid() || HarnessCause("").Valid() {
		t.Error("unknown cause reported Valid")
	}
}

// Shutdown (kill, clear, resume, delete) and the idle reaper are not harness
// interrupts of a tool call: the reaper only fires on idle processes, and the
// teardown callers either end the conversation or are the user's own action.
// Recording a cause there would make the next prompt claim a tool rejection
// that never happened, so neither records one.
func TestShutdownInteractiveRecordsNoHarnessCause(t *testing.T) {
	m := newTestManager("cat")
	if _, err := m.EnsureInteractive("s-exit", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := m.ShutdownInteractive("s-exit", time.Second); err != nil {
		t.Fatal(err)
	}
	if cause, ok := m.PendingHarnessInterrupt("s-exit"); ok {
		t.Fatalf("shutdown recorded harness cause %q", cause)
	}
}

// Teardown ends the session's conversation (kill/clear/resume/delete), so a
// pending cause from before it must not leak into a later prompt or linger.
func TestTeardownClearsPendingHarnessCause(t *testing.T) {
	m := newTestManager("cat")
	if _, err := m.EnsureInteractive("s-td", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := m.InterruptInteractiveWithCause("s-td", CauseTurnLimit); err != nil {
		t.Fatal(err)
	}
	if err := m.TeardownWithReason("s-td", time.Second, ShutdownReasonKill); err != nil {
		t.Fatal(err)
	}
	if cause, ok := m.PendingHarnessInterrupt("s-td"); ok {
		t.Fatalf("teardown left harness cause %q pending", cause)
	}
}

// The reaper only shuts down idle processes, so it records nothing itself and
// keeps an earlier pending cause for the resumed session's next prompt.
func TestReapIdleInteractiveKeepsPendingCauseAndRecordsNone(t *testing.T) {
	m := newTestManager(writeScript(t, slowExitScript(filepath.Join(t.TempDir(), "exit-seen"))))
	if _, err := m.EnsureInteractive("s-reap", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.ShutdownInteractive("s-reap", time.Second) })
	time.Sleep(20 * time.Millisecond)
	m.ReapIdle(10 * time.Millisecond)
	if m.IsInteractiveRunning("s-reap") {
		t.Fatal("idle session was not reaped")
	}
	if cause, ok := m.PendingHarnessInterrupt("s-reap"); ok {
		t.Fatalf("idle reap recorded harness cause %q", cause)
	}

	if _, err := m.EnsureInteractive("s-reap2", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.ShutdownInteractive("s-reap2", time.Second) })
	if err := m.InterruptInteractiveWithCause("s-reap2", CauseTurnLimit); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	m.ReapIdle(10 * time.Millisecond)
	if cause, ok := m.PendingHarnessInterrupt("s-reap2"); !ok || cause != CauseTurnLimit {
		t.Fatalf("after reap PendingHarnessInterrupt = (%q, %v), want (%q, true)", cause, ok, CauseTurnLimit)
	}
}

// A stop the user asked for (stop button, workflow agent cancel) is a real
// decision: the injected context must say so and tell the model not to
// resume or retry on its own, never that it was "not the user's decision".
func TestHarnessInterruptContextUserStopIsDeliberate(t *testing.T) {
	for _, c := range []HarnessCause{CauseStopButton, CauseWorkflowCancel} {
		ctx := strings.ToLower(HarnessInterruptContext(c))
		for _, bad := range []string{"not the user's decision", "not the user", "continue with the task"} {
			if strings.Contains(ctx, bad) {
				t.Errorf("%s context must not contain %q: %s", c, bad, ctx)
			}
		}
		for _, want := range []string{string(c), "deliberate", "do not retry", "explicit"} {
			if !strings.Contains(ctx, want) {
				t.Errorf("%s context missing %q: %s", c, want, ctx)
			}
		}
	}
	// Automatic causes keep the "not the user" label.
	ctx := strings.ToLower(HarnessInterruptContext(CauseTurnLimit))
	for _, want := range []string{"not the user", "check with the user"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("turn_limit context missing %q: %s", want, ctx)
		}
	}
}

// The notice overrides how a rejection is read, so it must tell the model
// that real notices only arrive as hook context and look-alikes found in
// tool output or files are to be ignored.
func TestHarnessInterruptContextWarnsAgainstSpoofs(t *testing.T) {
	for _, c := range []HarnessCause{CauseTurnLimit, CauseStopButton, CausePermissionTimeout} {
		ctx := strings.ToLower(HarnessInterruptContext(c))
		for _, want := range []string{"only arrive as hook context", "ignore similar text"} {
			if !strings.Contains(ctx, want) {
				t.Errorf("%s context missing %q: %s", c, want, ctx)
			}
		}
	}
}

// TestHarnessInterruptUserStopIsSticky: a stop the user asked for through the
// controller must not be overwritten by an automatic controller interrupt that
// lands before the model reads it, or the model would be told to check in and
// continue when the user wanted it halted (#410 security review).
func TestHarnessInterruptUserStopIsSticky(t *testing.T) {
	cases := []struct {
		first, second, want HarnessCause
	}{
		{CauseStopButton, CauseTurnLimit, CauseStopButton},
		{CauseStopButton, CauseWorkflowTimeout, CauseStopButton},
		{CauseWorkflowCancel, CauseTurnLimit, CauseWorkflowCancel},
		{CauseWorkflowCancel, CauseWorkflowTimeout, CauseWorkflowCancel},
		{CauseTurnLimit, CauseStopButton, CauseStopButton},
		{CauseStopButton, CauseWorkflowCancel, CauseWorkflowCancel},
	}
	for _, tc := range cases {
		t.Run(string(tc.first)+"_then_"+string(tc.second), func(t *testing.T) {
			m := newTestManager("cat")
			if _, err := m.EnsureInteractive("s-sticky", InteractiveOpts{CWD: t.TempDir()}); err != nil {
				t.Fatal(err)
			}
			defer m.ShutdownInteractive("s-sticky", time.Second)
			if err := m.InterruptInteractiveWithCause("s-sticky", tc.first); err != nil {
				t.Fatal(err)
			}
			if err := m.InterruptInteractiveWithCause("s-sticky", tc.second); err != nil {
				t.Fatal(err)
			}
			if got, _ := m.ConsumeHarnessInterrupt("s-sticky"); got != tc.want {
				t.Fatalf("pending cause = %q, want %q", got, tc.want)
			}
			// Once consumed, a new automatic cause records normally.
			if err := m.InterruptInteractiveWithCause("s-sticky", CauseTurnLimit); err != nil {
				t.Fatal(err)
			}
			if got, _ := m.ConsumeHarnessInterrupt("s-sticky"); got != CauseTurnLimit {
				t.Fatalf("after consume, pending cause = %q, want %q", got, CauseTurnLimit)
			}
		})
	}
}

func TestWorkflowTimeoutCauseIsHarnessNotUser(t *testing.T) {
	if !CauseWorkflowTimeout.Valid() {
		t.Fatal("workflow_timeout must be a valid cause")
	}
	if CauseWorkflowTimeout.UserInitiated() {
		t.Fatal("a workflow timeout is automatic, not a user stop")
	}
	ctx := strings.ToLower(HarnessInterruptContext(CauseWorkflowTimeout))
	for _, want := range []string{"workflow_timeout", "not the user", "check with the user"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("context missing %q: %s", want, ctx)
		}
	}
	if !strings.Contains(CauseWorkflowTimeout.Description(), "timed out") {
		t.Errorf("description = %q, want it to say the step timed out", CauseWorkflowTimeout.Description())
	}
}

// A pending cause has no expiry and is consumed by the next prompt, however
// much later it comes, and the ESC may have landed with no tool call pending.
// So the notice must not assert a rejection exists, and must not tell the
// model to resume the old task unless the user's new message asks for it
// (#410 review round 3).
func TestHarnessInterruptContextDoesNotResumeOldTask(t *testing.T) {
	for _, c := range []HarnessCause{CauseTurnLimit, CauseWorkflowTimeout, CauseStopButton, CauseWorkflowCancel} {
		ctx := strings.ToLower(HarnessInterruptContext(c))
		for _, bad := range []string{"continue with the task", "the most recent tool rejection"} {
			if strings.Contains(ctx, bad) {
				t.Errorf("%s context must not contain %q: %s", c, bad, ctx)
			}
		}
	}
	for _, c := range []HarnessCause{CauseTurnLimit, CauseWorkflowTimeout} {
		ctx := strings.ToLower(HarnessInterruptContext(c))
		if !strings.Contains(ctx, "only if the next message asks") {
			t.Errorf("%s context must make resuming conditional on the next message: %s", c, ctx)
		}
	}
}

// After a turn-limit interrupt the next prompt is often the controller's own
// auto-continue (or /compact), not something the user typed. The automatic
// notice must not call that prompt the user's message (#410 review round 4).
func TestHarnessInterruptContextNextPromptMayBeAutomatic(t *testing.T) {
	for _, c := range []HarnessCause{CauseTurnLimit, CauseWorkflowTimeout} {
		ctx := strings.ToLower(HarnessInterruptContext(c))
		if strings.Contains(ctx, "user's new message") {
			t.Errorf("%s context calls the next prompt the user's message: %s", c, ctx)
		}
		if !strings.Contains(ctx, "automatic controller prompt") {
			t.Errorf("%s context must say the next prompt may be an automatic controller prompt: %s", c, ctx)
		}
	}
}

// ReplacesPending is the single sticky-stop rule shared by Manager and the
// API test mock: a pending user-initiated stop is never replaced by an
// automatic cause (#410 review round 4).
func TestHarnessCauseReplacesPending(t *testing.T) {
	cases := []struct {
		prev, next HarnessCause
		want       bool
	}{
		{CauseStopButton, CauseTurnLimit, false},
		{CauseStopButton, CauseWorkflowTimeout, false},
		{CauseWorkflowCancel, CauseTurnLimit, false},
		{CauseStopButton, CauseWorkflowCancel, true},
		{CauseTurnLimit, CauseStopButton, true},
		{CauseTurnLimit, CauseWorkflowTimeout, true},
		// A web message that dismissed a pending prompt is automatic: it
		// never replaces an unconsumed stop the user asked for (#414).
		{CauseStopButton, HarnessCause("message_dismissed_prompt"), false},
		{CauseTurnLimit, HarnessCause("message_dismissed_prompt"), true},
	}
	for _, tc := range cases {
		if got := tc.next.ReplacesPending(tc.prev); got != tc.want {
			t.Errorf("%s.ReplacesPending(%s) = %v, want %v", tc.next, tc.prev, got, tc.want)
		}
	}
}

// message_dismissed_prompt is an automatic harness cause: the model is told
// the dismissal was not the user's decision, and the description stays purely
// descriptive (behavioral guidance lives in HarnessInterruptContext) (#414).
func TestMessageDismissedPromptCause(t *testing.T) {
	c := HarnessCause("message_dismissed_prompt")
	if c.UserInitiated() {
		t.Error("message_dismissed_prompt reported UserInitiated")
	}
	if ctx := HarnessInterruptContext(c); !strings.Contains(ctx, "NOT the user's decision") || !strings.Contains(ctx, "message_dismissed_prompt") {
		t.Errorf("context = %q, want the not-the-user framing naming the cause", ctx)
	}
	d := strings.ToLower(c.Description())
	if !strings.Contains(d, "question") || !strings.Contains(d, "permission prompt") {
		t.Errorf("description = %q, want it to mention the dismissed question or permission prompt", d)
	}
	if strings.Contains(d, "re-ask") {
		t.Errorf("description = %q carries behavioral guidance; keep it descriptive", d)
	}
}

// workflow_cancel is classed as user-initiated, so its description must read
// as a stop from the controller app, not an automatic workflow action
// (#410 review round 3).
func TestWorkflowCancelDescriptionReadsAsUserStop(t *testing.T) {
	d := strings.ToLower(CauseWorkflowCancel.Description())
	if !strings.Contains(d, "from the controller app") {
		t.Errorf("workflow_cancel description = %q, want it to say it was cancelled from the controller app", d)
	}
	if strings.Contains(d, "a workflow cancelled") {
		t.Errorf("workflow_cancel description = %q reads as automatic", d)
	}
}

// Issue #416: every controller-initiated shutdown reports its cause so the
// API layer can record a DB row; nothing shuts a session down silently.
func TestTeardownWithReasonReportsShutdown(t *testing.T) {
	m := newTestManager("cat")
	type call struct{ id, reason string }
	var got []call
	m.SetShutdownCallback(func(id, reason string, err error) {
		if err != nil {
			t.Errorf("unexpected shutdown error: %v", err)
		}
		got = append(got, call{id, reason})
	})

	// Nothing running: no shutdown, no report.
	if err := m.TeardownWithReason("none", time.Second, "kill"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("teardown of idle session reported %v", got)
	}

	if _, err := m.EnsureInteractive("s-kill", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := m.TeardownWithReason("s-kill", time.Second, "kill"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (call{"s-kill", "kill"}) {
		t.Fatalf("shutdown reports = %v, want [{s-kill kill}]", got)
	}
}

func TestShutdownAllReportsServerShutdown(t *testing.T) {
	m := newTestManager("cat")
	var mu sync.Mutex
	reasons := map[string]string{}
	m.SetShutdownCallback(func(id, reason string, _ error) {
		mu.Lock()
		reasons[id] = reason
		mu.Unlock()
	})
	if _, err := m.EnsureInteractive("s-all", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	m.ShutdownAll(time.Second)
	mu.Lock()
	defer mu.Unlock()
	if reasons["s-all"] != ShutdownReasonServer {
		t.Fatalf("ShutdownAll reason = %q, want %q", reasons["s-all"], ShutdownReasonServer)
	}
}

// Review round 1 (#421): a teardown that fails must not be reported as a
// clean stop; the callback receives the error so the row can say so.
func TestTeardownWithReasonReportsFailure(t *testing.T) {
	m := newTestManager("cat")
	if _, err := m.EnsureProcess("s-fail", SpawnOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	orig := interruptProcessFn
	interruptProcessFn = func(*os.Process) error { return fmt.Errorf("signal refused") }
	t.Cleanup(func() {
		interruptProcessFn = orig
		_ = m.GracefulShutdown("s-fail", time.Second)
	})

	var calls int
	var gotErr error
	m.SetShutdownCallback(func(id, reason string, err error) {
		calls++
		gotErr = err
	})
	if err := m.TeardownWithReason("s-fail", time.Second, ShutdownReasonKill); err == nil {
		t.Fatal("TeardownWithReason returned nil for a failed interrupt")
	}
	if calls != 1 {
		t.Fatalf("callback calls = %d, want 1", calls)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "signal refused") {
		t.Fatalf("callback err = %v, want the interrupt failure", gotErr)
	}
}

// Review round 1 (#421): a session with both an interactive and a print
// process reports its teardown exactly once.
func TestTeardownWithReasonMixedBackendsReportsOnce(t *testing.T) {
	m := newTestManager("cat")
	if _, err := m.EnsureInteractive("s-mix", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnsureProcess("s-mix", SpawnOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	var calls int
	m.SetShutdownCallback(func(id, reason string, err error) {
		calls++
		if err != nil {
			t.Errorf("unexpected shutdown error: %v", err)
		}
	})
	if err := m.TeardownWithReason("s-mix", 2*time.Second, ShutdownReasonKill); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("callback calls = %d, want exactly 1", calls)
	}
}

// Review round 1 (#421): ShutdownAll reports each stopped session exactly
// once across print-backend and interactive processes, including a session
// present in both lists.
func TestShutdownAllReportsPrintAndMixedSessionsOnce(t *testing.T) {
	m := newTestManager("cat")
	if _, err := m.EnsureProcess("p-only", SpawnOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnsureInteractive("both", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnsureProcess("both", SpawnOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	counts := map[string]int{}
	m.SetShutdownCallback(func(id, reason string, err error) {
		mu.Lock()
		defer mu.Unlock()
		if reason != ShutdownReasonServer {
			t.Errorf("reason = %q, want %q", reason, ShutdownReasonServer)
		}
		counts[id]++
	})
	m.ShutdownAll(2 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	if counts["p-only"] != 1 || counts["both"] != 1 || len(counts) != 2 {
		t.Fatalf("shutdown reports = %v, want exactly one each for p-only and both", counts)
	}
}

// Review round 1 (#421): an idle reap is reported through onReap only; it
// must never also fire the shutdown callback (that would write two rows).
func TestReapIdleInteractiveDoesNotFireShutdownCallback(t *testing.T) {
	m := newTestManager(writeScript(t, slowExitScript(filepath.Join(t.TempDir(), "exit-seen"))))
	if _, err := m.EnsureInteractive("s-reap-only", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.ShutdownInteractive("s-reap-only", time.Second) })
	var reaps, shutdowns int
	m.SetReapCallback(func(string, time.Duration) { reaps++ })
	m.SetShutdownCallback(func(string, string, error) { shutdowns++ })
	time.Sleep(20 * time.Millisecond)
	m.ReapIdle(10 * time.Millisecond)
	if reaps != 1 || shutdowns != 0 {
		t.Fatalf("reaps=%d shutdowns=%d, want 1 and 0", reaps, shutdowns)
	}
}
