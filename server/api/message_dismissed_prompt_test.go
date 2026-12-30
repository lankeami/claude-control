package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// dismissedPromptCause is the persisted cause string for a web message that
// dismissed a pending question or permission prompt (#414). Pinned as a
// literal since it is stored in harness_interrupt rows.
const dismissedPromptCause = managed.HarnessCause("message_dismissed_prompt")

func newInteractiveSendEnv(t *testing.T, state string, running bool) *questionTestEnv {
	t.Helper()
	e := newQuestionTestEnv(t)
	e.mock.ConfigValue = managed.Config{Mode: "interactive", BinaryPath: "/usr/local/bin/claude-controller", ServerPort: 8080}
	e.mock.SetInteractiveRunning(e.id, running)
	if err := e.s.store.UpdateActivityState(e.id, state); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *questionTestEnv) send(t *testing.T, msg string) *httptest.ResponseRecorder {
	t.Helper()
	sess, err := e.s.store.GetSession(e.id)
	if err != nil {
		t.Fatal(err)
	}
	if sess == nil {
		t.Fatal("session not found")
	}
	rec := httptest.NewRecorder()
	e.s.handleSendMessageInteractive(rec, sess, msg, "", nil)
	return rec
}

// messageIndexes returns the index of the first harness_interrupt row and
// the first user row (-1 when absent).
func (e *questionTestEnv) messageIndexes(t *testing.T) (harnessIdx, userIdx int) {
	t.Helper()
	msgs, err := e.s.store.ListMessages(e.id)
	if err != nil {
		t.Fatal(err)
	}
	harnessIdx, userIdx = -1, -1
	for i, m := range msgs {
		switch m.Role {
		case "harness_interrupt":
			if harnessIdx == -1 {
				harnessIdx = i
			}
		case "user":
			if userIdx == -1 {
				userIdx = i
			}
		}
	}
	return harnessIdx, userIdx
}

// TestWebMessageDuringPendingToolCallRecordsHarnessCause: a web message sent
// while an AskUserQuestion or relayed permission request is pending gets
// delivered with SendPrompt, whose ESC dismisses the dialog and makes the CLI
// record "the user doesn't want to proceed". That rejection must be labeled
// as a harness cause (message_dismissed_prompt) before the prompt goes out,
// never left as an unlabeled user rejection (#414). Once the controller has
// dismissed the dialog, its pending question/permission state is cleared so
// an in-flight question delivery stops instead of typing into the new prompt.
func TestWebMessageDuringPendingToolCallRecordsHarnessCause(t *testing.T) {
	cases := []struct {
		name    string
		state   string
		seed    func(e *questionTestEnv)
		cleared func(e *questionTestEnv) bool
	}{
		{"question pending", "waiting", func(e *questionTestEnv) {
			e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: "toolu_q", Questions: []PendingQuestionItem{storedQuestion(2, false)}, CreatedAt: time.Now()})
		}, func(e *questionTestEnv) bool { return e.s.pendingQuestions.Get(e.id) == nil }},
		{"permission pending", "input_needed", func(e *questionTestEnv) {
			e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash", ResponseCh: make(chan string, 1), CreatedAt: time.Now()})
		}, func(e *questionTestEnv) bool { return e.s.permissions.Get(e.id) == nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newInteractiveSendEnv(t, tc.state, true)
			tc.seed(e)
			events := e.mock.GetBroadcaster(e.id).Subscribe()

			rec := e.send(t, "your question was interrupted")

			if !strings.Contains(rec.Body.String(), "started") {
				t.Errorf("response = %q, want started", rec.Body.String())
			}
			if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != dismissedPromptCause {
				t.Fatalf("harness causes = %v, want [%s]", c, dismissedPromptCause)
			}
			if c, ok := e.mock.ConsumeHarnessInterrupt(e.id); !ok || c != dismissedPromptCause {
				t.Fatalf("pending harness cause = %q (ok=%v), want %q for UserPromptSubmit", c, ok, dismissedPromptCause)
			}
			harnessIdx, userIdx := e.messageIndexes(t)
			if harnessIdx == -1 {
				t.Fatal("no harness_interrupt row persisted")
			}
			if userIdx == -1 {
				t.Fatal("no user message row persisted")
			}
			if harnessIdx > userIdx {
				t.Errorf("harness_interrupt row (%d) should precede the user message (%d)", harnessIdx, userIdx)
			}
			if !sawHarnessEvent(events, dismissedPromptCause) {
				t.Errorf("no harness_interrupt SSE event with cause %q", dismissedPromptCause)
			}
			if !tc.cleared(e) {
				t.Error("pending dialog state still set after the controller dismissed it")
			}
		})
	}
}

func sawHarnessEvent(events chan string, cause managed.HarnessCause) bool {
	for {
		select {
		case raw := <-events:
			var ev struct{ Type, Cause string }
			if json.Unmarshal([]byte(raw), &ev) == nil && ev.Type == "harness_interrupt" && ev.Cause == string(cause) {
				return true
			}
		default:
			return false
		}
	}
}

