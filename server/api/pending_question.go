package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

type PendingQuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type PendingQuestionItem struct {
	Question string                  `json:"question"`
	Header   string                  `json:"header,omitempty"`
	Options  []PendingQuestionOption `json:"options"`
	// MultiSelect is authoritative server-side: the respond handler picks
	// toggle vs. select keystrokes from the stored question, never from the
	// client payload.
	MultiSelect bool `json:"multiSelect,omitempty"`
}

type PendingQuestion struct {
	ToolUseID string                `json:"tool_use_id"`
	Questions []PendingQuestionItem `json:"questions"`
	CreatedAt time.Time             `json:"created_at"`
	// claimed is set (under the manager's lock) once a web response has
	// started delivering keystrokes for this question, so a second response
	// is refused instead of interleaving keys.
	claimed bool
}

// Question claim outcomes.
var (
	errQuestionNotPending = errors.New("no matching pending question")
	errQuestionClaimed    = errors.New("question is already being answered")
)

type PendingQuestionManager struct {
	mu      sync.Mutex
	pending map[string]*PendingQuestion
	waiters map[string]chan struct{}
	// resolved remembers the last resolved tool_use_id per session. The same
	// question is detected twice — live via the PreToolUse hook and again when
	// the CLI flushes the buffered assistant entry to the transcript at
	// resolution time — and the second detection must not resurface the card.
	resolved map[string]string
}

func NewPendingQuestionManager() *PendingQuestionManager {
	return &PendingQuestionManager{
		pending:  make(map[string]*PendingQuestion),
		waiters:  make(map[string]chan struct{}),
		resolved: make(map[string]string),
	}
}

// Set stores q as the session's pending question. It returns false (and
// stores nothing) when q duplicates the currently pending question or the
// most recently resolved one.
func (pq *PendingQuestionManager) Set(sessionID string, q *PendingQuestion) bool {
	pq.mu.Lock()
	defer pq.mu.Unlock()
	if q.ToolUseID != "" {
		if cur := pq.pending[sessionID]; cur != nil && cur.ToolUseID == q.ToolUseID {
			return false
		}
		if pq.resolved[sessionID] == q.ToolUseID {
			return false
		}
	}
	pq.pending[sessionID] = q
	return true
}

func (pq *PendingQuestionManager) Get(sessionID string) *PendingQuestion {
	pq.mu.Lock()
	defer pq.mu.Unlock()
	return pq.pending[sessionID]
}

// WaitForClear returns a channel that receives a value when the pending
// question for sessionID is deleted (via Delete). Used by the turn loop
// to detect when the user responds to an AskUserQuestion.
func (pq *PendingQuestionManager) WaitForClear(sessionID string) <-chan struct{} {
	pq.mu.Lock()
	defer pq.mu.Unlock()
	ch := make(chan struct{}, 1)
	pq.waiters[sessionID] = ch
	return ch
}

// Claim atomically marks the session's pending question as being answered.
// It fails with errQuestionNotPending when nothing is pending or toolUseID
// does not match, and errQuestionClaimed when another response holds it.
func (pq *PendingQuestionManager) Claim(sessionID, toolUseID string) error {
	pq.mu.Lock()
	defer pq.mu.Unlock()
	cur := pq.pending[sessionID]
	if cur == nil || toolUseID == "" || cur.ToolUseID != toolUseID {
		return errQuestionNotPending
	}
	if cur.claimed {
		return errQuestionClaimed
	}
	cur.claimed = true
	return nil
}

// Unclaim releases a claim taken by Claim so the question can be answered
// again after a failed or aborted delivery. It is a no-op when toolUseID is no
// longer the pending question.
func (pq *PendingQuestionManager) Unclaim(sessionID, toolUseID string) {
	pq.mu.Lock()
	defer pq.mu.Unlock()
	if cur := pq.pending[sessionID]; cur != nil && toolUseID != "" && cur.ToolUseID == toolUseID {
		cur.claimed = false
	}
}

// IsPending reports whether toolUseID is still the session's pending question.
func (pq *PendingQuestionManager) IsPending(sessionID, toolUseID string) bool {
	pq.mu.Lock()
	defer pq.mu.Unlock()
	cur := pq.pending[sessionID]
	return cur != nil && toolUseID != "" && cur.ToolUseID == toolUseID
}

// DeleteIf clears the pending question only when it is still toolUseID, so a
// late cleanup can't wipe a newer question. Reports whether it deleted.
func (pq *PendingQuestionManager) DeleteIf(sessionID, toolUseID string) bool {
	pq.mu.Lock()
	defer pq.mu.Unlock()
	if cur := pq.pending[sessionID]; cur == nil || cur.ToolUseID != toolUseID {
		return false
	}
	pq.deleteLocked(sessionID)
	return true
}

func (pq *PendingQuestionManager) Delete(sessionID string) {
	pq.mu.Lock()
	defer pq.mu.Unlock()
	pq.deleteLocked(sessionID)
}

func (pq *PendingQuestionManager) deleteLocked(sessionID string) {
	if cur := pq.pending[sessionID]; cur != nil && cur.ToolUseID != "" {
		pq.resolved[sessionID] = cur.ToolUseID
	}
	delete(pq.pending, sessionID)
	if ch, ok := pq.waiters[sessionID]; ok {
		select {
		case ch <- struct{}{}:
		default:
		}
		delete(pq.waiters, sessionID)
	}
}

// extractAskUserQuestion checks an assistant transcript line for an
// AskUserQuestion tool_use block and returns the parsed question data.
// Returns nil if the line does not contain a valid AskUserQuestion.
func extractAskUserQuestion(line string) *PendingQuestion {
	var msg struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		return nil
	}
	var blocks []struct {
		Type  string          `json:"type"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(msg.Message.Content, &blocks); err != nil {
		return nil
	}
	for _, b := range blocks {
		if b.Type != "tool_use" || b.Name != "AskUserQuestion" {
			continue
		}
		var input struct {
			Questions []PendingQuestionItem `json:"questions"`
		}
		if err := json.Unmarshal(b.Input, &input); err != nil || len(input.Questions) == 0 {
			continue
		}
		return &PendingQuestion{
			ToolUseID: b.ID,
			Questions: input.Questions,
			CreatedAt: time.Now(),
		}
	}
	return nil
}

func (s *Server) handlePendingQuestion(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	pending := s.pendingQuestions.Get(sessionID)

	w.Header().Set("Content-Type", "application/json")
	if pending == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"pending": false})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"pending":     true,
		"tool_use_id": pending.ToolUseID,
		"questions":   pending.Questions,
		"created_at":  pending.CreatedAt,
	})
}

// handleDismissQuestion clears a pending question without sending a response
// to the PTY. Used by the UI's "skip" action when a question is stuck.
func (s *Server) handleDismissQuestion(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	sess, err := s.store.GetSessionByID(sessionID)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			http.Error(w, "session not found", http.StatusNotFound)
		} else {
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	if sess.Mode != "managed" {
		http.Error(w, "not a managed session", http.StatusBadRequest)
		return
	}

	s.pendingQuestions.Delete(sessionID)
	s.manager.GetBroadcaster(sessionID).Send(`{"type":"question_cleared"}`)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
