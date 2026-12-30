package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
)

const (
	keyDown  = "\x1b[B"
	keyEnter = "\r"
	keySpace = " "
	testTool = "toolu_q1"
)

// shrinkQuestionDelays makes the inter-question pauses short (but non-zero)
// so the tests stay fast while still asserting that a pause happens.
func shrinkQuestionDelays(t *testing.T) {
	t.Helper()
	oldAdvance, oldSubmit := questionAdvanceDelay, questionSubmitDelay
	questionAdvanceDelay = 60 * time.Millisecond
	questionSubmitDelay = 80 * time.Millisecond
	t.Cleanup(func() {
		questionAdvanceDelay, questionSubmitDelay = oldAdvance, oldSubmit
	})
}

func postQuestionRespond(t *testing.T, url, sessionID, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", url+"/api/sessions/"+sessionID+"/question-respond", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return &http.Response{StatusCode: -1}
	}
	resp.Body.Close()
	return resp
}

type questionTestEnv struct {
	s    *Server
	url  string
	id   string
	mock *MockManager
}

// newQuestionTestEnv builds a Server directly (not via NewRouter) so tests can
// seed and mutate the pending question / permission state mid-sequence.
func newQuestionTestEnv(t *testing.T) *questionTestEnv {
	t.Helper()
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	mock := NewMockManager()
	s := &Server{
		store:            store,
		manager:          mock,
		permissions:      NewPermissionManager(),
		pendingQuestions: NewPendingQuestionManager(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/sessions/{id}/question-respond", s.handleQuestionRespond)
	mux.HandleFunc("POST /api/sessions/{id}/hook-event", s.handleHookEvent)
	mux.HandleFunc("GET /api/sessions/{id}/pending-question", s.handlePendingQuestion)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	sess, err := store.CreateManagedSession("/tmp/question-respond", `[]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return &questionTestEnv{s: s, url: ts.URL, id: sess.ID, mock: mock}
}

// storedQuestion builds a stored question with n options.
func storedQuestion(n int, multi bool) PendingQuestionItem {
	item := PendingQuestionItem{Question: fmt.Sprintf("q%d", n), MultiSelect: multi}
	for i := 0; i < n; i++ {
		item.Options = append(item.Options, PendingQuestionOption{Label: fmt.Sprintf("opt%d", i)})
	}
	return item
}

func (e *questionTestEnv) pend(t *testing.T, items ...PendingQuestionItem) {
	t.Helper()
	if !e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: testTool, Questions: items, CreatedAt: time.Now()}) {
		t.Fatal("failed to seed pending question")
	}
}

func (e *questionTestEnv) post(t *testing.T, body string) *http.Response {
	t.Helper()
	return postQuestionRespond(t, e.url, e.id, body)
}

// postWithBody posts a response and returns its status code and body text.
func (e *questionTestEnv) postWithBody(t *testing.T, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", e.url+"/api/sessions/"+e.id+"/question-respond", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return -1, ""
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

// assertResolvedNotPartial posts body and expects the "resolved elsewhere"
// 409: the card's question is gone, so there is nothing left to finish.
func (e *questionTestEnv) assertResolvedNotPartial(t *testing.T, body string) {
	t.Helper()
	code, text, hdr := e.postFull(t, body)
	if code != http.StatusConflict {
		t.Fatalf("status = %d (%q), want 409", code, text)
	}
	if hdr.Get("X-Question-Resolved") != "1" {
		t.Error("want X-Question-Resolved: 1")
	}
	if hdr.Get("X-Question-Partial-Delivery") != "" || strings.Contains(text, "finish in the terminal") {
		t.Errorf("a resolved question must not be reported as partial (body %q)", text)
	}
}

// postFull is postWithBody plus the response headers.
func (e *questionTestEnv) postFull(t *testing.T, body string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("POST", e.url+"/api/sessions/"+e.id+"/question-respond", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return -1, "", nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw), resp.Header
}

func (e *questionTestEnv) assertKeys(t *testing.T, want []string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	got := e.mock.SentKeysCopy()
	if got == nil {
		got = []string{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("keys = %q, want %q", got, want)
	}
}

// assertGap fails unless keys[i] was sent at least min after keys[i-1].
func assertGap(t *testing.T, times []time.Time, i int, min time.Duration, label string) {
	t.Helper()
	if gap := times[i].Sub(times[i-1]); gap < min {
		t.Errorf("%s: gap before key %d = %v, want >= %v", label, i, gap, min)
	}
}

func TestQuestionRespond_SingleQuestionUnchanged(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","option_index":2,"option_count":3}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	e.assertKeys(t, []string{keyDown, keyDown, keyEnter})
	if e.s.pendingQuestions.Get(e.id) != nil {
		t.Error("pending question should be cleared after a delivered answer")
	}
}

func TestQuestionRespond_SingleQuestionViaAnswersArrayUnchanged(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":-1,"option_count":2,"text":"mine"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	// Legacy single-question "Other" path stays byte-for-byte the same.
	e.assertKeys(t, []string{keyDown, keyDown, keyEnter, "mine", keyEnter})
}

func TestQuestionRespond_TwoQuestionsPausesAndSubmits(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":1,"option_count":3},{"option_index":0,"option_count":2}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	// Q1: DOWN ENTER | pause | Q2: ENTER | pause | review screen: ENTER (Submit answers)
	e.assertKeys(t, []string{keyDown, keyEnter, keyEnter, keyEnter})
	times := e.mock.SentKeyTimesCopy()
	assertGap(t, times, 2, questionAdvanceDelay, "pause between Q1 and Q2")
	assertGap(t, times, 3, questionSubmitDelay, "pause before Submit")
}

func TestQuestionRespond_FourQuestionsWithOtherText(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false), storedQuestion(2, false), storedQuestion(4, false))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[
		{"option_index":1,"option_count":3},
		{"option_index":0,"option_count":2},
		{"option_index":-1,"option_count":2,"text":"free"},
		{"option_index":2,"option_count":4}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	e.assertKeys(t, []string{
		keyDown, keyEnter, // Q1 -> option 2
		keyEnter,                           // Q2 -> option 1
		keyDown, keyDown, "free", keyEnter, // Q3 -> focus inline "Other" row, type, submit
		keyDown, keyDown, keyEnter, // Q4 -> option 3
		keyEnter, // review screen -> "Submit answers"
	})
	times := e.mock.SentKeyTimesCopy()
	assertGap(t, times, 2, questionAdvanceDelay, "pause before Q2")
	assertGap(t, times, 3, questionAdvanceDelay, "pause before Q3")
	assertGap(t, times, 7, questionAdvanceDelay, "pause before Q4")
	assertGap(t, times, 10, questionSubmitDelay, "pause before Submit")
}

func TestQuestionRespond_MultiQuestionOtherWithoutTextRejected(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false), storedQuestion(2, false))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_index":-1,"text":"  "}]}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	e.assertKeys(t, nil)
}

func TestQuestionRespond_OtherTextWithControlCharsRejected(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false), storedQuestion(2, false))

	for _, body := range []string{
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_index":-1,"text":"a\rb"}]}`,
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_index":-1,"text":"a\nb"}]}`,
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_index":-1,"text":"x\u001b[Ay"}]}`,
	} {
		resp := e.post(t, body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, resp.StatusCode)
		}
	}
	e.assertKeys(t, nil)
}

func TestQuestionRespond_SingleOtherWithControlCharsRejected(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","option_index":-1,"option_count":2,"text":"x\ry"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	e.assertKeys(t, nil)
}

func TestQuestionRespond_MultiQuestionSendErrorStops(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false), storedQuestion(2, false))
	calls := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		calls++
		if calls == 3 {
			return errors.New("pty closed")
		}
		return nil
	}

	code, text := e.postWithBody(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":1},{"option_index":0},{"option_index":0}]}`)
	// Q1's keys already reached the TUI, so this is a partial delivery.
	if code != http.StatusConflict || !strings.Contains(text, "pty closed") {
		t.Fatalf("status = %d (%q), want 409 naming the send error", code, text)
	}
	// Q1's DOWN ENTER went through; the failing third key aborts the rest.
	e.assertKeys(t, []string{keyDown, keyEnter})
}

