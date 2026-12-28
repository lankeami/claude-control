package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
)

type questionAnswer struct {
	OptionIndex int    `json:"option_index"`
	OptionCount int    `json:"option_count"`
	Text        string `json:"text"`
	// MultiSelect marks a question that accepts several answers. The TUI
	// drives those with toggle keystrokes, which this endpoint does not
	// support yet, so such payloads are rejected rather than mis-answered.
	MultiSelect bool `json:"multi_select"`
}

// hasControlChars reports whether s contains a control character. Free text is
// written to the PTY verbatim, so a \r or an escape sequence would act as a
// keystroke and knock the dialog out of step with the remaining answers.
func hasControlChars(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

func (a questionAnswer) isOther() bool {
	return a.OptionIndex < 0 || a.OptionIndex >= a.OptionCount
}

// Pauses for the multi-question AskUserQuestion dialog. The CLI (2.1+) drops
// keystrokes that arrive while it is redrawing, so after each question's
// Enter we wait for it to switch to the next question, and after the last
// one we wait for the "Review your answers" screen before pressing Enter on
// its default "Submit answers" button. Vars so tests can shorten them.
// questionKeyDelay is the pause after each keystroke sent to the dialog.
const questionKeyDelay = 30 * time.Millisecond

var (
	questionAdvanceDelay = 400 * time.Millisecond
	questionSubmitDelay  = 500 * time.Millisecond
)

// handleQuestionRespond sends the user's AskUserQuestion selection to the
// Claude Code TUI via PTY keystrokes. Supports both single-question (legacy)
// and multi-question payloads.
func (s *Server) handleQuestionRespond(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	var raw struct {
		Answers     []questionAnswer `json:"answers"`
		OptionIndex *int             `json:"option_index"`
		OptionCount int              `json:"option_count"`
		Text        string           `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	var answers []questionAnswer
	if len(raw.Answers) > 0 {
		answers = raw.Answers
	} else if raw.OptionIndex != nil {
		answers = []questionAnswer{{OptionIndex: *raw.OptionIndex, OptionCount: raw.OptionCount, Text: raw.Text}}
	} else {
		http.Error(w, "missing answers or option_index", http.StatusBadRequest)
		return
	}

	for _, ans := range answers {
		if ans.MultiSelect {
			http.Error(w, "multi-select questions are not supported yet; answer this question in the terminal", http.StatusUnprocessableEntity)
			return
		}
		if len(answers) > 1 && ans.isOther() && strings.TrimSpace(ans.Text) == "" {
			http.Error(w, "an \"Other\" answer needs text", http.StatusBadRequest)
			return
		}
		if hasControlChars(ans.Text) {
			http.Error(w, "answer text must not contain control characters", http.StatusBadRequest)
			return
		}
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

	s.pendingQuestions.Delete(sessionID)
	s.manager.GetBroadcaster(sessionID).Send(`{"type":"question_cleared"}`)

	var sendErr error
	if len(answers) == 1 {
		ans := answers[0]
		if ans.isOther() {
			sendErr = s.sendQuestionKeys(sessionID, ans.OptionCount, true, ans.Text)
		} else {
			sendErr = s.sendQuestionKeys(sessionID, ans.OptionIndex, false, "")
		}
	} else {
		sendErr = s.sendMultiQuestionKeys(sessionID, answers)
	}
	if sendErr != nil {
		http.Error(w, fmt.Sprintf("failed to send keystrokes: %v", sendErr), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// sendQuestionKeys navigates the Claude Code TUI's option selector via PTY
// keystrokes: arrowCount down-arrows followed by Enter. For "Other" mode,
// it additionally types the free-text answer and submits.
func (s *Server) sendQuestionKeys(sessionID string, arrowCount int, isOther bool, text string) error {
	// Navigate down to the target option
	for i := 0; i < arrowCount; i++ {
		if err := s.manager.SendKeys(sessionID, "\x1b[B"); err != nil {
			return err
		}
		time.Sleep(questionKeyDelay)
	}

	// Confirm selection
	if err := s.manager.SendKeys(sessionID, "\r"); err != nil {
		return err
	}

	if isOther && text != "" {
		// Wait for the text input to appear, then type the answer
		time.Sleep(100 * time.Millisecond)
		if err := s.manager.SendKeys(sessionID, text); err != nil {
			return err
		}
		time.Sleep(questionKeyDelay)
		if err := s.manager.SendKeys(sessionID, "\r"); err != nil {
			return err
		}
	}

	return nil
}

// sendMultiQuestionKeys answers a multi-question AskUserQuestion dialog. Each
// question is answered by moving down to the option and pressing Enter, which
// advances the dialog to the next question. An "Other" answer focuses the
// inline text row (it sits right after the listed options), types the text and
// presses Enter. After the last question the dialog shows a review screen whose
// default button is "Submit answers", so one more Enter submits everything.
func (s *Server) sendMultiQuestionKeys(sessionID string, answers []questionAnswer) error {
	send := func(seq string) error {
		if err := s.manager.SendKeys(sessionID, seq); err != nil {
			return err
		}
		time.Sleep(questionKeyDelay)
		return nil
	}

	for i, ans := range answers {
		if i > 0 {
			time.Sleep(questionAdvanceDelay)
		}
		arrows := ans.OptionIndex
		if ans.isOther() {
			arrows = ans.OptionCount
		}
		for j := 0; j < arrows; j++ {
			if err := send("\x1b[B"); err != nil {
				return err
			}
		}
		if ans.isOther() {
			if err := send(ans.Text); err != nil {
				return err
			}
		}
		if err := send("\r"); err != nil {
			return err
		}
	}

	time.Sleep(questionSubmitDelay)
	return s.manager.SendKeys(sessionID, "\r")
}
