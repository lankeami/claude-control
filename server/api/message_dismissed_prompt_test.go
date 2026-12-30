package api

import (
	"context"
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
		name         string
		state        string
		seed         func(e *questionTestEnv)
		cleared      func(e *questionTestEnv) bool
		wantQCleared bool // a question_cleared SSE event settles the card
		wantPCleared bool // a permission_cleared SSE event drops the Allow/Deny card
	}{
		{"question pending", "waiting", seedQuestion, questionGone, true, false},
		{"permission pending", "input_needed", seedPermission, permissionGone, false, true},
		{"question and permission pending", "input_needed", func(e *questionTestEnv) {
			seedQuestion(e)
			seedPermission(e)
		}, func(e *questionTestEnv) bool { return questionGone(e) && permissionGone(e) }, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newInteractiveSendEnv(t, tc.state, true)
			tc.seed(e)
			events := e.mock.GetBroadcaster(e.id).Subscribe()
			order := e.recordEscPromptOrder()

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
			evs := drainEvents(events)
			if !sawHarnessEvent(evs, dismissedPromptCause) {
				t.Errorf("no harness_interrupt SSE event with cause %q", dismissedPromptCause)
			}
			if got := sawEventType(evs, "question_cleared"); got != tc.wantQCleared {
				t.Errorf("question_cleared event seen = %v, want %v", got, tc.wantQCleared)
			}
			if got := sawEventType(evs, "permission_cleared"); got != tc.wantPCleared {
				t.Errorf("permission_cleared event seen = %v, want %v", got, tc.wantPCleared)
			}
			if got := order.wait(t, 2); len(got) != 2 || got[0] != "esc" || got[1] != "prompt" {
				t.Errorf("call order = %v, want [esc prompt]: the labeling ESC must precede the prompt", got)
			}
			if !tc.cleared(e) {
				t.Error("pending dialog state still set after the controller dismissed it")
			}
		})
	}
}

func seedQuestion(e *questionTestEnv) {
	e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: "toolu_q", Questions: []PendingQuestionItem{storedQuestion(2, false)}, CreatedAt: time.Now()})
}

func seedPermission(e *questionTestEnv) {
	e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1), CreatedAt: time.Now()})
}

func questionGone(e *questionTestEnv) bool   { return e.s.pendingQuestions.Get(e.id) == nil }
func permissionGone(e *questionTestEnv) bool { return e.s.permissions.Get(e.id) == nil }

// TestWebMessageKeepsSupersedingQuestion: if a newer question replaces the
// one the dismissal captured while its ESC is in flight, the newer question
// must survive and no question_cleared event may settle its card (#420
// review round 2).
func TestWebMessageKeepsSupersedingQuestion(t *testing.T) {
	e := newInteractiveSendEnv(t, "waiting", true)
	seedQuestion(e)
	newer := &PendingQuestion{ToolUseID: "toolu_q2", Questions: []PendingQuestionItem{storedQuestion(2, false)}, CreatedAt: time.Now()}
	e.mock.OnInterruptInteractiveWithCause = func(string, managed.HarnessCause) error {
		e.s.pendingQuestions.Set(e.id, newer)
		return nil
	}
	events := e.mock.GetBroadcaster(e.id).Subscribe()

	e.send(t, "hello")

	if got := e.s.pendingQuestions.Get(e.id); got != newer {
		t.Errorf("pending question = %v, want the superseding toolu_q2 kept", got)
	}
	if sawEventType(drainEvents(events), "question_cleared") {
		t.Error("question_cleared sent although the dismissed question was superseded")
	}
}

