package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
	"github.com/jaychinthrajah/claude-controller/server/managed"
)

type createWorkflowRequest struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Steps       []db.WorkflowStepInput `json:"steps"`
}

func (s *Server) handleCreateWorkflow(w http.ResponseWriter, r *http.Request) {
	var req createWorkflowRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if req.Name == "" {
		http.Error(w, `{"error":"name is required"}`, http.StatusBadRequest)
		return
	}

	wf, err := s.store.CreateWorkflow(req.Name, req.Description, req.Steps)
	if err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}

	steps, err := s.store.GetWorkflowSteps(wf.ID)
	if err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{"workflow": wf, "steps": steps})
}

func (s *Server) handleListWorkflows(w http.ResponseWriter, r *http.Request) {
	wfs, err := s.store.ListWorkflows()
	if err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	if wfs == nil {
		wfs = []db.Workflow{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(wfs)
}

func (s *Server) handleGetWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	wf, err := s.store.GetWorkflow(id)
	if err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	if wf == nil {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	steps, err := s.store.GetWorkflowSteps(id)
	if err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"workflow": wf, "steps": steps})
}

func (s *Server) handleUpdateWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	wf, err := s.store.GetWorkflow(id)
	if err != nil || wf == nil {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}

	var req createWorkflowRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if req.Name == "" {
		http.Error(w, `{"error":"name is required"}`, http.StatusBadRequest)
		return
	}

	if err := s.store.UpdateWorkflow(id, req.Name, req.Description, req.Steps); err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}

	updated, _ := s.store.GetWorkflow(id)
	steps, _ := s.store.GetWorkflowSteps(id)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"workflow": updated, "steps": steps})
}

func (s *Server) handleDeleteWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteWorkflow(id); err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Workflow execution and run tracking handlers (Task 5)
// ---------------------------------------------------------------------------

func (s *Server) handleStartWorkflowRun(w http.ResponseWriter, r *http.Request) {
	workflowID := r.PathValue("id")
	var req struct {
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if req.SessionID == "" {
		http.Error(w, `{"error":"session_id is required"}`, http.StatusBadRequest)
		return
	}

	wf, err := s.store.GetWorkflow(workflowID)
	if err != nil || wf == nil {
		http.Error(w, `{"error":"workflow not found"}`, http.StatusNotFound)
		return
	}

	active, _ := s.store.GetActiveRunForSession(req.SessionID)
	if active != nil {
		http.Error(w, `{"error":"session already has an active workflow run"}`, http.StatusConflict)
		return
	}

	steps, _ := s.store.GetWorkflowSteps(workflowID)
	run, err := s.store.CreateWorkflowRun(workflowID, req.SessionID)
	if err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}

	stepIDs := make([]string, len(steps))
	for i, st := range steps {
		stepIDs[i] = st.ID
	}
	s.store.CreateWorkflowRunSteps(run.ID, stepIDs)

	if err := s.workflowEngine.StartRun(run.ID); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusConflict)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(run)
}

