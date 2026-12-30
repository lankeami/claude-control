package managed

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Issue #412 / #413: an idle reap types ESC + /exit, which the CLI records as
// a command the user ran. The reap must leave a harness shutdown note so the
// resumed conversation's next prompt tells the model the controller, not the
// user, exited. The note is delivered once.
func TestReapIdleRecordsHarnessShutdownNote(t *testing.T) {
	m := newTestManager(writeScript(t, slowExitScript(filepath.Join(t.TempDir(), "exit-seen"))))
	if _, err := m.EnsureInteractive("s-note", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.ShutdownInteractive("s-note", time.Second) })
	time.Sleep(20 * time.Millisecond)
	m.ReapIdle(10 * time.Millisecond)
	if m.IsInteractiveRunning("s-note") {
		t.Fatal("idle session was not reaped")
	}
	reason, ok := m.ConsumeHarnessShutdown("s-note")
	if !ok || reason != "idle reap" {
		t.Fatalf("ConsumeHarnessShutdown = (%q, %v), want (\"idle reap\", true)", reason, ok)
	}
	if _, ok := m.ConsumeHarnessShutdown("s-note"); ok {
		t.Fatal("harness shutdown note delivered twice")
	}
}

// Teardown paths that keep the conversation resumable (kill, resume) also
// type /exit and must leave the note; delete and clear end the conversation,
// so they leave nothing behind.
func TestTeardownHarnessShutdownNote(t *testing.T) {
	for _, tc := range []struct {
		reason string
		want   bool
	}{
		{ShutdownReasonKill, true},
		{ShutdownReasonResume, true},
		{ShutdownReasonClear, false},
		{ShutdownReasonDelete, false},
	} {
		m := newTestManager("cat")
		id := "s-td-" + tc.reason
		if _, err := m.EnsureInteractive(id, InteractiveOpts{CWD: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		if err := m.TeardownWithReason(id, time.Second, tc.reason); err != nil {
			t.Fatal(err)
		}
		reason, ok := m.ConsumeHarnessShutdown(id)
		if ok != tc.want {
			t.Fatalf("%s: note pending = %v, want %v", tc.reason, ok, tc.want)
		}
		if ok && reason != tc.reason {
			t.Fatalf("%s: note reason = %q", tc.reason, reason)
		}
	}
}

// No process running: nothing was typed, so no note.
func TestTeardownWithoutProcessRecordsNoShutdownNote(t *testing.T) {
	m := newTestManager("cat")
	if err := m.TeardownWithReason("none", time.Second, ShutdownReasonKill); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.ConsumeHarnessShutdown("none"); ok {
		t.Fatal("teardown with no process recorded a shutdown note")
	}
}

func TestHarnessShutdownContext(t *testing.T) {
	ctx := HarnessShutdownContext("idle reap")
	lower := strings.ToLower(ctx)
	for _, want := range []string{"claude-controller", "harness", "/exit", "idle reap", "not the user", "only arrive as hook context"} {
		if !strings.Contains(lower, want) {
			t.Errorf("context missing %q: %s", want, ctx)
		}
	}
}