// TestWebMessageKeepsSupersedingPermission: if a newer permission request
// replaces the one the dismissal captured while its ESC is in flight, the
// newer request must survive, receive nothing on its ResponseCh, and no
// permission_cleared event may drop its card (#420 review).
func TestWebMessageKeepsSupersedingPermission(t *testing.T) {
	e := newInteractiveSendEnv(t, "input_needed", true)
	older := &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1), CreatedAt: time.Now()}
	e.s.permissions.Set(e.id, older)
	newer := &PendingPermission{ToolName: "Edit", ResponseCh: make(chan PermissionReply, 1), CreatedAt: time.Now()}
	e.mock.OnInterruptInteractiveWithCause = func(string, managed.HarnessCause) error {
		e.s.permissions.Set(e.id, newer)
		return nil
	}
	events := e.mock.GetBroadcaster(e.id).Subscribe()

	e.send(t, "hello")

	if got := e.s.permissions.Get(e.id); got != newer {
		t.Errorf("pending permission = %v, want the superseding request kept", got)
	}
	select {
	case v := <-newer.ResponseCh:
		t.Errorf("superseding request received %+v", v)
	default:
	}
	if sawEventType(drainEvents(events), "permission_cleared") {
		t.Error("permission_cleared sent although the dismissed request was superseded")
	}
}

func drainEvents(events chan string) []string {
	var out []string
	for {
		select {
		case raw := <-events:
			out = append(out, raw)
		default:
			return out
		}
	}
}

func sawHarnessEvent(events []string, cause managed.HarnessCause) bool {
	for _, raw := range events {
		var ev struct{ Type, Cause string }
		if json.Unmarshal([]byte(raw), &ev) == nil && ev.Type == "harness_interrupt" && ev.Cause == string(cause) {
			return true
		}
	}
	return false
}

func sawEventType(events []string, typ string) bool {
	for _, raw := range events {
		var ev struct{ Type string }
		if json.Unmarshal([]byte(raw), &ev) == nil && ev.Type == typ {
			return true
		}
	}
	return false
}

// callOrder records the labeling ESC and SendPrompt calls in order.
type callOrder struct {
	mu    sync.Mutex
	calls []string
}

func (e *questionTestEnv) recordEscPromptOrder() *callOrder {
	o := &callOrder{}
	add := func(c string) { o.mu.Lock(); o.calls = append(o.calls, c); o.mu.Unlock() }
	e.mock.OnInterruptInteractiveWithCause = func(string, managed.HarnessCause) error { add("esc"); return nil }
	e.mock.OnSendPrompt = func(string, string) error { add("prompt"); return nil }
	return o
}

