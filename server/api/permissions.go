package api

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

type PendingPermission struct {
	ToolName    string               `json:"tool_name"`
	Description string               `json:"description"`
	Input       json.RawMessage      `json:"input"`
	ResponseCh  chan PermissionReply `json:"-"`
	CreatedAt   time.Time            `json:"created_at"`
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

// PermissionReply is the one value sent on a pending request's ResponseCh:
// a user decision, or Dismissed when the controller dismissed its dialog (a
// web message's ESC, #414). On a dismissal the waiting long-poll answers the
// hook with a harness deny instead of hanging until permissionTimeout.
type PermissionReply struct {
	Decision  string
	Dismissed bool
}

// Dismiss clears the session's pending permission when it is still p and
// ends its long-poll as a harness deny. Reports whether it dismissed p.
//
// Whoever removes a pending entry (Dismiss or Respond) sends exactly one
// value on its ResponseCh, inside the lock. The buffer (size 1) is therefore
// always empty at that send, and a long-poll whose DeleteIf fails can read
// the value without blocking.
func (pm *PermissionManager) Dismiss(sessionID string, p *PendingPermission) bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if p == nil || pm.pending[sessionID] != p {
		return false
	}
	delete(pm.pending, sessionID)
	p.ResponseCh <- PermissionReply{Dismissed: true}
	return true
}

// Respond delivers a user decision to the session's pending permission and
// clears it. It never blocks: with nothing pending (already answered,
// dismissed or timed out) it reports false.
func (pm *PermissionManager) Respond(sessionID, decision string) bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	p := pm.pending[sessionID]
	if p == nil {
		return false
	}
	delete(pm.pending, sessionID)
	p.ResponseCh <- PermissionReply{Decision: decision}
	return true
}

// validPermissionDecisions are the decisions the hook relay understands
// (see hooksignal's PermissionRequest mapping).
var validPermissionDecisions = map[string]bool{"allow": true, "allow_always": true, "deny": true}

// permissionTimeout is a var so tests can shorten the long-poll.
var permissionTimeout = 5 * time.Minute

// onPermissionTimeout runs first in the long-poll's timeout branch. It is a
// test seam: a test can remove the entry there to make the "answered at the
// deadline" race deterministic.
var onPermissionTimeout = func(sessionID string) {}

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
		ResponseCh:  make(chan PermissionReply, 1),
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

	// The remover of the entry (Respond or Dismiss) sends on ResponseCh;
	// this long-poll's own cleanups are DeleteIf(pending), so a stale one
	// never clears a newer request for the same session.
	select {
	case reply := <-pending.ResponseCh:
		writePermissionDecision(w, reply)
	case <-time.After(permissionTimeout):
		onPermissionTimeout(sessionID)
		if !s.permissions.DeleteIf(sessionID, pending) {
			// Answered or dismissed at the deadline: the remover already
			// sent its value, so read it without blocking. Nothing there
			// means a newer request superseded this one; reply with an
			// empty body so the hook stays silent.
			select {
			case reply := <-pending.ResponseCh:
				writePermissionDecision(w, reply)
			default:
			}
			return
		}
		_ = s.store.UpdateActivityState(sessionID, s.resumedActivityState(sessionID))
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

// writePermissionDecision writes the hook response for a value received on
// a pending request's ResponseCh: a user decision, or a controller dismissal
// (whose harness_interrupt notice the dismissal already recorded).
func writePermissionDecision(w http.ResponseWriter, reply PermissionReply) {
	w.Header().Set("Content-Type", "application/json")
	if reply.Dismissed {
		json.NewEncoder(w).Encode(map[string]string{
			"decision": "deny",
			"reason":   string(managed.CauseMessageDismissedPrompt),
			"source":   "harness",
		})
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"decision": reply.Decision, "source": "user"})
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
	if !validPermissionDecisions[req.Decision] {
		http.Error(w, "decision must be allow, allow_always or deny", http.StatusBadRequest)
		return
	}

	if !s.permissions.Respond(sessionID, req.Decision) {
		http.Error(w, "no pending permission request", http.StatusNotFound)
		return
	}
	_ = s.store.UpdateActivityState(sessionID, s.resumedActivityState(sessionID))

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