// --- Multi-select ----------------------------------------------------------

// A multi-select question toggles each chosen option with Space, moves past
// the inline "Other" row onto the Submit/Next button and presses Enter, which
// lands on the "Review your answers" screen (shown even for a single
// multi-select question) whose default button submits.
func TestQuestionRespond_MultiSelectSingleQuestion(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(4, true))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_indexes":[2,0]}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	e.assertKeys(t, []string{
		keySpace,                   // toggle option 0
		keyDown, keyDown, keySpace, // toggle option 2
		keyDown, keyDown, // option 3, Other row
		keyDown,  // Submit button
		keyEnter, // Submit -> review screen
		keyEnter, // Submit answers
	})
	times := e.mock.SentKeyTimesCopy()
	assertGap(t, times, 8, questionSubmitDelay, "pause before Submit answers")
}

func TestQuestionRespond_MultiSelectWithOtherTextInMultiQuestion(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false), storedQuestion(3, true))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":1},{"option_indexes":[1],"text":"extra"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	e.assertKeys(t, []string{
		keyDown, keyEnter, // Q1 single-select -> option 2
		keyDown, keySpace, // Q2 toggle option 1
		keyDown, keyDown, "extra", // Other row: typing selects it
		keyDown,  // Submit/Next button
		keyEnter, // -> review screen
		keyEnter, // Submit answers
	})
}