// wait returns the recorded calls once n have arrived (or after 2s).
func (o *callOrder) wait(t *testing.T, n int) []string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		o.mu.Lock()
		got := append([]string{}, o.calls...)
		o.mu.Unlock()
		if len(got) >= n || time.Now().After(deadline) {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitForPrompt reports whether SendPrompt received msg within 2s.
func (e *questionTestEnv) waitForPrompt(msg string) bool {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range e.mock.SentPromptsCopy() {
			if p == msg {
				return true
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// TestWebMessageWhenDismissInterruptFailsStillSends: if the labeling ESC
// fails, no harness cause is recorded, the user's message is still persisted
// and sent, and the pending question/permission is left untouched: nothing
// was dismissed, so no entry is cleared, no value is sent on the
// permission's ResponseCh and no *_cleared event goes out.
func TestWebMessageWhenDismissInterruptFailsStillSends(t *testing.T) {
	cases := []struct {
		name         string
		seedQ, seedP bool
	}{
		{"question pending", true, false},
		{"permission pending", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newInteractiveSendEnv(t, "waiting", true)
			if tc.seedQ {
				seedQuestion(e)
			}
			var perm *PendingPermission
			if tc.seedP {
				perm = &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1), CreatedAt: time.Now()}
				e.s.permissions.Set(e.id, perm)
			}
			e.mock.OnInterruptInteractiveWithCause = func(string, managed.HarnessCause) error {
				return errors.New("pty write failed")
			}
			events := e.mock.GetBroadcaster(e.id).Subscribe()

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
			if !e.waitForPrompt("hello") {
				t.Errorf("prompt never reached SendPrompt (sent=%q)", e.mock.SentPromptsCopy())
			}
			if tc.seedQ {
				if q := e.s.pendingQuestions.Get(e.id); q == nil || q.ToolUseID != "toolu_q" {
					t.Errorf("pending question = %v, want toolu_q left in place", q)
				}
			}
			if tc.seedP {
				if e.s.permissions.Get(e.id) != perm {
					t.Error("pending permission changed although the ESC failed")
				}
				select {
				case v := <-perm.ResponseCh:
					t.Errorf("permission answered with %+v although the ESC failed", v)
				default:
				}
			}
			evs := drainEvents(events)
			if sawEventType(evs, "question_cleared") || sawEventType(evs, "permission_cleared") {
				t.Error("a *_cleared event was sent although the ESC failed")
			}
		})
	}
}

// TestWebMessageWithNoRunningProcessRecordsNoHarnessCause: with no live
// process there is no dialog to dismiss, so a stale pending entry must not
// produce an ESC or a harness cause.
func TestWebMessageWithNoRunningProcessRecordsNoHarnessCause(t *testing.T) {
	e := newInteractiveSendEnv(t, "idle", false)
	e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: "toolu_q", Questions: []PendingQuestionItem{storedQuestion(2, false)}, CreatedAt: time.Now()})
	perm := &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1), CreatedAt: time.Now()}
	e.s.permissions.Set(e.id, perm)

	rec := e.send(t, "hello")

	if c := e.mock.InterruptCausesCopy(); len(c) != 0 {
		t.Fatalf("harness causes = %v, want none", c)
	}
	if !strings.Contains(rec.Body.String(), "started") {
		t.Errorf("response = %q, want started", rec.Body.String())
	}
	if _, userIdx := e.messageIndexes(t); userIdx == -1 {
		t.Error("user message row not persisted")
	}
	// Nothing was dismissed, so the pending entries are left untouched.
	if q := e.s.pendingQuestions.Get(e.id); q == nil || q.ToolUseID != "toolu_q" {
		t.Errorf("pending question = %v, want toolu_q left in place", q)
	}
	if e.s.permissions.Get(e.id) != perm {
		t.Error("pending permission changed although nothing was dismissed")
	}
	select {
	case d := <-perm.ResponseCh:
		t.Errorf("permission answered with %+v although nothing was dismissed", d)
	default:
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
	// The delivery resolved the question first, so the message had nothing
	// to dismiss: no labeled interrupt and no harness_interrupt row.
	if c := e.mock.InterruptCausesCopy(); len(c) != 0 {
		t.Errorf("harness causes = %v, want none: the question was answered before the message", c)
	}
	if got := e.harnessCauses(t); len(got) != 0 {
		t.Errorf("harness_interrupt rows = %v, want none", got)
	}
}

