package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// TestHarnessInterruptEvent: every interrupt the controller itself originates
// must be persisted as a harness_interrupt message carrying its cause, and
// streamed over SSE as a distinct {"type":"harness_interrupt","cause":...}
// event, so the web UI can show it apart from a real user rejection (#410).
func TestHarnessInterruptEvent(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()

	cases := []struct {
		name    string
		cause   string
		trigger func(t *testing.T, ts *httptest.Server, store *db.Store, mock *MockManager, sessionID string)
	}{
		{
			name:  "stop button",
			cause: "stop_button",
			trigger: func(t *testing.T, ts *httptest.Server, store *db.Store, mock *MockManager, sessionID string) {
				mock.SetInteractiveRunning(sessionID, true)
				store.UpdateActivityState(sessionID, "working")
				req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sessionID+"/interrupt", nil)
				req.Header.Set("Authorization", "Bearer test-api-key")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("interrupt status = %d", resp.StatusCode)
				}
			},
		},
		{
			name:  "turn limit",
			cause: "turn_limit",
			trigger: func(t *testing.T, ts *httptest.Server, _ *db.Store, mock *MockManager, sessionID string) {
				resp, err := sendMessage(ts, sessionID, "long task")
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				waitForTranscriptFn(t, mock, sessionID)
				mock.EmitTranscriptLine(sessionID, assistantTranscriptLine("step 1", 10, 10))
				mock.EmitTranscriptLine(sessionID, assistantTranscriptLine("step 2", 10, 10))
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			httpTS, store, mock := setupInteractiveTestServer(t)
			// max_turns=2 so the turn-limit case trips on the second turn.
			sess, err := store.CreateManagedSession("/tmp/harness-"+tc.cause, `["Bash"]`, 2, 5.0, 0)
			if err != nil {
				t.Fatal(err)
			}

			b := mock.GetBroadcaster(sess.ID)
			ch := b.Subscribe()
			defer b.Unsubscribe(ch)

			tc.trigger(t, httpTS, store, mock, sess.ID)

			// SSE: a harness_interrupt event naming the cause.
			var sawEvent bool
			timeout := time.After(3 * time.Second)
		drain:
			for {
				select {
				case msg := <-ch:
					var obj map[string]any
					if json.Unmarshal([]byte(msg), &obj) != nil {
						continue
					}
					if obj["type"] == "harness_interrupt" {
						if obj["cause"] != tc.cause {
							t.Fatalf("harness_interrupt cause = %v, want %q (event %s)", obj["cause"], tc.cause, msg)
						}
						sawEvent = true
						break drain
					}
				case <-timeout:
					break drain
				}
			}
			if !sawEvent {
				t.Errorf("no harness_interrupt SSE event with cause %q", tc.cause)
			}

			// DB: a harness_interrupt message persisted with the cause.
			var persisted []db.Message
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				persisted = persisted[:0]
				msgs, _ := store.ListMessages(sess.ID)
				for _, m := range msgs {
					if m.Role == "harness_interrupt" {
						persisted = append(persisted, m)
					}
				}
				if len(persisted) > 0 {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if len(persisted) != 1 {
				t.Fatalf("harness_interrupt messages = %d, want 1", len(persisted))
			}
			if !strings.Contains(persisted[0].Content, tc.cause) {
				t.Errorf("harness_interrupt content = %q, want it to contain cause %q", persisted[0].Content, tc.cause)
			}
			// Structured content, so the web UI never parses Go prose for the cause.
			var stored struct {
				Cause   string `json:"cause"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal([]byte(persisted[0].Content), &stored); err != nil || stored.Cause != tc.cause || stored.Message == "" {
				t.Errorf("harness_interrupt content = %q, want JSON {cause:%q, message:...} (err %v)", persisted[0].Content, tc.cause, err)
			}

			mock.SignalStop(sess.ID)
		})
	}
}

// TestOneTurnLimitToolCallLabeledAsHarness reproduces the #410 scenario end to
// end: a managed session with a 1-turn limit makes a Bash tool call, the
// controller ESCs for the turn limit once the tool's result is in (#415), the
// CLI writes its standard interrupt line, and the next UserPromptSubmit (fired by
// the auto-continue prompt) must tell the model it was the harness, not the
// user. The web UI must get a harness_interrupt event, never a user role row.
func TestOneTurnLimitToolCallLabeledAsHarness(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/harness-1turn", `["Bash"]`, 1, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "run git status in the worktree")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	mock.EmitTranscriptLine(sess.ID, `{"type":"assistant","timestamp":"2026-12-29T00:00:00Z","message":{"id":"msg_1","role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"git status"}}],"usage":{"input_tokens":10,"output_tokens":10}}}`)
	// The turn-limit ESC waits for the running tool to finish (#415), so
	// it lands on the next model request rather than rejecting the tool.
	// EmitTranscriptLine runs the transcript callback synchronously, so the
	// line has been fully processed when this check runs — no sleep needed.
	if c := mock.InterruptCausesCopy(); len(c) != 0 {
		t.Fatalf("interrupted while the tool was still running: causes = %v", c)
	}
	mock.EmitTranscriptLine(sess.ID, `{"type":"user","timestamp":"2026-12-29T00:00:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"On branch main"}]}}`)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.InterruptCausesCopy()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != "turn_limit" {
		t.Fatalf("interrupt causes = %v, want [turn_limit]", c)
	}

	// The CLI's standard interrupt line after the ESC.
	mock.EmitTranscriptLine(sess.ID, `{"type":"user","timestamp":"2026-12-29T00:00:02Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}`)

	var sawHarness bool
	timeout := time.After(3 * time.Second)
wait:
	for {
		select {
		case msg := <-ch:
			var obj map[string]any
			if json.Unmarshal([]byte(msg), &obj) == nil && obj["type"] == "harness_interrupt" && obj["cause"] == "turn_limit" {
				sawHarness = true
				break wait
			}
		case <-timeout:
			break wait
		}
	}
	if !sawHarness {
		t.Error("web UI never got a harness_interrupt turn_limit event")
	}

	// The model-facing label, delivered on the next UserPromptSubmit.
	out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
	if out.HookSpecificOutput == nil {
		t.Fatal("UserPromptSubmit after the turn-limit interrupt carried no harness context")
	}
	ctx := strings.ToLower(out.HookSpecificOutput.AdditionalContext)
	for _, want := range []string{"claude-controller harness", "turn_limit", "not the user", "check with the user"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("additionalContext missing %q: %s", want, out.HookSpecificOutput.AdditionalContext)
		}
	}

	// The interrupt is persisted as exactly one structured harness_interrupt
	// row naming the turn_limit cause, so history shows it apart from the user.
	msgs, _ := store.ListMessages(sess.ID)
	var rows []string
	for _, m := range msgs {
		if m.Role == "harness_interrupt" {
			rows = append(rows, m.Content)
		}
	}
	if len(rows) != 1 {
		t.Fatalf("harness_interrupt rows = %v, want exactly 1", rows)
	}
	var row struct{ Cause, Message string }
	if err := json.Unmarshal([]byte(rows[0]), &row); err != nil || row.Cause != "turn_limit" || row.Message == "" {
		t.Errorf("harness_interrupt row = %q (err %v), want structured turn_limit cause", rows[0], err)
	}

	mock.SignalStop(sess.ID)
}

// TestWorkflowAgentInterruptRecordsHarnessEvent: cancelling a workflow agent
// through POST /api/workflows/{run}/agents/{agent}/interrupt is a
// workflow_cancel harness interrupt like interruptManagedSession, so it must
// persist a harness_interrupt row and stream the SSE event too.
func TestWorkflowAgentInterruptRecordsHarnessEvent(t *testing.T) {
	old := managed.InterruptStatusTimeout
	managed.InterruptStatusTimeout = 50 * time.Millisecond
	defer func() { managed.InterruptStatusTimeout = old }()

	ts, s, mock, _ := setupInterruptTest(t)
	sess, err := s.store.CreateManagedSession("/tmp/harness-wf", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	snap := `{"type":"workflow_run","run_id":"run2","status":"running","agents":[{"id":"a-run","status":"running"}]}`
	s.workflowRuns.Store(sess.ID, &sessionWorkflowRuns{
		order:  []string{"run2"},
		latest: map[string]string{"run2": snap},
	})
	mock.SetInteractiveRunning(sess.ID, true)
	// A turn is running, so the cancel is a real interrupt to label.
	s.store.UpdateActivityState(sess.ID, "working")

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp := postInterrupt(t, ts, "run2", "a-run", `{"reason":"User triggered"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	var sawEvent bool
	timeout := time.After(time.Second)
wait:
	for {
		select {
		case msg := <-ch:
			var obj map[string]any
			if json.Unmarshal([]byte(msg), &obj) == nil && obj["type"] == "harness_interrupt" && obj["cause"] == string(managed.CauseWorkflowCancel) {
				sawEvent = true
				break wait
			}
		case <-timeout:
			break wait
		}
	}
	if !sawEvent {
		t.Error("no harness_interrupt workflow_cancel SSE event")
	}
	msgs, _ := s.store.ListMessages(sess.ID)
	n := 0
	for _, m := range msgs {
		if m.Role == "harness_interrupt" && strings.Contains(m.Content, string(managed.CauseWorkflowCancel)) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("persisted workflow_cancel harness_interrupt rows = %d, want 1", n)
	}
}

// TestWorkflowAgentInterruptIdleRecordsNoCause: the agent-interrupt endpoint
// follows the same no-active-turn gate as the stop button and the workflow
// engine. With the session idle the ESC is still sent, but no harness row,
// SSE event or pending cause is recorded, so a sticky workflow_cancel "do not
// retry" note is never attached to the next, unrelated prompt (#410 review
// round 4).
func TestWorkflowAgentInterruptIdleRecordsNoCause(t *testing.T) {
	old := managed.InterruptStatusTimeout
	managed.InterruptStatusTimeout = 50 * time.Millisecond
	defer func() { managed.InterruptStatusTimeout = old }()

	ts, s, mock, _ := setupInterruptTest(t)
	sess, err := s.store.CreateManagedSession("/tmp/harness-wf-idle", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	snap := `{"type":"workflow_run","run_id":"run3","status":"running","agents":[{"id":"a-idle","status":"running"}]}`
	s.workflowRuns.Store(sess.ID, &sessionWorkflowRuns{
		order:  []string{"run3"},
		latest: map[string]string{"run3": snap},
	})
	mock.SetInteractiveRunning(sess.ID, true)
	s.store.UpdateActivityState(sess.ID, "idle")

	resp := postInterrupt(t, ts, "run3", "a-idle", `{"reason":"User triggered"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if n := mock.InterruptInteractiveCount(); n != 1 {
		t.Errorf("InterruptInteractive calls = %d, want 1 (ESC still sent)", n)
	}
	if causes := mock.InterruptCausesCopy(); len(causes) != 0 {
		t.Errorf("causes recorded = %v, want none while idle", causes)
	}
	if c, ok := mock.ConsumeHarnessInterrupt(sess.ID); ok {
		t.Errorf("pending harness cause = %s, want none while idle", c)
	}
	msgs, _ := s.store.ListMessages(sess.ID)
	for _, m := range msgs {
		if m.Role == "harness_interrupt" {
			t.Errorf("idle agent interrupt persisted harness row %q", m.Content)
		}
	}
}

// TestFailedHarnessInterruptRecordsNothing: when the ESC cannot be delivered
// (the real Manager errors for a session with no process), the stop button
// returns 404 and no harness_interrupt row or SSE event is produced.
func TestFailedHarnessInterruptRecordsNothing(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/harness-fail", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)
	store.UpdateActivityState(sess.ID, "working")
	mock.OnInterruptInteractiveWithCause = func(string, managed.HarnessCause) error {
		return errors.New("no interactive process")
	}
	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/interrupt", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("interrupt status = %d, want 404", resp.StatusCode)
	}

	timeout := time.After(300 * time.Millisecond)
wait:
	for {
		select {
		case msg := <-ch:
			if strings.Contains(msg, `"harness_interrupt"`) {
				t.Fatalf("failed interrupt emitted %s", msg)
			}
		case <-timeout:
			break wait
		}
	}
	msgs, _ := store.ListMessages(sess.ID)
	for _, m := range msgs {
		if m.Role == "harness_interrupt" {
			t.Fatalf("failed interrupt persisted %q", m.Content)
		}
	}
	if _, ok := mock.ConsumeHarnessInterrupt(sess.ID); ok {
		t.Error("failed interrupt left a pending cause")
	}
}

// TestStopButtonDuringPendingToolCallRecordsCause: a pending permission
// request (activity "input_needed") or AskUserQuestion (activity "waiting")
// is exactly where an ESC turns into the CLI's "user does not want to
// proceed" rejection, so the stop button must record its harness cause there
// too (#410 review round 3).
func TestStopButtonDuringPendingToolCallRecordsCause(t *testing.T) {
	old := escStopFallback
	escStopFallback = 10 * time.Millisecond
	defer func() { escStopFallback = old }()

	cases := []struct {
		name  string
		state string
		seed  func(e *questionTestEnv)
	}{
		{"permission pending", "input_needed", func(e *questionTestEnv) {
			e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1), CreatedAt: time.Now()})
		}},
		{"question pending", "waiting", func(e *questionTestEnv) {
			e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: "toolu_q", Questions: []PendingQuestionItem{storedQuestion(2, false)}, CreatedAt: time.Now()})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newQuestionTestEnv(t)
			e.mock.SetInteractiveRunning(e.id, true)
			if err := e.s.store.UpdateActivityState(e.id, tc.state); err != nil {
				t.Fatal(err)
			}
			tc.seed(e)

			req := httptest.NewRequest("POST", "/api/sessions/"+e.id+"/interrupt", nil)
			req.SetPathValue("id", e.id)
			rec := httptest.NewRecorder()
			e.s.handleInterrupt(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("interrupt status = %d body=%s", rec.Code, rec.Body.String())
			}
			if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseStopButton {
				t.Fatalf("harness causes = %v, want [stop_button]", c)
			}
			msgs, _ := e.s.store.ListMessages(e.id)
			rows := 0
			for _, m := range msgs {
				if m.Role == "harness_interrupt" {
					rows++
				}
			}
			if rows != 1 {
				t.Fatalf("harness_interrupt rows = %d, want 1", rows)
			}
		})
	}
}

// TestStopButtonToolRejectionLabeledAsHarness keeps the end-to-end check
// TestOneTurnLimitToolCallLabeledAsHarness used to make before the turn-limit
// ESC started waiting for running tools (#415): a controller ESC that lands
// while a Bash tool runs (here the stop button) makes the CLI write its "user
// doesn't want to proceed" rejection, and the next UserPromptSubmit must tell
// the model the harness did it, not the user.
func TestStopButtonToolRejectionLabeledAsHarness(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/harness-stop-reject", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "run the long build")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	mock.EmitTranscriptLine(sess.ID, toolUseTranscriptLine("msg_1", "toolu_1"))
	pressStopButton(t, ts, sess.ID)
	mock.EmitTranscriptLine(sess.ID, rejectedToolResultLine("toolu_1"))
	mock.EmitTranscriptLine(sess.ID, `{"type":"user","timestamp":"2026-12-29T00:00:01Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`)

	if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseStopButton {
		t.Fatalf("interrupt causes = %v, want [stop_button]", c)
	}
	out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
	if out.HookSpecificOutput == nil {
		t.Fatal("UserPromptSubmit after the stop-button rejection carried no harness context")
	}
	ctx := strings.ToLower(out.HookSpecificOutput.AdditionalContext)
	for _, want := range []string{"claude-controller harness", "stop_button"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("additionalContext missing %q: %s", want, out.HookSpecificOutput.AdditionalContext)
		}
	}
	mock.SignalStop(sess.ID)
	waitForDone(t, ch)
}