// The server, not the client, decides whether a question is multi-select.
func TestQuestionRespond_MultiSelectDecidedByStoredQuestion(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, true))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":1,"option_count":3,"multi_select":false}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	// Not the single-select DOWN ENTER: the option is toggled and submitted.
	e.assertKeys(t, []string{keyDown, keySpace, keyDown, keyDown, keyDown, keyEnter, keyEnter})
}

func TestQuestionRespond_MultiSelectNeedsASelection(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, true))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_indexes":[]}]}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	e.assertKeys(t, nil)
}

func TestQuestionRespond_HookPreservesMultiSelect(t *testing.T) {
	e := newQuestionTestEnv(t)
	body := `{"event":"question","tool_use_id":"toolu_h","tool_input":{"questions":[{"question":"pick","multiSelect":true,"options":[{"label":"a"},{"label":"b"}]}]}}`
	req, _ := http.NewRequest("POST", e.url+"/api/sessions/"+e.id+"/hook-event", strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("hook status = %d", resp.StatusCode)
	}
	pq := e.s.pendingQuestions.Get(e.id)
	if pq == nil || !pq.Questions[0].MultiSelect {
		t.Fatalf("multiSelect lost in hook parsing: %+v", pq)
	}

	r, err := http.Get(e.url + "/api/sessions/" + e.id + "/pending-question")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(r.Body)
	r.Body.Close()
	var out struct {
		Questions []struct {
			MultiSelect bool `json:"multiSelect"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Questions) != 1 || !out.Questions[0].MultiSelect {
		t.Errorf("pending-question should expose multiSelect, got %s", raw)
	}
}

// --- Binding answers to the pending question --------------------------------

func TestQuestionRespond_ToolUseIDRequired(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)

	// Nothing pending: the card's question was resolved elsewhere.
	code, _, hdr := e.postFull(t, `{"tool_use_id":"toolu_q1","option_index":0}`)
	if code != http.StatusConflict || hdr.Get("X-Question-Resolved") != "1" {
		t.Errorf("no pending question: status = %d resolved=%q, want 409 + X-Question-Resolved", code, hdr.Get("X-Question-Resolved"))
	}

	e.pend(t, storedQuestion(2, false))
	code, _, hdr = e.postFull(t, `{"option_index":0,"option_count":2}`)
	if code != http.StatusConflict || hdr.Get("X-Question-Resolved") != "" {
		t.Errorf("missing tool_use_id: status = %d resolved=%q, want plain 409", code, hdr.Get("X-Question-Resolved"))
	}
	// A different question is pending, so the card's own one was resolved.
	code, _, hdr = e.postFull(t, `{"tool_use_id":"toolu_other","option_index":0}`)
	if code != http.StatusConflict || hdr.Get("X-Question-Resolved") != "1" {
		t.Errorf("mismatched tool_use_id: status = %d resolved=%q, want 409 + X-Question-Resolved", code, hdr.Get("X-Question-Resolved"))
	}
	e.assertKeys(t, nil)
	if e.s.pendingQuestions.Get(e.id) == nil {
		t.Error("a rejected response must not clear the pending question")
	}
}

func TestQuestionRespond_ShapeMismatchRejected(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, true))

	for _, body := range []string{
		// wrong answer count
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":0}]}`,
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_indexes":[0]},{"option_index":0}]}`,
		// single-select index out of range (client option_count is ignored)
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":3,"option_count":9},{"option_indexes":[0]}]}`,
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":-2},{"option_indexes":[0]}]}`,
		// multi-select index out of range / duplicated
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_indexes":[2]}]}`,
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_indexes":[-1]}]}`,
		`{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_indexes":[1,1]}]}`,
	} {
		if resp := e.post(t, body); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, resp.StatusCode)
		}
	}
	e.assertKeys(t, nil)
}