// startPermissionLongPoll runs handlePermissionRequest like the hook-signal
// relay does and waits until its request is pending. The returned channel
// receives the hook's response.
func (e *questionTestEnv) startPermissionLongPoll(t *testing.T) (*PendingPermission, <-chan *httptest.ResponseRecorder) {
	t.Helper()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest("POST", "/api/sessions/"+e.id+"/permission-request", strings.NewReader(`{"tool_name":"Bash","description":"run ls","input":{"command":"ls"}}`))
		req.SetPathValue("id", e.id)
		rec := httptest.NewRecorder()
		e.s.handlePermissionRequest(rec, req)
		done <- rec
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if p := e.s.permissions.Get(e.id); p != nil {
			return p, done
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("permission request never became pending")
	return nil, nil
}

func (e *questionTestEnv) harnessCauses(t *testing.T) []string {
	t.Helper()
	msgs, err := e.s.store.ListMessages(e.id)
	if err != nil {
		t.Fatal(err)
	}
	var causes []string
	for _, m := range msgs {
		if m.Role != "harness_interrupt" {
			continue
		}
		var c map[string]string
		_ = json.Unmarshal([]byte(m.Content), &c)
		causes = append(causes, c["cause"])
	}
	return causes
}

// TestWebMessageDuringRelayedPermissionEndsLongPoll: dismissing a relayed
// permission dialog must also answer the hook's waiting long-poll, promptly
// and as a harness deny labeled message_dismissed_prompt. Left orphaned it
// would time out minutes later with a spurious permission_timeout notice
// (#420 review round 1).
func TestWebMessageDuringRelayedPermissionEndsLongPoll(t *testing.T) {
	orig := permissionTimeout
	permissionTimeout = 3 * time.Second
	t.Cleanup(func() { permissionTimeout = orig })
	e := newInteractiveSendEnv(t, "waiting", true)
	_, done := e.startPermissionLongPoll(t)

	e.send(t, "never mind, do this instead")

	var rec *httptest.ResponseRecorder
	select {
	case rec = <-done:
	case <-time.After(time.Second):
		t.Fatal("permission long-poll still waiting after the dialog was dismissed")
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("hook response %q: %v", rec.Body.String(), err)
	}
	if body["decision"] != "deny" || body["source"] != "harness" || body["reason"] != string(dismissedPromptCause) {
		t.Errorf("hook response = %v, want harness deny with reason %s", body, dismissedPromptCause)
	}
	if got := e.harnessCauses(t); len(got) != 1 || got[0] != string(dismissedPromptCause) {
		t.Errorf("harness_interrupt causes = %v, want only [%s]", got, dismissedPromptCause)
	}
	if e.s.permissions.Get(e.id) != nil {
		t.Error("permission still pending after dismissal")
	}
}

// TestPermissionLongPollTimeoutKeepsNewerRequest: a stale long-poll that
// times out must not clear a newer pending request for the same session.
func TestPermissionLongPollTimeoutKeepsNewerRequest(t *testing.T) {
	orig := permissionTimeout
	permissionTimeout = 100 * time.Millisecond
	t.Cleanup(func() { permissionTimeout = orig })
	e := newInteractiveSendEnv(t, "waiting", true)
	_, done := e.startPermissionLongPoll(t)
	newer := &PendingPermission{ToolName: "Edit", ResponseCh: make(chan PermissionReply, 1), CreatedAt: time.Now()}
	e.s.permissions.Set(e.id, newer)

	var rec *httptest.ResponseRecorder
	select {
	case rec = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stale long-poll did not time out")
	}
	if got := e.s.permissions.Get(e.id); got != newer {
		t.Errorf("pending permission = %v, want the newer request kept", got)
	}
	// Superseded, not timed out: empty body (the hook stays silent), no
	// harness notice, and the newer request's input_needed state is kept.
	if rec.Body.Len() != 0 {
		t.Errorf("stale long-poll body = %q, want empty", rec.Body.String())
	}
	if c := e.mock.InterruptCausesCopy(); len(c) != 0 {
		t.Errorf("harness causes = %v, want none", c)
	}
	if got := e.harnessCauses(t); len(got) != 0 {
		t.Errorf("harness_interrupt rows = %v, want none", got)
	}
	sess, err := e.s.store.GetSession(e.id)
	if err != nil || sess == nil {
		t.Fatalf("session: %v", err)
	}
	if sess.ActivityState != "input_needed" {
		t.Errorf("activity_state = %q, want input_needed kept for the newer request", sess.ActivityState)
	}
}

// TestPermissionRespondAfterDismissReturnsPromptly: a web Allow/Deny that
// lands after the controller dismissed the request must not block on the
// request's channel; it gets 404 and the long-poll keeps the dismissal
// (#420 review round 2).
func TestPermissionRespondAfterDismissReturnsPromptly(t *testing.T) {
	orig := permissionTimeout
	permissionTimeout = 3 * time.Second
	t.Cleanup(func() { permissionTimeout = orig })
	e := newInteractiveSendEnv(t, "waiting", true)
	p, done := e.startPermissionLongPoll(t)
	if !e.s.permissions.Dismiss(e.id, p) {
		t.Fatal("Dismiss returned false for the pending request")
	}

	responded := make(chan int, 1)
	go func() {
		req := httptest.NewRequest("POST", "/api/sessions/"+e.id+"/permission-respond", strings.NewReader(`{"decision":"allow"}`))
		req.SetPathValue("id", e.id)
		rec := httptest.NewRecorder()
		e.s.handlePermissionRespond(rec, req)
		responded <- rec.Code
	}()
	select {
	case code := <-responded:
		if code != http.StatusNotFound {
			t.Errorf("respond status = %d, want 404 after dismissal", code)
		}
	case <-time.After(time.Second):
		t.Fatal("permission-respond blocked after the request was dismissed")
	}

	select {
	case rec := <-done:
		var body map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body["source"] != "harness" || body["reason"] != string(dismissedPromptCause) {
			t.Errorf("hook response = %v, want the harness dismissal, not the late allow", body)
		}
	case <-time.After(time.Second):
		t.Fatal("long-poll did not end after dismissal")
	}
}

// TestPermissionRespondDismissRace: a concurrent Respond and Dismiss never
// block, exactly one of them wins, and the long-poll answers with the
// winner's value.
func TestPermissionRespondDismissRace(t *testing.T) {
	for i := 0; i < 50; i++ {
		pm := NewPermissionManager()
		p := &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1)}
		pm.Set("s1", p)
		var wg sync.WaitGroup
		var responded, dismissed bool
		wg.Add(2)
		go func() { defer wg.Done(); responded = pm.Respond("s1", "allow") }()
		go func() { defer wg.Done(); dismissed = pm.Dismiss("s1", p) }()
		finished := make(chan struct{})
		go func() { wg.Wait(); close(finished) }()
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Fatal("Respond/Dismiss blocked")
		}
		if responded == dismissed {
			t.Fatalf("responded=%v dismissed=%v, want exactly one winner", responded, dismissed)
		}
		want := PermissionReply{Decision: "allow"}
		if dismissed {
			want = PermissionReply{Dismissed: true}
		}
		select {
		case got := <-p.ResponseCh:
			if got != want {
				t.Fatalf("ResponseCh value = %+v, want %+v", got, want)
			}
		default:
			t.Fatal("winner sent nothing on ResponseCh")
		}
	}
}

