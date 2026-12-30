package api

import (
	"strings"
	"testing"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// Issue #412 / #413: after a controller shutdown typed /exit, the next
// UserPromptSubmit labels that /exit as the harness's, once.
func TestHarnessShutdownAdditionalContext(t *testing.T) {
	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-shutdown", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)
	mock.RecordHarnessShutdown(sess.ID, "idle reap")

	out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
	if out.HookSpecificOutput == nil {
		t.Fatal("user_prompt_submit after controller shutdown: no hookSpecificOutput")
	}
	ctx := out.HookSpecificOutput.AdditionalContext
	for _, want := range []string{"/exit", "idle reap", "not the user"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("additionalContext missing %q: %s", want, ctx)
		}
	}
	if out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`); out.HookSpecificOutput != nil {
		t.Fatalf("shutdown note delivered twice: %+v", *out.HookSpecificOutput)
	}
}

// A pending interrupt cause and a shutdown note are both delivered on the
// same prompt; neither hides the other.
func TestHarnessShutdownAndInterruptBothDelivered(t *testing.T) {
	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-shutdown2", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)
	if err := mock.InterruptInteractiveWithCause(sess.ID, managed.CauseTurnLimit); err != nil {
		t.Fatal(err)
	}
	mock.RecordHarnessShutdown(sess.ID, "kill")

	out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
	if out.HookSpecificOutput == nil {
		t.Fatal("no hookSpecificOutput")
	}
	ctx := out.HookSpecificOutput.AdditionalContext
	for _, want := range []string{"turn limit", "/exit", "kill"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("additionalContext missing %q: %s", want, ctx)
		}
	}
}
