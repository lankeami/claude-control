package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
	"github.com/jaychinthrajah/claude-controller/server/managed"
)

func TestCreateWorkflow_HappyPath(t *testing.T) {
	ts, _ := newTestServer(t)

	body := map[string]interface{}{
		"name":        "CI Pipeline",
		"description": "Run tests and fix",
		"steps": []map[string]interface{}{
			{"name": "Run tests", "prompt": "Run go test ./...", "step_order": 0, "on_success_index": 1},
			{"name": "Create PR", "prompt": "Create a PR", "step_order": 1},
		},
	}
	req := authReq("POST", ts.URL+"/api/workflows", body)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}

	var result struct {
		Workflow db.Workflow       `json:"workflow"`
		Steps    []db.WorkflowStep `json:"steps"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.Workflow.Name != "CI Pipeline" {
		t.Errorf("expected name 'CI Pipeline', got %q", result.Workflow.Name)
	}
	if len(result.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(result.Steps))
	}
}

func TestCreateWorkflow_MissingName(t *testing.T) {
	ts, _ := newTestServer(t)

	body := map[string]interface{}{"steps": []map[string]interface{}{}}
	req := authReq("POST", ts.URL+"/api/workflows", body)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
}

func TestListWorkflows(t *testing.T) {
	ts, store := newTestServer(t)
	store.CreateWorkflow("WF1", "", nil)
	store.CreateWorkflow("WF2", "", nil)

	req := authReq("GET", ts.URL+"/api/workflows", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var wfs []db.Workflow
	json.NewDecoder(resp.Body).Decode(&wfs)
	if len(wfs) != 2 {
		t.Fatalf("expected 2 workflows, got %d", len(wfs))
	}
}

func TestDeleteWorkflow(t *testing.T) {
	ts, store := newTestServer(t)
	wf, _ := store.CreateWorkflow("ToDelete", "", nil)

	req := authReq("DELETE", ts.URL+"/api/workflows/"+wf.ID, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", resp.StatusCode)
	}
}

func TestWorkflowRunLifecycle(t *testing.T) {
	ts, store := newTestServer(t)

	// Create a managed session
	sess, err := store.CreateManagedSession("/tmp/wf-lifecycle", "[]", 50, 5.0, 0)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	// Create workflow via API
	body := map[string]interface{}{
		"name": "Test WF",
		"steps": []map[string]interface{}{
			{"name": "Step 1", "prompt": "Do thing", "step_order": 0},
		},
	}
	req := authReq("POST", ts.URL+"/api/workflows", body)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create workflow request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create workflow: expected 201, got %d", resp.StatusCode)
	}

	var createResult struct {
		Workflow db.Workflow `json:"workflow"`
	}
	json.NewDecoder(resp.Body).Decode(&createResult)

	// List workflows
	req = authReq("GET", ts.URL+"/api/workflows", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("list workflows request: %v", err)
	}
	defer resp.Body.Close()
	var wfs []db.Workflow
	json.NewDecoder(resp.Body).Decode(&wfs)
	if len(wfs) != 1 {
		t.Fatalf("expected 1 workflow, got %d", len(wfs))
	}

	// Get workflow detail
	req = authReq("GET", ts.URL+"/api/workflows/"+createResult.Workflow.ID, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get workflow request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get workflow: expected 200, got %d", resp.StatusCode)
	}

	// Start run (may fail since test server has no real managed session manager,
	// but tests that the API layer processes the request without panicking)
	runBody := map[string]interface{}{"session_id": sess.ID}
	req = authReq("POST", ts.URL+"/api/workflows/"+createResult.Workflow.ID+"/run", runBody)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("start run request: %v", err)
	}
	defer resp.Body.Close()
	t.Logf("run response status: %d", resp.StatusCode)

	// List runs — should return an empty array or the run we just created
	req = authReq("GET", ts.URL+"/api/workflow-runs?session_id="+sess.ID, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("list runs request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list runs: expected 200, got %d", resp.StatusCode)
	}
}

// --- Interrupt endpoint ---

func setupInterruptTest(t *testing.T) (*httptest.Server, *Server, *MockManager, string) {
	t.Helper()
	store, err := db.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	mock := NewMockManager()
	s := &Server{store: store, manager: mock}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/workflows/{runId}/agents/{agentId}/interrupt", s.interruptWorkflowAgent)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	snap := `{"type":"workflow_run","run_id":"run1","status":"running","agents":[` +
		`{"id":"a-run","status":"running"},{"id":"a-done","status":"complete"},{"id":"a-pend","status":"pending"}]}`
	s.workflowRuns.Store("sess1", &sessionWorkflowRuns{
		order:  []string{"run1"},
		latest: map[string]string{"run1": snap},
	})
	return ts, s, mock, "sess1"
}

func postInterrupt(t *testing.T, ts *httptest.Server, runID, agentID, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(ts.URL+"/api/workflows/"+runID+"/agents/"+agentID+"/interrupt", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestInterruptEndpoint(t *testing.T) {
	old := managed.InterruptStatusTimeout
	managed.InterruptStatusTimeout = 50 * time.Millisecond
	defer func() { managed.InterruptStatusTimeout = old }()

	t.Run("200 success, soft timeout still 200", func(t *testing.T) {
		ts, s, mock, _ := setupInterruptTest(t)
		// A real session with a running turn, so the cancel is labeled (an
		// idle or unknown session records no cause).
		sess, err := s.store.CreateManagedSession("/tmp/wf-interrupt", `["Bash"]`, 50, 5.0, 0)
		if err != nil {
			t.Fatal(err)
		}
		sid := sess.ID
		v, _ := s.workflowRuns.LoadAndDelete("sess1")
		s.workflowRuns.Store(sid, v)
		s.store.UpdateActivityState(sid, "working")
		mock.SetInteractiveRunning(sid, true)
		resp := postInterrupt(t, ts, "run1", "a-run", `{"reason":"User triggered"}`)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out managed.InterruptResponse
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if !out.Interrupted || out.SignalSent != "ESC" || out.StatusResponse == nil {
			t.Errorf("unexpected body %+v", out)
		}
		if out.Responded {
			t.Error("no transcript, expected responded=false")
		}
		if mock.InterruptInteractiveCount() != 1 {
			t.Errorf("expected 1 ESC, got %d", mock.InterruptInteractiveCount())
		}
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseWorkflowCancel {
			t.Errorf("harness interrupt causes = %v, want [%s]", c, managed.CauseWorkflowCancel)
		}
	})

	t.Run("200 with empty body defaults reason", func(t *testing.T) {
		ts, _, mock, sid := setupInterruptTest(t)
		mock.SetRunning(sid, true)
		resp := postInterrupt(t, ts, "run1", "a-run", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("404 unknown run", func(t *testing.T) {
		ts, _, _, _ := setupInterruptTest(t)
		if got := postInterrupt(t, ts, "nope", "a-run", `{}`).StatusCode; got != http.StatusNotFound {
			t.Errorf("expected 404, got %d", got)
		}
	})

	t.Run("404 unknown agent", func(t *testing.T) {
		ts, _, _, _ := setupInterruptTest(t)
		if got := postInterrupt(t, ts, "run1", "nope", `{}`).StatusCode; got != http.StatusNotFound {
			t.Errorf("expected 404, got %d", got)
		}
	})

	t.Run("200 agent complete or pending still signals session", func(t *testing.T) {
		ts, _, mock, sid := setupInterruptTest(t)
		mock.SetInteractiveRunning(sid, true)
		for _, id := range []string{"a-done", "a-pend"} {
			resp := postInterrupt(t, ts, "run1", id, `{}`)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s: expected 200, got %d", id, resp.StatusCode)
			}
			var out managed.InterruptResponse
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
			if out.Scope != "session" {
				t.Errorf("%s: expected scope session, got %q", id, out.Scope)
			}
		}
		if mock.InterruptInteractiveCount() != 2 {
			t.Errorf("expected 2 ESC, got %d", mock.InterruptInteractiveCount())
		}
	})

	t.Run("409 session has no live process", func(t *testing.T) {
		ts, _, _, _ := setupInterruptTest(t)
		if got := postInterrupt(t, ts, "run1", "a-run", `{}`).StatusCode; got != http.StatusConflict {
			t.Errorf("expected 409, got %d", got)
		}
	})

	t.Run("400 bad json", func(t *testing.T) {
		ts, _, _, _ := setupInterruptTest(t)
		if got := postInterrupt(t, ts, "run1", "a-run", `{bad`).StatusCode; got != http.StatusBadRequest {
			t.Errorf("expected 400, got %d", got)
		}
	})
}

// --- Transcript endpoint ---

const transcriptFixture = `{"type":"user","uuid":"u1","timestamp":"2026-11-30T10:00:00Z","message":{"role":"user","content":"hello"}}
{"type":"assistant","uuid":"a1","timestamp":"2026-11-30T10:00:01Z","message":{"id":"m1","role":"assistant","model":"claude-x","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}],"usage":{"input_tokens":10,"output_tokens":5}}}
{"type":"user","uuid":"u2","timestamp":"2026-11-30T10:00:02Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"file.txt"}]}}
`

func setupTranscriptTest(t *testing.T, runID, agentID, content string) *httptest.Server {
	t.Helper()
	store, err := db.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	dir := t.TempDir()
	sessTranscript := filepath.Join(dir, "sess.jsonl")
	sess, err := store.UpsertSession("host", dir, sessTranscript)
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(managed.WorkflowsDirForTranscript(sessTranscript), runID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if content != "" {
		if err := os.WriteFile(filepath.Join(runDir, "agent-"+agentID+".jsonl"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	s := &Server{store: store, manager: NewMockManager()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/workflows/{runId}/agents/{agentId}/transcript", s.getWorkflowTranscript)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	snap := `{"type":"workflow_run","run_id":"` + runID + `","status":"running","agents":[{"id":"` + agentID + `","status":"running"}]}`
	s.workflowRuns.Store(sess.ID, &sessionWorkflowRuns{
		order:  []string{runID},
		latest: map[string]string{runID: snap},
	})
	return ts
}

func getTranscript(t *testing.T, ts *httptest.Server, runID, agentID string) (*http.Response, managed.ParsedTranscript, string) {
	t.Helper()
	resp, err := http.Get(ts.URL + "/api/workflows/" + runID + "/agents/" + agentID + "/transcript")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var res managed.ParsedTranscript
	_ = json.Unmarshal(raw, &res)
	return resp, res, string(raw)
}

func TestGetWorkflowTranscript(t *testing.T) {
	ts := setupTranscriptTest(t, "run123", "agent-abc", transcriptFixture)
	resp, res, raw := getTranscript(t, ts, "run123", "agent-abc")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, raw)
	}
	if res.AgentID != "agent-abc" {
		t.Errorf("AgentID = %q", res.AgentID)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Tool != "Bash" {
		t.Errorf("tool calls = %+v", res.ToolCalls)
	}
	for _, key := range []string{`"tool_calls"`, `"parse_errors"`, `"cache_write"`, `"duration_ms"`} {
		if !strings.Contains(raw, key) {
			t.Errorf("response missing key %s: %s", key, raw)
		}
	}
	if strings.Contains(raw, `"parse_errors":null`) {
		t.Errorf("parse_errors must be [] not null: %s", raw)
	}
}

func TestGetWorkflowTranscript404(t *testing.T) {
	ts := setupTranscriptTest(t, "run123", "agent-abc", transcriptFixture)

	t.Run("unknown run", func(t *testing.T) {
		resp, _, _ := getTranscript(t, ts, "nonexistent", "nonexistent")
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", resp.StatusCode)
		}
	})
	t.Run("known run, missing agent file", func(t *testing.T) {
		resp, _, _ := getTranscript(t, ts, "run123", "agent-missing")
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", resp.StatusCode)
		}
	})
	t.Run("path traversal rejected", func(t *testing.T) {
		resp, _, _ := getTranscript(t, ts, "run123", "..%2F..%2Fsess")
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 400/404, got %d", resp.StatusCode)
		}
	})
}

func TestGetWorkflowTranscriptParseErrors(t *testing.T) {
	ts := setupTranscriptTest(t, "run123", "agent-abc", transcriptFixture+"this is not json\n")
	resp, res, raw := getTranscript(t, ts, "run123", "agent-abc")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 (soft error), got %d: %s", resp.StatusCode, raw)
	}
	if len(res.ParseErrors) == 0 {
		t.Errorf("expected parse errors, got none: %s", raw)
	}
	if len(res.ToolCalls) != 1 {
		t.Errorf("valid lines should still parse, tool calls = %d", len(res.ToolCalls))
	}
}

// The workflow engine's cancel path interrupts the session through
// interruptManagedSession; the ESC must be labeled as a harness interrupt.
func TestInterruptManagedSessionLabelsWorkflowCancel(t *testing.T) {
	for _, cause := range []managed.HarnessCause{managed.CauseWorkflowCancel, managed.CauseWorkflowTimeout} {
		t.Run(string(cause), func(t *testing.T) {
			_, s, mock, _ := setupInterruptTest(t)
			sess, err := s.store.CreateManagedSession("/tmp/wf-label-"+string(cause), `["Bash"]`, 50, 5.0, 0)
			if err != nil {
				t.Fatal(err)
			}
			s.store.UpdateActivityState(sess.ID, "working")
			mock.SetInteractiveRunning(sess.ID, true)
			b := mock.GetBroadcaster(sess.ID)
			ch := b.Subscribe()
			defer b.Unsubscribe(ch)

			if err := s.interruptManagedSession(sess.ID, cause); err != nil {
				t.Fatal(err)
			}
			if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != cause {
				t.Fatalf("harness interrupt causes = %v, want [%s]", c, cause)
			}
			var sawEvent bool
			timeout := time.After(time.Second)
		wait:
			for {
				select {
				case msg := <-ch:
					var obj map[string]any
					if json.Unmarshal([]byte(msg), &obj) == nil && obj["type"] == "harness_interrupt" && obj["cause"] == string(cause) {
						sawEvent = true
						break wait
					}
				case <-timeout:
					break wait
				}
			}
			if !sawEvent {
				t.Errorf("no harness_interrupt %s SSE event", cause)
			}
			msgs, _ := s.store.ListMessages(sess.ID)
			n := 0
			for _, m := range msgs {
				var row struct{ Cause string }
				if m.Role == "harness_interrupt" && json.Unmarshal([]byte(m.Content), &row) == nil && row.Cause == string(cause) {
					n++
				}
			}
			if n != 1 {
				t.Errorf("persisted %s harness_interrupt rows = %d, want 1", cause, n)
			}
		})
	}
}

// TestInterruptManagedSessionIdleRecordsNoCause: when the workflow engine
// interrupts a session that has no turn running, the ESC is still sent but no
// harness cause, row or SSE event is recorded, so a sticky workflow_cancel
// cannot attach itself to the next, unrelated prompt (#410 review).
func TestInterruptManagedSessionIdleRecordsNoCause(t *testing.T) {
	for _, cause := range []managed.HarnessCause{managed.CauseWorkflowCancel, managed.CauseWorkflowTimeout} {
		t.Run(string(cause), func(t *testing.T) {
			_, s, mock, _ := setupInterruptTest(t)
			sess, err := s.store.CreateManagedSession("/tmp/wf-idle-"+string(cause), `["Bash"]`, 50, 5.0, 0)
			if err != nil {
				t.Fatal(err)
			}
			s.store.UpdateActivityState(sess.ID, "waiting")
			mock.SetInteractiveRunning(sess.ID, true)
			if err := s.interruptManagedSession(sess.ID, cause); err != nil {
				t.Fatal(err)
			}
			if n := mock.InterruptInteractiveCount(); n != 1 {
				t.Fatalf("InterruptInteractive calls = %d, want 1 (ESC still sent)", n)
			}
			if c := mock.InterruptCausesCopy(); len(c) != 0 {
				t.Fatalf("harness causes = %v, want none while idle", c)
			}
			msgs, _ := s.store.ListMessages(sess.ID)
			for _, m := range msgs {
				if m.Role == "harness_interrupt" {
					t.Fatalf("idle interrupt persisted a harness_interrupt row: %q", m.Content)
				}
			}
		})
	}
}
