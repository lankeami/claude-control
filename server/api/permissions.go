package api

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

type PendingPermission struct {
	ToolName    string          `json:"tool_name"`
	Description string          `json:"description"`
	Input       json.RawMessage `json:"input"`
	ResponseCh  chan string     `json:"-"`
	CreatedAt   time.Time       `json:"created_at"`
}

type PermissionManager struct {
	mu      sync.Mutex
	pending map[string]*PendingPermission
}

func NewPermissionManager() *PermissionManager {
	return &PermissionManager{
		pending: make(map[string]*PendingPermission),
	}
}

func (pm *PermissionManager) Set(sessionID string, p *PendingPermission) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.pending[sessionID] = p
}

func (pm *PermissionManager) Get(sessionID string) *PendingPermission {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return pm.pending[sessionID]
}

func (pm *PermissionManager) Delete(sessionID string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	delete(pm.pending, sessionID)
}

// DeleteIf clears the session's pending permission only when it is still p,
// so a late cleanup can't wipe a newer request. Reports whether it deleted.
func (pm *PermissionManager) DeleteIf(sessionID string, p *PendingPermission) bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if p == nil || pm.pending[sessionID] != p {
		return false
	}
	delete(pm.pending, sessionID)
	return true
}

// permissionDismissed is sent on a pending request's ResponseCh when the
// controller dismissed its dialog (a web message's ESC, #414). The waiting
// long-poll then answers the hook with a harness deny instead of hanging
// until permissionTimeout.
const permissionDismissed = "\x00" + string(managed.CauseMessageDismissedPrompt)

// Dismiss clears the session's pending permission when it is still p and
// ends its long-poll as a harness deny. Reports whether it dismissed p.
func (pm *PermissionManager) Dismiss(sessionID string, p *PendingPermission) bool {
	if !pm.DeleteIf(sessionID, p) {
		return false
	}
	select {
	case p.ResponseCh <- permissionDismissed:
	default: // already answered; that answer wins
	}
	return true
}

// permissionTimeout is a var so tests can shorten the long-poll.
var permissionTimeout = 5 * time.Minute

func (s *Server) handlePermissionRequest(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	var req struct {
		ToolName    string          `json:"tool_name"`
		Description string          `json:"description"`
		Input       json.RawMessage `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	pending := &PendingPermission{
		ToolName:    req.ToolName,
		Description: req.Description,
		Input:       req.Input,
		ResponseCh:  make(chan string, 1),
		CreatedAt:   time.Now(),
	}

	s.permissions.Set(sessionID, pending)
	_ = s.store.UpdateActivityState(sessionID, "input_needed")

	broadcaster := s.manager.GetBroadcaster(sessionID)
	eventJSON, _ := json.Marshal(map[string]interface{}{
		"type":        "input_request",
		"tool_name":   req.ToolName,
		"description": req.Description,
		"input":       req.Input,
	})
	broadcaster.Send(string(eventJSON))

	// Every cleanup is DeleteIf(pending): a stale long-poll must never clear
	// a newer request for the same session.
	select {
	case decision := <-pending.ResponseCh:
		s.permissions.DeleteIf(sessionID, pending)
		w.Header().Set("Content-Type", "application/json")
		if decision == permissionDismissed {
			// The controller dismissed the dialog; the harness_interrupt
			// notice was already recorded by the dismissal.
			json.NewEncoder(w).Encode(map[string]string{
				"decision": "deny",
				"reason":   string(managed.CauseMessageDismissedPrompt),
				"source":   "harness",
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"decision": decision, "source": "user"})
	case <-time.After(permissionTimeout):
		if !s.permissions.DeleteIf(sessionID, pending) {
			// Dismissed or superseded at the deadline: nothing to time out.
			return
		}
		_ = s.store.UpdateActivityState(sessionID, "working")
		// The controller, not the user, denied this tool call: show it in
		// the web UI as a harness notice. No ESC is sent and no pending
		// UserPromptSubmit cause is set, since the deny message the hook
		// returns already labels the rejection for the model.
		s.recordHarnessInterruptEvent(sessionID, managed.CausePermissionTimeout)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"decision": "deny",
			"reason":   string(managed.CausePermissionTimeout),
			"source":   "harness",
		})
	case <-r.Context().Done():
		s.permissions.DeleteIf(sessionID, pending)
		return
	}
}

func (s *Server) handlePermissionRespond(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	var req struct {
		Decision string `json:"decision"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if req.Decision == "" {
		http.Error(w, "decision is required", http.StatusBadRequest)
		return
	}

	pending := s.permissions.Get(sessionID)
	if pending == nil {
		http.Error(w, "no pending permission request", http.StatusNotFound)
		return
	}

	pending.ResponseCh <- req.Decision
	_ = s.store.UpdateActivityState(sessionID, "working")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handlePendingPermission(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	pending := s.permissions.Get(sessionID)

	w.Header().Set("Content-Type", "application/json")
	if pending == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"pending": false})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"pending":     true,
		"tool_name":   pending.ToolName,
		"description": pending.Description,
		"input":       pending.Input,
		"created_at":  pending.CreatedAt,
	})
}
