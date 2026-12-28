package api

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	keyDown  = "\x1b[B"
	keyEnter = "\r"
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
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func newQuestionTestSession(t *testing.T) (string, string, *MockManager) {
	t.Helper()
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/question-respond", `[]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return ts.URL, sess.ID, mock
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
	url, id, mock := newQuestionTestSession(t)

	resp := postQuestionRespond(t, url, id, `{"option_index":2,"option_count":3}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	want := []string{keyDown, keyDown, keyEnter}
	if got := mock.SentKeysCopy(); !reflect.DeepEqual(got, want) {
		t.Errorf("keys = %q, want %q", got, want)
	}
}

func TestQuestionRespond_SingleQuestionViaAnswersArrayUnchanged(t *testing.T) {
	shrinkQuestionDelays(t)
	url, id, mock := newQuestionTestSession(t)

	resp := postQuestionRespond(t, url, id, `{"answers":[{"option_index":-1,"option_count":2,"text":"mine"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	// Legacy single-question "Other" path stays byte-for-byte the same.
	want := []string{keyDown, keyDown, keyEnter, "mine", keyEnter}
	if got := mock.SentKeysCopy(); !reflect.DeepEqual(got, want) {
		t.Errorf("keys = %q, want %q", got, want)
	}
}

func TestQuestionRespond_TwoQuestionsPausesAndSubmits(t *testing.T) {
	shrinkQuestionDelays(t)
	url, id, mock := newQuestionTestSession(t)

	resp := postQuestionRespond(t, url, id,
		`{"answers":[{"option_index":1,"option_count":3},{"option_index":0,"option_count":2}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	// Q1: DOWN ENTER | pause | Q2: ENTER | pause | review screen: ENTER (Submit answers)
	want := []string{keyDown, keyEnter, keyEnter, keyEnter}
	got := mock.SentKeysCopy()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %q, want %q", got, want)
	}
	times := mock.SentKeyTimesCopy()
	assertGap(t, times, 2, questionAdvanceDelay, "pause between Q1 and Q2")
	assertGap(t, times, 3, questionSubmitDelay, "pause before Submit")
}

func TestQuestionRespond_FourQuestionsWithOtherText(t *testing.T) {
	shrinkQuestionDelays(t)
	url, id, mock := newQuestionTestSession(t)

	resp := postQuestionRespond(t, url, id, `{"answers":[
		{"option_index":1,"option_count":3},
		{"option_index":0,"option_count":2},
		{"option_index":-1,"option_count":2,"text":"free"},
		{"option_index":2,"option_count":4}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	want := []string{
		keyDown, keyEnter, // Q1 -> option 2
		keyEnter,                           // Q2 -> option 1
		keyDown, keyDown, "free", keyEnter, // Q3 -> focus inline "Other" row, type, submit
		keyDown, keyDown, keyEnter, // Q4 -> option 3
		keyEnter, // review screen -> "Submit answers"
	}
	got := mock.SentKeysCopy()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %q, want %q", got, want)
	}
	times := mock.SentKeyTimesCopy()
	assertGap(t, times, 2, questionAdvanceDelay, "pause before Q2")
	assertGap(t, times, 3, questionAdvanceDelay, "pause before Q3")
	assertGap(t, times, 7, questionAdvanceDelay, "pause before Q4")
	assertGap(t, times, 10, questionSubmitDelay, "pause before Submit")
}

func TestQuestionRespond_MultiQuestionOtherWithoutTextRejected(t *testing.T) {
	shrinkQuestionDelays(t)
	url, id, mock := newQuestionTestSession(t)

	resp := postQuestionRespond(t, url, id,
		`{"answers":[{"option_index":0,"option_count":2},{"option_index":-1,"option_count":2,"text":"  "}]}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	if keys := mock.SentKeysCopy(); len(keys) != 0 {
		t.Errorf("no keys should be sent for a rejected payload, got %q", keys)
	}
}

func TestQuestionRespond_MultiSelectRejected(t *testing.T) {
	shrinkQuestionDelays(t)
	url, id, mock := newQuestionTestSession(t)

	resp := postQuestionRespond(t, url, id,
		`{"answers":[{"option_index":0,"option_count":2,"multi_select":true},{"option_index":1,"option_count":2}]}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
	if keys := mock.SentKeysCopy(); len(keys) != 0 {
		t.Errorf("no keys should be sent for a rejected payload, got %q", keys)
	}
}

func TestQuestionRespond_OtherTextWithControlCharsRejected(t *testing.T) {
	shrinkQuestionDelays(t)
	url, id, mock := newQuestionTestSession(t)

	for _, body := range []string{
		`{"answers":[{"option_index":0,"option_count":2},{"option_index":-1,"option_count":2,"text":"a\rb"}]}`,
		`{"answers":[{"option_index":0,"option_count":2},{"option_index":-1,"option_count":2,"text":"a\nb"}]}`,
		`{"answers":[{"option_index":-1,"option_count":2,"text":"x\u001b[Ay"}]}`,
		`{"option_index":-1,"option_count":2,"text":"x\ry"}`,
	} {
		resp := postQuestionRespond(t, url, id, body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, resp.StatusCode)
		}
	}
	if keys := mock.SentKeysCopy(); len(keys) != 0 {
		t.Errorf("no keys should be sent for a rejected payload, got %q", keys)
	}
}

func TestQuestionRespond_MultiQuestionSendErrorStops(t *testing.T) {
	shrinkQuestionDelays(t)
	url, id, mock := newQuestionTestSession(t)
	calls := 0
	mock.OnSendKeys = func(_, _ string) error {
		calls++
		if calls == 3 {
			return errors.New("pty closed")
		}
		return nil
	}

	resp := postQuestionRespond(t, url, id,
		`{"answers":[{"option_index":1,"option_count":3},{"option_index":0,"option_count":2},{"option_index":0,"option_count":2}]}`)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", resp.StatusCode)
	}
	// Q1's DOWN ENTER went through; the failing third key aborts the rest.
	want := []string{keyDown, keyEnter}
	if got := mock.SentKeysCopy(); !reflect.DeepEqual(got, want) {
		t.Errorf("keys = %q, want %q", got, want)
	}
}