// TestWebMessageWhenDismissInterruptFailsStillSends: if the labeling ESC
// fails, no harness cause is recorded, and the user's message is still
// persisted and sent.
func TestWebMessageWhenDismissInterruptFailsStillSends(t *testing.T) {
	e := newInteractiveSendEnv(t, "waiting", true)
	e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: "toolu_q", Questions: []PendingQuestionItem{storedQuestion(2, false)}, CreatedAt: time.Now()})
	e.mock.OnInterruptInteractiveWithCause = func(string, managed.HarnessCause) error {
		return errors.New("pty write failed")
	}

	rec := e.send(t, "hello")

	if !strings.Contains(rec.Body.String(), "started") {
		t.Errorf("response = %q, want started", rec.Body.String())
	}
	if c := e.mock.InterruptCausesCopy(); len(c) != 0 {
		t.Fatalf("harness causes = %v, want none", c)
	}
	harnessIdx, userIdx := e.messageIndexes(t)
	if harnessIdx != -1 {
		t.Error("harness_interrupt row persisted although the ESC failed")
	}
	if userIdx == -1 {
		t.Error("user message row not persisted")
	}
}

// TestWebMessageWithNoRunningProcessRecordsNoHarnessCause: with no live
// process there is no dialog to dismiss, so a stale pending entry must not
// produce an ESC or a harness cause.
func TestWebMessageWithNoRunningProcessRecordsNoHarnessCause(t *testing.T) {
	e := newInteractiveSendEnv(t, "idle", false)
	e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: "toolu_q", Questions: []PendingQuestionItem{storedQuestion(2, false)}, CreatedAt: time.Now()})
	e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash", ResponseCh: make(chan string, 1), CreatedAt: time.Now()})

	e.send(t, "hello")

	if c := e.mock.InterruptCausesCopy(); len(c) != 0 {
		t.Fatalf("harness causes = %v, want none", c)
	}
}

// TestWebMessageWithNothingPendingRecordsNoHarnessCause: an ordinary send
// with no pending tool call must not record a harness cause.
func TestWebMessageWithNothingPendingRecordsNoHarnessCause(t *testing.T) {
	e := newInteractiveSendEnv(t, "waiting", true)
	e.send(t, "hello")
	if c := e.mock.InterruptCausesCopy(); len(c) != 0 {
		t.Fatalf("harness causes = %v, want none", c)
	}
}

// TestWebMessageDuringQuestionDeliveryNeverInterleavesKeys: a web message
// sent while a /question-respond delivery is mid-sequence must not dismiss
// the dialog under it. The dismissal waits for the delivery (they share the
// per-session key lock), so no answer key ever lands after the dismiss ESC
// and the user's answer is delivered whole (#420 review round 1).
func TestWebMessageDuringQuestionDeliveryNeverInterleavesKeys(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newInteractiveSendEnv(t, "waiting", true)
	e.pend(t, storedQuestion(3, false), storedQuestion(3, false))

	started := make(chan struct{})
	var once sync.Once
	e.mock.OnSendKeys = func(_, _ string) error {
		once.Do(func() { close(started) })
		return nil
	}
	var mu sync.Mutex
	keysAtEsc := -1
	e.mock.OnInterruptInteractiveWithCause = func(string, managed.HarnessCause) error {
		mu.Lock()
		keysAtEsc = len(e.mock.SentKeysCopy())
		mu.Unlock()
		// Give a racing delivery time to keep typing after the ESC.
		time.Sleep(200 * time.Millisecond)
		return nil
	}

	type result struct {
		code int
		body string
	}
	delivery := make(chan result, 1)
	go func() {
		code, body := e.postWithBody(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":2},{"option_index":2}]}`)
		delivery <- result{code, body}
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("delivery never started")
	}

	sess, err := e.s.store.GetSession(e.id)
	if err != nil || sess == nil {
		t.Fatalf("session: %v", err)
	}
	sent := make(chan struct{})
	go func() {
		e.s.handleSendMessageInteractive(httptest.NewRecorder(), sess, "a new message", "", nil)
		close(sent)
	}()

	var res result
	select {
	case res = <-delivery:
	case <-time.After(5 * time.Second):
		t.Fatal("delivery did not finish")
	}
	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		t.Fatal("web message send did not finish")
	}

	mu.Lock()
	esc := keysAtEsc
	mu.Unlock()
	if keys := e.mock.SentKeysCopy(); esc != -1 && len(keys) > esc {
		t.Fatalf("%d answer keys sent after the dismiss ESC (keys=%q, esc after %d)", len(keys)-esc, keys, esc)
	}
	if res.code != http.StatusOK {
		t.Errorf("delivery status = %d (%q), want 200: the answer should complete before the message", res.code, res.body)
	}
}
