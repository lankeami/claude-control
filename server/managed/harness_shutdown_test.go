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

// Kill keeps the conversation resumable and types /exit, so it must leave
// the note. Delete, clear and resume end the conversation (resume switches
// the session to a different CLI conversation that never saw this /exit), so
// they leave nothing behind. Review round 1 (#422).
func TestTeardownHarnessShutdownNote(t *testing.T) {
	for _, tc := range []struct {
		reason string
		want   bool
	}{
		{ShutdownReasonKill, true},
		{ShutdownReasonResume, false},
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

// Review round 1 (#422): the same set of reasons ends the conversation for
// the shutdown note and for the reaper's durable shutdown row.
func TestReasonEndsConversation(t *testing.T) {
	for reason, want := range map[string]bool{
		ShutdownReasonClear:       true,
		ShutdownReasonDelete:      true,
		ShutdownReasonResume:      true,
		ShutdownReasonKill:        false,
		ShutdownReasonServer:      false,
		"idle reap":               false,
		shutdownReasonUnspecified: false,
	} {
		if got := ReasonEndsConversation(reason); got != want {
			t.Errorf("ReasonEndsConversation(%q) = %v, want %v", reason, got, want)
		}
	}
}

// Review round 1 (#422): a note left by an idle reap must not survive a later
// clear, delete or resume made while no process is running; otherwise it
// mislabels the first prompt of the new conversation (and leaks on delete).
func TestConversationEndingTeardownWithoutProcessDropsNote(t *testing.T) {
	for _, reason := range []string{ShutdownReasonClear, ShutdownReasonDelete, ShutdownReasonResume} {
		t.Run(reason, func(t *testing.T) {
			m := newTestManager(writeScript(t, slowExitScript(filepath.Join(t.TempDir(), "exit-seen"))))
			id := "s-stale-" + reason
			if _, err := m.EnsureInteractive(id, InteractiveOpts{CWD: t.TempDir()}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = m.ShutdownInteractive(id, time.Second) })
			time.Sleep(20 * time.Millisecond)
			m.ReapIdle(10 * time.Millisecond)
			if m.IsInteractiveRunning(id) {
				t.Fatal("idle session was not reaped")
			}
			if err := m.TeardownWithReason(id, time.Second, reason); err != nil {
				t.Fatal(err)
			}
			if r, ok := m.ConsumeHarnessShutdown(id); ok {
				t.Fatalf("stale %q note survived %s with no process", r, reason)
			}
		})
	}
}

// Review round 1 (#422): the resume handler only tears down when a process
// runs, so it drops pending notes through DropHarnessNotes once the session
// points at a different conversation.
func TestDropHarnessNotes(t *testing.T) {
	m := newTestManager("cat")
	m.recordHarnessShutdown("s-drop", "idle reap")
	m.mu.Lock()
	m.harnessInterrupts["s-drop"] = CauseTurnLimit
	m.mu.Unlock()
	m.DropHarnessNotes("s-drop")
	if _, ok := m.ConsumeHarnessShutdown("s-drop"); ok {
		t.Error("shutdown note survived DropHarnessNotes")
	}
	if _, ok := m.ConsumeHarnessInterrupt("s-drop"); ok {
		t.Error("interrupt cause survived DropHarnessNotes")
	}
}

// Review round 1 (#422): the note lives only in memory, so a server shutdown
// cannot deliver it after the restart; it records none. A direct
// ShutdownInteractive call keeps the conversation and records one.
func TestServerAndDirectShutdownNotes(t *testing.T) {
	m := newTestManager("cat")
	if _, err := m.EnsureInteractive("s-srv", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	m.ShutdownAll(time.Second)
	if r, ok := m.ConsumeHarnessShutdown("s-srv"); ok {
		t.Fatalf("server shutdown recorded an in-memory note %q that cannot outlive the process", r)
	}

	if _, err := m.EnsureInteractive("s-direct", InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := m.ShutdownInteractive("s-direct", time.Second); err != nil {
		t.Fatal(err)
	}
	if r, ok := m.ConsumeHarnessShutdown("s-direct"); !ok || r != shutdownReasonUnspecified {
		t.Fatalf("direct shutdown note = (%q, %v), want (%q, true)", r, ok, shutdownReasonUnspecified)
	}
}