// TestPermissionDecisionMatchingDismissMarkerStaysUser: a dismissal must be
// explicit in the value sent on ResponseCh, not an in-band string marker. A
// user decision whose text equals the old "\x00"+cause marker must still be
// answered as a user decision, never as a harness dismissal (#420 review).
func TestPermissionDecisionMatchingDismissMarkerStaysUser(t *testing.T) {
	orig := permissionTimeout
	permissionTimeout = 3 * time.Second
	t.Cleanup(func() { permissionTimeout = orig })
	e := newInteractiveSendEnv(t, "waiting", true)
	_, done := e.startPermissionLongPoll(t)

	marker := "\x00" + string(dismissedPromptCause)
	if !e.s.permissions.Respond(e.id, marker) {
		t.Fatal("Respond returned false for the pending request")
	}

	select {
	case rec := <-done:
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("hook response %q: %v", rec.Body.String(), err)
		}
		if body["source"] != "user" || body["decision"] != marker {
			t.Errorf("hook response = %v, want the user decision passed through, not a harness dismissal", body)
		}
	case <-time.After(time.Second):
		t.Fatal("long-poll did not end after Respond")
	}
}

// TestPermissionLongPollAnsweredAtDeadline: when the timeout fires but
// Respond or Dismiss already removed the entry, DeleteIf fails and the
// long-poll must answer with the remover's value: no permission_timeout
// notice and no activity-state change (#420 review). onPermissionTimeout
// runs inside the timeout branch, so the race is deterministic.
func TestPermissionLongPollAnsweredAtDeadline(t *testing.T) {
	cases := []struct {
		name       string
		remove     func(e *questionTestEnv, p *PendingPermission)
		wantBody   map[string]string
		wantCauses []string
	}{
		{"responded", func(e *questionTestEnv, _ *PendingPermission) {
			if !e.s.permissions.Respond(e.id, "allow") {
				t.Error("Respond returned false at the deadline")
			}
		}, map[string]string{"decision": "allow", "source": "user"}, nil},
		{"dismissed", func(e *questionTestEnv, p *PendingPermission) {
			if !e.s.permissions.Dismiss(e.id, p) {
				t.Error("Dismiss returned false at the deadline")
			}
		}, map[string]string{"decision": "deny", "source": "harness", "reason": string(dismissedPromptCause)}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			origTimeout, origHook := permissionTimeout, onPermissionTimeout
			permissionTimeout = 20 * time.Millisecond
			t.Cleanup(func() { permissionTimeout, onPermissionTimeout = origTimeout, origHook })
			e := newInteractiveSendEnv(t, "waiting", true)
			fired := make(chan struct{}, 1)
			onPermissionTimeout = func(sessionID string) {
				tc.remove(e, e.s.permissions.Get(sessionID))
				fired <- struct{}{}
			}
			_, done := e.startPermissionLongPoll(t)

			var rec *httptest.ResponseRecorder
			select {
			case rec = <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("long-poll did not end at the deadline")
			}
			select {
			case <-fired:
			default:
				t.Fatal("timeout branch never ran")
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("hook response %q: %v", rec.Body.String(), err)
			}
			for k, v := range tc.wantBody {
				if body[k] != v {
					t.Errorf("hook response = %v, want %v", body, tc.wantBody)
					break
				}
			}
			if got := e.harnessCauses(t); len(got) != len(tc.wantCauses) {
				t.Errorf("harness_interrupt causes = %v, want none (no permission_timeout notice)", got)
			}
			sess, err := e.s.store.GetSession(e.id)
			if err != nil || sess == nil {
				t.Fatalf("session: %v", err)
			}
			if sess.ActivityState != "input_needed" {
				t.Errorf("activity_state = %q, want input_needed left as is by the timeout branch", sess.ActivityState)
			}
		})
	}
}

