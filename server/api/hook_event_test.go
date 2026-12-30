package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

func postHookEvent(ts *httptest.Server, sessionID, body string) (*http.Response, error) {
	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sessionID+"/hook-event", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	return http.DefaultClient.Do(req)
}

func TestHookEventStopSignalsManager(t *testing.T) {
	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-stop", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)

	resp, err := postHookEvent(ts, sess.ID, `{"event":"stop"}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	select {
	case <-mock.StopEvents(sess.ID):
	case <-time.After(time.Second):
		t.Fatal("stop not signaled to manager")
	}
}

func TestHookEventSessionStartUpdatesIDAndTranscript(t *testing.T) {
	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-start", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	body := `{"event":"session_start","claude_session_id":"forked-uuid","transcript_path":"/tmp/forked.jsonl"}`
	resp, err := postHookEvent(ts, sess.ID, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	updated, _ := store.GetSessionByID(sess.ID)
	if updated.ClaudeSessionID != "forked-uuid" {
		t.Errorf("claude_session_id = %s", updated.ClaudeSessionID)
	}
	mock.mu.Lock()
	calls := append([]string{}, mock.SetTranscriptCalls...)
	mock.mu.Unlock()
	if len(calls) != 1 || calls[0] != sess.ID+":/tmp/forked.jsonl" {
		t.Errorf("SetTranscript calls = %v", calls)
	}
}

func TestHookEventNotificationBroadcasts(t *testing.T) {
	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-notif", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := postHookEvent(ts, sess.ID, `{"event":"notification","message":"Claude needs permission to use WebFetch"}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	select {
	case msg := <-ch:
		if !strings.Contains(msg, `"notification"`) || !strings.Contains(msg, "WebFetch") {
			t.Errorf("broadcast = %s", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("notification not broadcast")
	}

	msgs, _ := store.ListMessages(sess.ID)
	found := false
	for _, m := range msgs {
		if m.Role == "system" && strings.Contains(m.Content, "WebFetch") {
			found = true
		}
	}
	if !found {
		t.Error("notification not persisted as system message")
	}
}

func TestHookEventNotificationSuppressedWhilePermissionPending(t *testing.T) {
	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-notif-perm", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	// Start a blocking permission request (the PermissionRequest hook path).
	permDone := make(chan struct{})
	go func() {
		defer close(permDone)
		req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-request",
			strings.NewReader(`{"tool_name":"WebFetch","description":"fetch","input":{"url":"https://x"}}`))
		req.Header.Set("Authorization", "Bearer test-api-key")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
	}()

	// The input_request broadcast proves the pending permission is registered.
	select {
	case msg := <-ch:
		if !strings.Contains(msg, `"input_request"`) {
			t.Fatalf("expected input_request broadcast, got %s", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("input_request not broadcast")
	}

	// The TUI's redundant "needs your permission" notification must be dropped
	// while the actionable permission card is pending.
	resp, err := postHookEvent(ts, sess.ID, `{"event":"notification","message":"Claude needs your permission to use WebFetch"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	select {
	case msg := <-ch:
		t.Errorf("notification should be suppressed while permission pending, got broadcast: %s", msg)
	case <-time.After(200 * time.Millisecond):
	}

	msgs, _ := store.ListMessages(sess.ID)
	for _, m := range msgs {
		if m.Role == "system" && strings.Contains(m.Content, "needs your permission") {
			t.Error("notification persisted despite pending permission")
		}
	}

	// Unblock the long-poll.
	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-respond",
		strings.NewReader(`{"decision":"deny"}`))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
	}
	<-permDone
}

func TestHookEventQuestionRegistersPendingAndBroadcasts(t *testing.T) {
	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-question", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	body := `{"event":"question","tool_use_id":"toolu_q1","tool_input":{"questions":[{"question":"Which color?","header":"Color","options":[{"label":"Red"},{"label":"Blue"}]}]}}`
	resp, err := postHookEvent(ts, sess.ID, body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	select {
	case msg := <-ch:
		if !strings.Contains(msg, `"pending_question"`) || !strings.Contains(msg, "Which color?") {
			t.Errorf("broadcast = %s", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("pending_question not broadcast")
	}

	req, _ := http.NewRequest("GET", ts.URL+"/api/sessions/"+sess.ID+"/pending-question", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	getResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer getResp.Body.Close()
	var buf strings.Builder
	if _, err := io.Copy(&buf, getResp.Body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"pending":true`) || !strings.Contains(buf.String(), "toolu_q1") {
		t.Errorf("pending-question = %s", buf.String())
	}

	// A duplicate detection of the same tool_use_id (transcript flush at
	// resolution time) must not re-broadcast the card.
	resp2, err := postHookEvent(ts, sess.ID, body)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	select {
	case msg := <-ch:
		t.Errorf("duplicate question re-broadcast: %s", msg)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestHookEventQuestionInvalidPayloadReturns400(t *testing.T) {
	ts, store, _ := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-question-bad", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postHookEvent(ts, sess.ID, `{"event":"question","tool_use_id":"toolu_q2","tool_input":{}}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestHookEventUnknownSessionReturns404(t *testing.T) {
	ts, _, _ := setupMockTestServer(t)
	resp, err := postHookEvent(ts, "missing", `{"event":"stop"}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestHookEventUnknownEventReturns400(t *testing.T) {
	ts, store, _ := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-bad", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postHookEvent(ts, sess.ID, `{"event":"mystery"}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestHookEventSessionStartSetsInitialized(t *testing.T) {
	ts, store, _ := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-init", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Initialized {
		t.Fatal("precondition: new session must not be initialized")
	}

	resp, err := postHookEvent(ts, sess.ID, `{"event":"session_start","claude_session_id":"cid-1","transcript_path":"/tmp/t.jsonl"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	updated, _ := store.GetSessionByID(sess.ID)
	if !updated.Initialized {
		t.Fatal("session_start must mark the session initialized (CLI session now exists; next spawn must --resume)")
	}
}

type hookAdditionalContext struct {
	HookSpecificOutput *struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

func postHookEventDecode(t *testing.T, ts *httptest.Server, sessionID, body string) hookAdditionalContext {
	t.Helper()
	resp, err := postHookEvent(ts, sessionID, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: status = %d body=%s", body, resp.StatusCode, raw)
	}
	var out hookAdditionalContext
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: decode %q: %v", body, raw, err)
	}
	return out
}

// TestHarnessInterruptAdditionalContext: once a controller-originated
// interrupt is pending, the next UserPromptSubmit hook-event response carries
// additionalContext telling the model the rejection/interrupt came from the
// claude-controller harness (with its cause), not the user. It is delivered
// exactly once and never when no harness interrupt occurred.
func TestHarnessInterruptAdditionalContext(t *testing.T) {
	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-harness", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)

	// No harness interrupt: nothing injected.
	for _, ev := range []string{`{"event":"user_prompt_submit"}`, `{"event":"stop"}`} {
		if out := postHookEventDecode(t, ts, sess.ID, ev); out.HookSpecificOutput != nil {
			t.Fatalf("%s without harness interrupt injected context: %+v", ev, *out.HookSpecificOutput)
		}
	}

	if err := mock.InterruptInteractiveWithCause(sess.ID, managed.CauseTurnLimit); err != nil {
		t.Fatal(err)
	}

	// Stop cannot carry additionalContext; it must not swallow the cause.
	if out := postHookEventDecode(t, ts, sess.ID, `{"event":"stop"}`); out.HookSpecificOutput != nil {
		t.Fatalf("stop injected context: %+v", *out.HookSpecificOutput)
	}

	out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
	if out.HookSpecificOutput == nil {
		t.Fatal("user_prompt_submit after harness interrupt: no hookSpecificOutput")
	}
	if out.HookSpecificOutput.HookEventName != "UserPromptSubmit" {
		t.Errorf("hookEventName = %q", out.HookSpecificOutput.HookEventName)
	}
	ctx := strings.ToLower(out.HookSpecificOutput.AdditionalContext)
	for _, want := range []string{"claude-controller", "harness", "turn limit", "not the user", "check with the user"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("additionalContext missing %q: %s", want, out.HookSpecificOutput.AdditionalContext)
		}
	}

	// Delivered once only.
	if out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`); out.HookSpecificOutput != nil {
		t.Fatalf("harness context delivered twice: %+v", *out.HookSpecificOutput)
	}
}

// TestStopButtonThenTurnLimitKeepsDeliberateStop: the stop button pressed
// mid-turn, followed by a turn-limit ESC before the next prompt, must still
// tell the model it was a deliberate stop, never "not the user, continue"
// (#410 review round 3: the mock mirrors managed.Manager's sticky rule).
func TestStopButtonThenTurnLimitKeepsDeliberateStop(t *testing.T) {
	old := escStopFallback
	escStopFallback = 10 * time.Millisecond
	defer func() { escStopFallback = old }()

	ts, store, mock := setupMockTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/hook-sticky", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)
	store.UpdateActivityState(sess.ID, "working")

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/interrupt", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("interrupt status = %d", resp.StatusCode)
	}
	if err := mock.InterruptInteractiveWithCause(sess.ID, managed.CauseTurnLimit); err != nil {
		t.Fatal(err)
	}

	out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
	if out.HookSpecificOutput == nil {
		t.Fatal("user_prompt_submit after stop button: no hookSpecificOutput")
	}
	ctx := strings.ToLower(out.HookSpecificOutput.AdditionalContext)
	for _, want := range []string{"stop_button", "deliberate", "do not retry"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("additionalContext missing %q: %s", want, ctx)
		}
	}
	if strings.Contains(ctx, "not the user") {
		t.Errorf("a deliberate stop was relabeled as not the user: %s", ctx)
	}
}
