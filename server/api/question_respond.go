package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// questionAnswer is one answer as sent by the web card. Only the selection is
// taken from the client; whether the question is multi-select and how many
// options it has come from the stored pending question.
type questionAnswer struct {
	// OptionIndex selects one option of a single-select question; -1 means
	// the inline "Other" row with Text.
	OptionIndex *int `json:"option_index"`
	// OptionIndexes are the options toggled on for a multi-select question.
	OptionIndexes []int  `json:"option_indexes"`
	Text          string `json:"text"`
	// OptionCount and MultiSelect are accepted for backward compatibility but
	// ignored: the server-held question is authoritative.
	OptionCount int  `json:"option_count"`
	MultiSelect bool `json:"multi_select"`
}

// questionPlan is a validated answer, ready to turn into keystrokes.
type questionPlan struct {
	multi       bool
	optionCount int
	index       int   // single-select: chosen option (ignored when other)
	indexes     []int // multi-select: ascending, unique
	other       bool  // "Other" row with text
	text        string
}

// errQuestionAborted stops delivery when the question was resolved elsewhere
// or a permission dialog took over the TUI mid-sequence.
var errQuestionAborted = errors.New("question was resolved or a permission request is pending; stopped sending keys")

// hasControlChars reports whether s contains a control character. Free text is
// written to the PTY verbatim, so a \r or an escape sequence would act as a
// keystroke and knock the dialog out of step with the remaining answers.
func hasControlChars(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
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

const (
	keySeqDown  = "\x1b[B"
	keySeqEnter = "\r"
	// keySeqToggle toggles the focused option of a multi-select question.
	// Space (rather than Enter, which also toggles) keeps Enter reserved for
	// advancing the dialog.
	keySeqToggle = " "
)

// planQuestionAnswers validates answers against the stored question shape.
func planQuestionAnswers(stored []PendingQuestionItem, answers []questionAnswer) ([]questionPlan, error) {
	if len(answers) != len(stored) {
		return nil, fmt.Errorf("expected %d answers, got %d", len(stored), len(answers))
	}
	plans := make([]questionPlan, len(answers))
	for i, ans := range answers {
		sq := stored[i]
		n := len(sq.Options)
		if hasControlChars(ans.Text) {
			return nil, errors.New("answer text must not contain control characters")
		}
		p := questionPlan{multi: sq.MultiSelect, optionCount: n}
		if sq.MultiSelect {
			idxs := ans.OptionIndexes
			if idxs == nil && ans.OptionIndex != nil && *ans.OptionIndex >= 0 {
				idxs = []int{*ans.OptionIndex}
			}
			seen := make(map[int]bool, len(idxs))
			for _, idx := range idxs {
				if idx < 0 || idx >= n {
					return nil, fmt.Errorf("question %d: option %d out of range", i+1, idx)
				}
				if seen[idx] {
					return nil, fmt.Errorf("question %d: option %d selected twice", i+1, idx)
				}
				seen[idx] = true
				p.indexes = append(p.indexes, idx)
			}
			sort.Ints(p.indexes)
			// Blank text means no "Other"; non-blank text is typed verbatim.
			p.other = strings.TrimSpace(ans.Text) != ""
			if p.other {
				p.text = ans.Text
			}
			if len(p.indexes) == 0 && !p.other {
				return nil, fmt.Errorf("question %d: select at least one option", i+1)
			}
		} else {
			if ans.OptionIndex == nil {
				return nil, fmt.Errorf("question %d: missing option_index", i+1)
			}
			idx := *ans.OptionIndex
			switch {
			case idx == -1:
				if strings.TrimSpace(ans.Text) == "" {
					return nil, errors.New("an \"Other\" answer needs text")
				}
				p.other, p.text = true, ans.Text
			case idx >= 0 && idx < n:
				p.index = idx
			default:
				return nil, fmt.Errorf("question %d: option %d out of range", i+1, idx)
			}
		}
		plans[i] = p
	}
	return plans, nil
}

// questionKeyLock returns the per-session mutex serializing key delivery.
func (s *Server) questionKeyLock(sessionID string) *sync.Mutex {
	v, _ := s.questionKeyLocks.LoadOrStore(sessionID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// handleQuestionRespond sends the user's AskUserQuestion selection to the
// Claude Code TUI via PTY keystrokes. The response must name the pending
// question's tool_use_id; its shape is checked against the stored question.
func (s *Server) handleQuestionRespond(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	// Request contract: tool_use_id is always required and must name the
	// pending question. Answers go in "answers", one per question. The
	// top-level option_index/text pair is a shorthand for a single answer
	// (kept for older clients) and is validated exactly like answers[0]: an
	// index into the stored options, or -1 for "Other" with text.
	var raw struct {
		ToolUseID   string           `json:"tool_use_id"`
		Answers     []questionAnswer `json:"answers"`
		OptionIndex *int             `json:"option_index"`
		Text        string           `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	answers := raw.Answers
	if len(answers) == 0 {
		if raw.OptionIndex == nil {
			http.Error(w, "missing answers or option_index", http.StatusBadRequest)
			return
		}
		answers = []questionAnswer{{OptionIndex: raw.OptionIndex, Text: raw.Text}}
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

	pending := s.pendingQuestions.Get(sessionID)
	if pending == nil || raw.ToolUseID == "" || pending.ToolUseID != raw.ToolUseID {
		http.Error(w, "no matching pending question", http.StatusConflict)
		return
	}
	plans, err := planQuestionAnswers(pending.Questions, answers)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	mu := s.questionKeyLock(sessionID)
	mu.Lock()
	defer mu.Unlock()

	// Claim under the delivery lock: a concurrent response for the same
	// question gets 409 and never sends a key.
	if err := s.pendingQuestions.Claim(sessionID, raw.ToolUseID); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	sendErr := s.sendQuestionAnswers(sessionID, raw.ToolUseID, plans)
	if sendErr != nil {
		// Release the claim so the web card can retry once the PTY recovers
		// or the permission dialog clears.
		s.pendingQuestions.Unclaim(sessionID, raw.ToolUseID)
	}
	if errors.Is(sendErr, errQuestionAborted) {
		http.Error(w, sendErr.Error(), http.StatusConflict)
		return
	}
	if sendErr != nil {
		http.Error(w, fmt.Sprintf("failed to send keystrokes: %v", sendErr), http.StatusInternalServerError)
		return
	}

	if s.pendingQuestions.DeleteIf(sessionID, raw.ToolUseID) {
		s.manager.GetBroadcaster(sessionID).Send(`{"type":"question_cleared"}`)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// sendQuestionAnswers drives the AskUserQuestion dialog. Before every Enter it
// re-checks that the question is still pending and no permission dialog has
// appeared, so a question answered in the TUI can't swallow our keys.
//
// Dialog behaviour (CLI 2.1+):
//   - single-select: Down to the option, Enter selects and advances. "Other"
//     is the inline text row right after the options.
//   - multi-select: Space toggles the focused option; typing on the "Other"
//     row selects it; Down past the "Other" row focuses the Next/Submit
//     button, whose Enter advances.
//   - after the last question a "Review your answers" screen appears unless
//     the dialog is one single-select question; Enter submits it.
func (s *Server) sendQuestionAnswers(sessionID, toolUseID string, plans []questionPlan) error {
	send := func(seq string) error {
		if err := s.manager.SendKeys(sessionID, seq); err != nil {
			return err
		}
		time.Sleep(questionKeyDelay)
		return nil
	}
	enter := func() error {
		if !s.pendingQuestions.IsPending(sessionID, toolUseID) || s.permissions.Get(sessionID) != nil {
			return errQuestionAborted
		}
		return send(keySeqEnter)
	}
	downs := func(n int) error {
		for i := 0; i < n; i++ {
			if err := send(keySeqDown); err != nil {
				return err
			}
		}
		return nil
	}

	// Legacy single-question "Other": select the row, wait for the input to
	// appear, then type and submit.
	if len(plans) == 1 && !plans[0].multi && plans[0].other {
		p := plans[0]
		if err := downs(p.optionCount); err != nil {
			return err
		}
		if err := enter(); err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
		if err := send(p.text); err != nil {
			return err
		}
		return enter()
	}

	for i, p := range plans {
		if i > 0 {
			time.Sleep(questionAdvanceDelay)
		}
		if p.multi {
			cursor := 0
			for _, idx := range p.indexes {
				if err := downs(idx - cursor); err != nil {
					return err
				}
				if err := send(keySeqToggle); err != nil {
					return err
				}
				cursor = idx
			}
			if p.other {
				if err := downs(p.optionCount - cursor); err != nil {
					return err
				}
				if err := send(p.text); err != nil {
					return err
				}
				cursor = p.optionCount
			}
			// Down to the "Other" row, then once more onto Next/Submit.
			if err := downs(p.optionCount - cursor + 1); err != nil {
				return err
			}
		} else {
			arrows := p.index
			if p.other {
				arrows = p.optionCount
			}
			if err := downs(arrows); err != nil {
				return err
			}
			if p.other {
				if err := send(p.text); err != nil {
					return err
				}
			}
		}
		if err := enter(); err != nil {
			return err
		}
	}

	if len(plans) == 1 && !plans[0].multi {
		return nil
	}
	time.Sleep(questionSubmitDelay)
	if !s.pendingQuestions.IsPending(sessionID, toolUseID) || s.permissions.Get(sessionID) != nil {
		return errQuestionAborted
	}
	return s.manager.SendKeys(sessionID, keySeqEnter)
}