func TestQuestionRespond_ConcurrentResponsesDoNotInterleave(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))

	body := `{"tool_use_id":"toolu_q1","answers":[{"option_index":2},{"option_index":1}]}`
	var wg sync.WaitGroup
	codes := make([]int, 2)
	bodies := make([]string, 2)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], bodies[i] = e.postWithBody(t, body)
		}(i)
	}
	wg.Wait()

	ok, conflict := 0, 0
	for i, c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
			conflict++
			// The loser is refused because the winner already delivered and
			// cleared the question (it waits on the delivery lock first).
			if !strings.Contains(bodies[i], errQuestionNotPending.Error()) {
				t.Errorf("409 body = %q, want %q", bodies[i], errQuestionNotPending.Error())
			}
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("status codes = %v, want one 200 and one 409", codes)
	}
	e.assertKeys(t, []string{keyDown, keyDown, keyEnter, keyDown, keyEnter, keyEnter})
}

func TestQuestionRespond_ResolvedMidSequenceStops(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))
	sent := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		sent++
		if sent == 2 {
			// Answered in the TUI right after Q1's Enter.
			e.s.pendingQuestions.Delete(e.id)
		}
		return nil
	}

	e.assertResolvedNotPartial(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":1},{"option_index":0}]}`)
	e.assertKeys(t, []string{keyDown, keyEnter})
}

func TestQuestionRespond_ResolvedBeforeReviewSubmitStops(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))
	sent := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		sent++
		if sent == 3 {
			e.s.pendingQuestions.Delete(e.id)
		}
		return nil
	}

	e.assertResolvedNotPartial(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":1},{"option_index":0}]}`)
	// The review-screen submit is withheld.
	e.assertKeys(t, []string{keyDown, keyEnter, keyEnter})
}

func TestQuestionRespond_PermissionPendingMidSequenceStops(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))
	sent := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		sent++
		if sent == 2 {
			e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash"})
		}
		return nil
	}

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":1},{"option_index":0}]}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	e.assertKeys(t, []string{keyDown, keyEnter})
}

// --- Retrying after a failed delivery --------------------------------------
//
// Keys are relative (Down moves focus, Enter advances), so a retry replays the
// whole sequence from Q1/option 0. That is only safe when no key reached the
// PTY. Once any key was delivered the TUI has moved on: the claim is kept and
// the user is told to finish in the terminal.

