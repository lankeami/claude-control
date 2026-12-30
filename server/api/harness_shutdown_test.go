package api

import (
	"net/http"
	"os"
	"path/filepath"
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
	mock.RecordHarnessShutdown(sess.ID, managed.ShutdownReasonIdleReap)

	out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
	if out.HookSpecificOutput == nil {
		t.Fatal("user_prompt_submit after controller shutdown: no hookSpecificOutput")
	}
	// The handler passes the managed text through whole, including the
	// harness authenticity suffix (review round 1, #422).
	if ctx, want := out.HookSpecificOutput.AdditionalContext, managed.HarnessShutdownContext(managed.ShutdownReasonIdleReap); ctx != want {
		t.Errorf("additionalContext = %q, want %q", ctx, want)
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
	mock.RecordHarnessShutdown(sess.ID, managed.ShutdownReasonKill)

	out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
	if out.HookSpecificOutput == nil {
		t.Fatal("no hookSpecificOutput")
	}
	// Both notes arrive whole, interrupt first, separated by a blank line
	// (review round 1 of this PR's re-review, #422).
	want := managed.HarnessInterruptContext(managed.CauseTurnLimit) + "\n\n" + managed.HarnessShutdownContext(managed.ShutdownReasonKill)
	if ctx := out.HookSpecificOutput.AdditionalContext; ctx != want {
		t.Errorf("additionalContext = %q, want %q", ctx, want)
	}
	// Both notes were consumed by the first prompt (review round 1, #422).
	if out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`); out.HookSpecificOutput != nil {
		t.Fatalf("a note was delivered twice: %+v", *out.HookSpecificOutput)
	}
}

// Review round 1 (#422): resuming a different CLI conversation while no
// process runs must drop a pending shutdown note; that conversation never
// received the controller's /exit.
func TestResumeHandlerDropsHarnessNotes(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	ts, store, mock := setupMockTestServer(t)
	cwd := t.TempDir()
	sess, err := store.CreateManagedSession(cwd, "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	projDir := filepath.Join(cfg, "projects", claudeProjectDir(cwd))
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const target = "11111111-2222-3333-4444-666666666666"
	index := `{"version":1,"entries":[{"sessionId":"` + target + `","firstPrompt":"hi"}]}`
	if err := os.WriteFile(filepath.Join(projDir, "sessions-index.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	mock.RecordHarnessShutdown(sess.ID, managed.ShutdownReasonIdleReap)
	// A pending interrupt cause belongs to the old conversation too.
	if err := mock.InterruptInteractiveWithCause(sess.ID, managed.CauseTurnLimit); err != nil {
		t.Fatal(err)
	}

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/resume", strings.NewReader(`{"session_id":"`+target+`"}`))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if r, ok := mock.ConsumeHarnessShutdown(sess.ID); ok {
		t.Fatalf("stale %q shutdown note survived resume into a different conversation", r)
	}
	if c, ok := mock.ConsumeHarnessInterrupt(sess.ID); ok {
		t.Fatalf("stale %v interrupt cause survived resume into a different conversation", c)
	}
}