// TestPermissionLongPollDisconnectKeepsNewerRequest: a stale long-poll whose
// client disconnects must not clear a newer pending request for the same
// session (#420 review).
func TestPermissionLongPollDisconnectKeepsNewerRequest(t *testing.T) {
	orig := permissionTimeout
	permissionTimeout = 3 * time.Second
	t.Cleanup(func() { permissionTimeout = orig })
	e := newInteractiveSendEnv(t, "waiting", true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		req := httptest.NewRequest("POST", "/api/sessions/"+e.id+"/permission-request", strings.NewReader(`{"tool_name":"Bash","description":"run ls","input":{"command":"ls"}}`)).WithContext(ctx)
		req.SetPathValue("id", e.id)
		e.s.handlePermissionRequest(httptest.NewRecorder(), req)
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for e.s.permissions.Get(e.id) == nil {
		if time.Now().After(deadline) {
			t.Fatal("permission request never became pending")
		}
		time.Sleep(5 * time.Millisecond)
	}
	newer := &PendingPermission{ToolName: "Edit", ResponseCh: make(chan PermissionReply, 1), CreatedAt: time.Now()}
	e.s.permissions.Set(e.id, newer)

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("long-poll did not end after the client disconnected")
	}
	if got := e.s.permissions.Get(e.id); got != newer {
		t.Errorf("pending permission = %v, want the newer request kept", got)
	}
	select {
	case v := <-newer.ResponseCh:
		t.Errorf("newer request received %+v from the stale long-poll", v)
	default:
	}
}