const q2Body = `{"tool_use_id":"toolu_q1","answers":[{"option_index":1},{"option_index":0}]}`

func (e *questionTestEnv) assertClaimed(t *testing.T, want bool) {
	t.Helper()
	pq := e.s.pendingQuestions.Get(e.id)
	if pq == nil {
		t.Fatal("pending question must be kept")
	}
	e.s.pendingQuestions.mu.Lock()
	got := pq.claimed
	e.s.pendingQuestions.mu.Unlock()
	if got != want {
		t.Errorf("claimed = %v, want %v", got, want)
	}
}

func TestQuestionRespond_SendKeysFailureAfterEnterRefusesRetry(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))
	calls := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		calls++
		if calls == 3 { // Q2's Enter, after Q1's Enter reached the PTY
			return errors.New("pty busy")
		}
		return nil
	}
	code, text, hdr := e.postFull(t, q2Body)
	if code != http.StatusConflict || !strings.Contains(text, "partially delivered") {
		t.Fatalf("first attempt: status = %d (%q), want 409 partially delivered", code, text)
	}
	if hdr.Get("X-Question-Partial-Delivery") != "1" {
		t.Error("partial delivery must set X-Question-Partial-Delivery: 1")
	}
	e.assertKeys(t, []string{keyDown, keyEnter})
	e.assertClaimed(t, true)
	e.mock.OnSendKeys = nil

	code, text, hdr = e.postFull(t, q2Body)
	if code != http.StatusConflict || !strings.Contains(text, errQuestionClaimed.Error()) {
		t.Fatalf("retry: status = %d (%q), want 409 %q", code, text, errQuestionClaimed.Error())
	}
	// A card rebuilt after a page reload must lock too, not loop on retries.
	if hdr.Get("X-Question-Partial-Delivery") != "1" {
		t.Error("a claimed question must report X-Question-Partial-Delivery: 1")
	}
	if !strings.Contains(text, "finish in the terminal") {
		t.Errorf("retry body = %q, want it to say finish in the terminal", text)
	}
	e.assertKeys(t, []string{keyDown, keyEnter}) // nothing replayed
}

func TestQuestionRespond_SendKeysFailureBeforeAnyKeyAllowsRetry(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))
	e.mock.OnSendKeys = func(_, _ string) error { return errors.New("pty busy") }
	code, _, hdr := e.postFull(t, q2Body)
	if code != http.StatusInternalServerError {
		t.Fatalf("first attempt: status = %d, want 500", code)
	}
	if hdr.Get("X-Question-Partial-Delivery") != "" {
		t.Error("nothing was delivered; must not report partial delivery")
	}
	e.assertKeys(t, nil)
	e.assertClaimed(t, false)
	e.mock.OnSendKeys = nil

	code, text := e.postWithBody(t, q2Body)
	if code != http.StatusOK {
		t.Fatalf("retry: status = %d (%s), want 200", code, text)
	}
	e.assertKeys(t, []string{keyDown, keyEnter, keyEnter, keyEnter})
	if e.s.pendingQuestions.Get(e.id) != nil {
		t.Error("successful retry must clear the pending question")
	}
}

func TestQuestionRespond_PermissionAfterEnterRefusesRetry(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))
	sent := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		sent++
		if sent == 2 { // Q1's Enter
			e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash"})
		}
		return nil
	}
	code, text := e.postWithBody(t, q2Body)
	if code != http.StatusConflict || !strings.Contains(text, "partially delivered") {
		t.Fatalf("first attempt: status = %d (%q), want 409 partially delivered", code, text)
	}
	e.assertKeys(t, []string{keyDown, keyEnter})
	e.assertClaimed(t, true)
	e.mock.OnSendKeys = nil
	e.s.permissions.DeleteIf(e.id, e.s.permissions.Get(e.id))

	code, text = e.postWithBody(t, q2Body)
	if code != http.StatusConflict || !strings.Contains(text, errQuestionClaimed.Error()) {
		t.Fatalf("retry: status = %d (%q), want 409 %q", code, text, errQuestionClaimed.Error())
	}
	e.assertKeys(t, []string{keyDown, keyEnter})
}