func (s *Server) handlePauseRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	if err := s.workflowEngine.PauseRun(runID); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleResumeRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	if err := s.workflowEngine.ResumeRun(runID); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	if err := s.workflowEngine.CancelRun(runID); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListWorkflowRuns(w http.ResponseWriter, r *http.Request) {
	workflowID := r.URL.Query().Get("workflow_id")
	sessionID := r.URL.Query().Get("session_id")
	runs, err := s.store.ListWorkflowRuns(workflowID, sessionID)
	if err != nil {
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	if runs == nil {
		runs = []db.WorkflowRun{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(runs)
}

func (s *Server) handleGetWorkflowRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	run, err := s.store.GetWorkflowRun(runID)
	if err != nil || run == nil {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	runSteps, _ := s.store.GetWorkflowRunSteps(runID)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"run": run, "steps": runSteps})
}

func (s *Server) handleWorkflowRunStream(w http.ResponseWriter, r *http.Request, apiKey string) {
	token := r.URL.Query().Get("token")
	if token == "" || token != apiKey {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	runID := r.PathValue("id")
	b := s.workflowEngine.GetRunBroadcaster(runID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	flusher.Flush()

	heartbeat := time.NewTicker(managed.HeartbeatInterval)
	defer heartbeat.Stop()

	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		case <-heartbeat.C:
			fmt.Fprintf(w, "data: {\"type\":\"heartbeat\"}\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// ---------------------------------------------------------------------------
// Internal helpers used by the workflow engine callbacks
// ---------------------------------------------------------------------------

// sendWorkflowMessage persists a user message and sets activity_state to
// "working". It does NOT actually send the prompt to a running Claude process
// — that path is through the interactive/print backend managed by manager.
// The workflow engine uses this to record the message in the DB and signal that
// work is in progress; the session's SSE subscriber will see the user message.
func (s *Server) sendWorkflowMessage(sessionID, prompt string) error {
	sess, err := s.store.GetSession(sessionID)
	if err != nil || sess == nil {
		return fmt.Errorf("session not found: %s", sessionID)
	}

	msg, err := s.store.CreateMessage(sessionID, "user", prompt, 0)
	if err != nil {
		return fmt.Errorf("create message: %w", err)
	}

	s.store.UpdateActivityState(sessionID, "working")

	// Broadcast the user message on the session stream (non-fatal if manager is nil)
	if s.manager != nil {
		b := s.manager.GetBroadcaster(sessionID)
		userMsg := fmt.Sprintf(
			`{"type":"user","message":{"role":"user","content":[{"type":"text","text":%s}]},"seq":%d}`,
			jsonQuote(prompt), msg.Seq,
		)
		b.Send(userMsg)
	}

	return nil
}

// jsonQuote returns a JSON-encoded string for safe embedding in a JSON literal.
func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// interruptManagedSession interrupts the running Claude process for a session
// on behalf of the workflow engine: cause is workflow_cancel for a cancelled
// run and workflow_timeout for a step or parallel item that hit its deadline.
func (s *Server) interruptManagedSession(sessionID string, cause managed.HarnessCause) error {
	if s.manager == nil {
		return nil
	}
	if s.manager.IsInteractiveRunning(sessionID) {
		// No turn running: send the ESC, but record no cause (see handleInterrupt).
		if !s.sessionTurnActive(sessionID) {
			return s.manager.InterruptInteractive(sessionID)
		}
		return s.interruptInteractiveWithCause(sessionID, cause)
	}
	return s.manager.Interrupt(sessionID)
}

// ---------------------------------------------------------------------------
// Workflow subagent interrupt
// ---------------------------------------------------------------------------

// findWorkflowRun locates the session that owns a Workflow tool run and
// returns its latest snapshot.
func (s *Server) findWorkflowRun(runID string) (string, managed.WorkflowRunSnapshot, bool) {
	var sessionID string
	var snap managed.WorkflowRunSnapshot
	found := false
	s.workflowRuns.Range(func(k, v any) bool {
		runs := v.(*sessionWorkflowRuns)
		runs.mu.Lock()
		raw, ok := runs.latest[runID]
		runs.mu.Unlock()
		if !ok {
			return true
		}
		if json.Unmarshal([]byte(raw), &snap) != nil {
			return true
		}
		sessionID, found = k.(string), true
		return false
	})
	return sessionID, snap, found
}

// interruptWorkflowAgent handles
// POST /api/workflows/{runId}/agents/{agentId}/interrupt.
//
//	404 run or agent unknown
//	409 the session has no live process (agent status is not checked)
//	200 interrupt sent; "responded":false means the agent's transcript showed
//	    no activity within the timeout (soft condition, still 200)
//
// Design note: interrupting an agent interrupts the entire workflow turn.
// Subagents have no process of their own, so the signal goes to the owning
// session; the response reports "scope":"session" so the UI can say so.
func (s *Server) interruptWorkflowAgent(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("runId")
	agentID := r.PathValue("agentId")

	var req managed.InterruptRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if req.Reason == "" {
		req.Reason = "User triggered"
	}

	sessionID, snap, ok := s.findWorkflowRun(runID)
	if !ok {
		log.Printf("workflow %s agent %s: interrupt rejected, run not found", runID, agentID)
		http.Error(w, `{"error":"workflow run not found"}`, http.StatusNotFound)
		return
	}
	agentStatus := ""
	found := false
	for _, a := range snap.Agents {
		if a.ID == agentID {
			agentStatus, found = a.Status, true
			break
		}
	}
	if !found {
		log.Printf("workflow %s agent %s: interrupt rejected, agent not found", runID, agentID)
		http.Error(w, `{"error":"agent not found"}`, http.StatusNotFound)
		return
	}

	target := managed.AgentInterruptTarget{
		SessionID:   sessionID,
		RunID:       runID,
		AgentID:     agentID,
		AgentStatus: agentStatus,
	}
	if tp, err := s.store.GetTranscriptPath(sessionID); err == nil && tp != "" {
		target.RunDir = filepath.Join(managed.WorkflowsDirForTranscript(tp), runID)
	}

	res, err := managed.InterruptAgent(harnessAgentSignaler{s}, target, req.Reason)
	if err != nil {
		if errors.Is(err, managed.ErrSessionNotRunning) {
			log.Printf("workflow %s agent %s: interrupt rejected: %v", runID, agentID, err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(res)
}

// getWorkflowTranscript handles
// GET /api/workflows/{runId}/agents/{agentId}/transcript.
//
//	404 run, session transcript dir, or agent transcript not found
//	408 parse hit the safeguard timeout; body is the partial ParsedTranscript
//	200 parsed transcript (malformed lines are reported in parse_errors)
func (s *Server) getWorkflowTranscript(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("runId")
	agentID := r.PathValue("agentId")
	log.Printf("workflow %s agent %s: fetching transcript", runID, agentID)

	// IDs become path components; reject anything that could escape the run dir.
	if agentID == "" || runID == "" || strings.ContainsAny(runID+agentID, `/\`) || strings.Contains(runID, "..") || strings.Contains(agentID, "..") {
		log.Printf("workflow %s agent %s: transcript rejected, invalid id", runID, agentID)
		http.Error(w, `{"error":"invalid id"}`, http.StatusBadRequest)
		return
	}

	sessionID, _, ok := s.findWorkflowRun(runID)
	if !ok {
		log.Printf("workflow %s agent %s: transcript not found, run unknown", runID, agentID)
		http.Error(w, `{"error":"workflow run not found"}`, http.StatusNotFound)
		return
	}
	tp, err := s.store.GetTranscriptPath(sessionID)
	if err != nil || tp == "" {
		log.Printf("workflow %s agent %s: transcript not found, session %s has no transcript path", runID, agentID, sessionID)
		http.Error(w, `{"error":"transcript not found"}`, http.StatusNotFound)
		return
	}
	path := filepath.Join(managed.WorkflowsDirForTranscript(tp), runID, "agent-"+agentID+".jsonl")
	var fileSize int64
	if st, err := os.Stat(path); err != nil {
		log.Printf("workflow %s agent %s: transcript not found: %v", runID, agentID, err)
		http.Error(w, `{"error":"transcript not found"}`, http.StatusNotFound)
		return
	} else {
		fileSize = st.Size()
	}

	start := time.Now()
	result, perr := managed.NewTranscriptParser(path).Parse(r.Context())
	durationMs := time.Since(start).Milliseconds()
	if result == nil {
		log.Printf("workflow %s agent %s: transcript parse failed: %v", runID, agentID, perr)
		if errors.Is(perr, os.ErrNotExist) {
			http.Error(w, `{"error":"transcript not found"}`, http.StatusNotFound)
			return
		}
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	// Keep the JSON contract stable for the frontend: arrays, never null.
	if result.ToolCalls == nil {
		result.ToolCalls = []managed.ToolCall{}
	}
	if result.Messages == nil {
		result.Messages = []managed.TranscriptMessage{}
	}
	if result.Errors == nil {
		result.Errors = []managed.ParsedError{}
	}
	if result.ParseErrors == nil {
		result.ParseErrors = []string{}
	}
	if result.AgentID == "" {
		result.AgentID = agentID
	}

	status := http.StatusOK
	if perr != nil {
		if errors.Is(perr, context.DeadlineExceeded) {
			status = http.StatusRequestTimeout
		} else if errors.Is(perr, context.Canceled) {
			log.Printf("workflow %s agent %s: transcript request canceled after %dms", runID, agentID, durationMs)
			return
		} else {
			status = http.StatusInternalServerError
		}
		log.Printf("workflow %s agent %s: transcript parse error (status %d): %v", runID, agentID, status, perr)
	}
	log.Printf("workflow %s agent %s: parsed transcript (%d bytes) in %dms, %d tool calls, %d parse errors",
		runID, agentID, fileSize, durationMs, len(result.ToolCalls), len(result.ParseErrors))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(result)
}

// harnessAgentSignaler routes managed.InterruptAgent's ESC through
// Server.interruptInteractiveWithCause, so a workflow agent cancelled via the
// agent-interrupt endpoint gets the same persisted harness_interrupt row and
// SSE notice as every other harness interrupt.
type harnessAgentSignaler struct{ s *Server }

func (h harnessAgentSignaler) IsInteractiveRunning(id string) bool {
	return h.s.manager.IsInteractiveRunning(id)
}

func (h harnessAgentSignaler) InterruptInteractiveWithCause(id string, cause managed.HarnessCause) error {
	return h.s.interruptInteractiveWithCause(id, cause)
}

func (h harnessAgentSignaler) IsRunning(id string) bool { return h.s.manager.IsRunning(id) }

func (h harnessAgentSignaler) Interrupt(id string) error { return h.s.manager.Interrupt(id) }
