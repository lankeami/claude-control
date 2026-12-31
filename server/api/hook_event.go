package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// handleHookEvent receives turn-lifecycle signals from the hook-signal
// subcommand running inside managed interactive Claude Code sessions.
func (s *Server) handleHookEvent(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	var req struct {
		Event           string          `json:"event"`
		ClaudeSessionID string          `json:"claude_session_id"`
		TranscriptPath  string          `json:"transcript_path"`
		Message         string          `json:"message"`
		ToolUseID       string          `json:"tool_use_id"`
		ToolInput       json.RawMessage `json:"tool_input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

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

	switch req.Event {
	case "session_start":
		// Interactive --resume forks to a new CLI session ID; track it so the
		// next spawn resumes the right session and /resume filtering works.
		if req.ClaudeSessionID != "" && req.ClaudeSessionID != sess.ClaudeSessionID {
			_ = s.store.UpdateClaudeSessionID(sessionID, req.ClaudeSessionID)
		}
		// The CLI session is registered from this point — a future spawn must
		// --resume it; reusing --session-id would fail with "already in use".
		if !sess.Initialized {
			_ = s.store.SetInitialized(sessionID)
		}
		if req.TranscriptPath != "" {
			s.manager.SetTranscript(sessionID, req.TranscriptPath)
		}
	case "stop":
		// Stop hooks cannot carry additionalContext, so a pending harness
		// interrupt cause is left for the next UserPromptSubmit.
		s.manager.SignalStop(sessionID)
		s.endCLIInternalTurn(sessionID)
		// A turn loop consumes the Stop and settles the state itself; with
		// none, an orphaned "working" state is cleared here.
		s.settleOrphanedActivityState(sessionID)
	case "user_prompt_submit":
		// Label a pending controller-originated interrupt for the model so
		// the CLI's "user does not want to proceed" text is not read as a
		// user decision, and a controller-typed /exit (idle reap, kill, ...)
		// so it is not read as the user exiting (#413). Each is delivered
		// once, then cleared.
		var notes []string
		if cause, ok := s.manager.ConsumeHarnessInterrupt(sessionID); ok {
			notes = append(notes, managed.HarnessInterruptContext(cause))
		}
		if reason, ok := s.manager.ConsumeHarnessShutdown(sessionID); ok {
			notes = append(notes, managed.HarnessShutdownContext(reason))
		}
		if len(notes) > 0 {
			out, _ := json.Marshal(map[string]any{
				"hookSpecificOutput": map[string]any{
					"hookEventName":     "UserPromptSubmit",
					"additionalContext": strings.Join(notes, "\n\n"),
				},
			})
			w.Header().Set("Content-Type", "application/json")
			w.Write(out)
			return
		}
	case "question":
		// PreToolUse hook for AskUserQuestion — the only real-time signal,
		// since the CLI doesn't flush the transcript entry until the question
		// is resolved.
		var input struct {
			Questions []PendingQuestionItem `json:"questions"`
		}
		if err := json.Unmarshal(req.ToolInput, &input); err != nil || len(input.Questions) == 0 {
			http.Error(w, "invalid question payload", http.StatusBadRequest)
			return
		}
		s.registerPendingQuestion(sessionID, &PendingQuestion{
			ToolUseID: req.ToolUseID,
			Questions: input.Questions,
			CreatedAt: time.Now(),
		}, "hook")
	case "notification":
		// While a permission request or question is pending, the actionable
		// card in the UI supersedes the TUI's bare "needs your permission"
		// notification.
		if s.permissions.Get(sessionID) != nil || s.pendingQuestions.Get(sessionID) != nil {
			break
		}
		evt, _ := json.Marshal(map[string]string{"type": "notification", "message": req.Message})
		s.manager.GetBroadcaster(sessionID).Send(string(evt))
		if req.Message != "" {
			_, _ = s.store.CreateMessage(sessionID, "system", req.Message, 0)
		}
	default:
		http.Error(w, "unknown event", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("{}"))
}