func TestQuestionRespond_PermissionBeforeAnyKeyAllowsRetry(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))
	e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash"})

	code, text := e.postWithBody(t, q2Body)
	if code != http.StatusConflict || strings.Contains(text, "partially delivered") {
		t.Fatalf("first attempt: status = %d (%q), want plain 409", code, text)
	}
	// The guard runs before every key, not only before Enter.
	e.assertKeys(t, nil)
	e.assertClaimed(t, false)
	e.s.permissions.DeleteIf(e.id, e.s.permissions.Get(e.id))

	code, text = e.postWithBody(t, q2Body)
	if code != http.StatusOK {
		t.Fatalf("retry: status = %d (%s), want 200", code, text)
	}
	e.assertKeys(t, []string{keyDown, keyEnter, keyEnter, keyEnter})
}

func TestQuestionRespond_PermissionBetweenArrowsStops(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false))
	sent := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		sent++
		if sent == 1 {
			e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash"})
		}
		return nil
	}
	code, text := e.postWithBody(t, `{"tool_use_id":"toolu_q1","option_index":2}`)
	if code != http.StatusConflict || !strings.Contains(text, "partially delivered") {
		t.Fatalf("status = %d (%q), want 409 partially delivered", code, text)
	}
	e.assertKeys(t, []string{keyDown}) // second Down withheld
	e.assertClaimed(t, true)
}

// --- Success cleanup -----------------------------------------------------------

func TestQuestionRespond_SuccessBroadcastsQuestionCleared(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false))
	b := e.mock.GetBroadcaster(e.id)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	if code, text := e.postWithBody(t, `{"tool_use_id":"toolu_q1","option_index":0}`); code != http.StatusOK {
		t.Fatalf("status = %d (%s)", code, text)
	}
	select {
	case msg := <-ch:
		if !strings.Contains(msg, `"question_cleared"`) {
			t.Errorf("broadcast = %s, want question_cleared", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("question_cleared not broadcast")
	}
}

func TestQuestionRespond_NewerQuestionSurvivesSuccess(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false))
	b := e.mock.GetBroadcaster(e.id)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)
	e.mock.OnSendKeys = func(_, seq string) error {
		if seq == keyEnter {
			// The answer lands and Claude asks the next question before the
			// handler cleans up.
			e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: "toolu_q2", Questions: []PendingQuestionItem{storedQuestion(2, false)}})
		}
		return nil
	}

	if code, text := e.postWithBody(t, `{"tool_use_id":"toolu_q1","option_index":0}`); code != http.StatusOK {
		t.Fatalf("status = %d (%s)", code, text)
	}
	if pq := e.s.pendingQuestions.Get(e.id); pq == nil || pq.ToolUseID != "toolu_q2" {
		t.Fatalf("newer question must survive cleanup, got %+v", pq)
	}
	select {
	case msg := <-ch:
		t.Errorf("no question_cleared expected for the newer question, got %s", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

// --- Request validation ----------------------------------------------------------

func TestQuestionRespond_ValidationBranches(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false), storedQuestion(2, true))

	for _, tc := range []struct{ name, body, want string }{
		{"invalid json", `{`, "invalid json"},
		{"no answers", `{"tool_use_id":"toolu_q1"}`, "missing answers or option_index"},
		{"single missing option_index", `{"tool_use_id":"toolu_q1","answers":[{},{"option_indexes":[0]}]}`, "missing option_index"},
		{"single Other without text", `{"tool_use_id":"toolu_q1","answers":[{"option_index":-1,"text":"  "},{"option_indexes":[0]}]}`, "needs text"},
		{"multi nothing selected", `{"tool_use_id":"toolu_q1","answers":[{"option_index":0},{"option_indexes":[],"text":" "}]}`, "select at least one option"},
		{"control chars", `{"tool_use_id":"toolu_q1","answers":[{"option_index":-1,"text":"a\rb"},{"option_indexes":[0]}]}`, "control characters"},
	} {
		code, text := e.postWithBody(t, tc.body)
		if code != http.StatusBadRequest || !strings.Contains(text, tc.want) {
			t.Errorf("%s: status = %d (%q), want 400 containing %q", tc.name, code, text, tc.want)
		}
	}
	e.assertKeys(t, nil)
	e.assertClaimed(t, false)
}

func TestQuestionRespond_MultiSelectSingleIndexFallback(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, true))

	// An older client sends option_index for a stored multi-select question.
	if code, text := e.postWithBody(t, `{"tool_use_id":"toolu_q1","option_index":1}`); code != http.StatusOK {
		t.Fatalf("status = %d (%s)", code, text)
	}
	e.assertKeys(t, []string{keyDown, keySpace, keyDown, keyDown, keyDown, keyEnter, keyEnter})
}

func TestQuestionRespond_OversizedBodyRejected(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false))

	big := strings.Repeat("x", maxQuestionRespondBody+1)
	code, _ := e.postWithBody(t, `{"tool_use_id":"toolu_q1","option_index":-1,"text":"`+big+`"}`)
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", code)
	}
	e.assertKeys(t, nil)
}

// --- Multi-select "Other" ----------------------------------------------------

func TestQuestionRespond_MultiSelectOtherOnly(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, true))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_indexes":[],"text":"note"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	e.assertKeys(t, []string{
		keyDown, keyDown, keyDown, "note", // Other row: typing selects it
		keyDown,  // Submit button
		keyEnter, // -> review screen
		keyEnter, // Submit answers
	})
}

func TestQuestionRespond_MultiSelectLastOptionPlusOther(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, true))

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_indexes":[2],"text":"x"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	e.assertKeys(t, []string{
		keyDown, keyDown, keySpace, // toggle last option
		keyDown, "x", // Other row
		keyDown,  // Submit button
		keyEnter, // -> review screen
		keyEnter, // Submit answers
	})
}

// --- Abort checks --------------------------------------------------------------

func TestQuestionRespond_LegacyOtherResolvedBetweenEntersStops(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(2, false))
	sent := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		sent++
		if sent == 3 { // the Enter that opens the "Other" input
			e.s.pendingQuestions.Delete(e.id)
		}
		return nil
	}

	e.assertResolvedNotPartial(t, `{"tool_use_id":"toolu_q1","option_index":-1,"text":"mine"}`)
	// The per-key guard withholds the text and the final submitting Enter.
	e.assertKeys(t, []string{keyDown, keyDown, keyEnter})
}

func TestQuestionRespond_PermissionBeforeReviewSubmitStops(t *testing.T) {
	shrinkQuestionDelays(t)
	e := newQuestionTestEnv(t)
	e.pend(t, storedQuestion(3, false), storedQuestion(2, false))
	sent := 0
	e.mock.OnSendKeys = func(_, _ string) error {
		sent++
		if sent == 3 { // Q2's Enter, just before the review screen
			e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash"})
		}
		return nil
	}

	resp := e.post(t, `{"tool_use_id":"toolu_q1","answers":[{"option_index":1},{"option_index":0}]}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	e.assertKeys(t, []string{keyDown, keyEnter, keyEnter})
}

// --- Lock cleanup ----------------------------------------------------------------

func TestQuestionKeyLockRemovedOnSessionDelete(t *testing.T) {
	e := newQuestionTestEnv(t)
	e.s.questionKeyLock(e.id)
	if _, ok := e.s.questionKeyLocks.Load(e.id); !ok {
		t.Fatal("lock should exist after first use")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /api/sessions/{id}", e.s.handleDeleteSession)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	req, _ := http.NewRequest("DELETE", ts.URL+"/api/sessions/"+e.id, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	if _, ok := e.s.questionKeyLocks.Load(e.id); ok {
		t.Error("questionKeyLocks entry must be removed when the session is deleted")
	}
}
