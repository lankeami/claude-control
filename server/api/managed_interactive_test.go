package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
	"github.com/jaychinthrajah/claude-controller/server/managed"
)

func setupInteractiveTestServer(t *testing.T) (*httptest.Server, *db.Store, *MockManager) {
	t.Helper()
	ts, store, mock, _ := setupInteractiveTestServerS(t)
	return ts, store, mock
}

// setupInteractiveTestServerS is setupInteractiveTestServer that also returns
// the Server, so a test can wait on its turn state instead of sleeping.
func setupInteractiveTestServerS(t *testing.T) (*httptest.Server, *db.Store, *MockManager, *Server) {
	t.Helper()
	ts, store, mock, srv := setupMockTestServerS(t)
	mock.ConfigValue = managed.Config{Mode: "interactive", BinaryPath: "/usr/local/bin/claude-controller", ServerPort: 8080}
	return ts, store, mock, srv
}

func waitForTranscriptFn(t *testing.T, mock *MockManager, sessionID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mock.mu.Lock()
		fn := mock.TranscriptLineFns[sessionID]
		mock.mu.Unlock()
		if fn != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("transcript callback never registered (EnsureInteractive not called?)")
}

func assistantTranscriptLine(text string, in, out int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-06-12T00:00:00Z","message":{"role":"assistant","content":[{"type":"text","text":%q}],"stop_reason":"end_turn","usage":{"input_tokens":%d,"output_tokens":%d}}}`, text, in, out)
}

// assistantTranscriptLineWithID mimics real transcripts, where one API
// response is split into multiple JSONL entries (one per content block) that
// all share the same message ID and repeat the same usage stats.
func assistantTranscriptLineWithID(msgID, text string, in, out int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-06-12T00:00:00Z","message":{"id":%q,"role":"assistant","content":[{"type":"text","text":%q}],"stop_reason":"end_turn","usage":{"input_tokens":%d,"output_tokens":%d}}}`, msgID, text, in, out)
}

func TestInteractiveTurnTouchesActivityWhileWaiting(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-touch", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "long task")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// While the turn is in flight (no Stop hook yet), the orchestrator must
	// periodically touch the interactive process so the idle reaper doesn't
	// kill it mid-turn.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mock.TouchInteractiveCount() > 0 {
			mock.SignalStop(sess.ID)
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	mock.SignalStop(sess.ID)
	t.Fatal("TouchInteractive never called during in-flight turn")
}

func TestInteractiveTurnCompletesOnStopHook(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-basic", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "do something")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	waitForTranscriptFn(t, mock, sess.ID)
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLine("working on it", 100, 50))

	// Wait for the prompt to be typed before signaling stop
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	prompts := mock.SentPromptsCopy()
	if len(prompts) != 1 || prompts[0] != "do something" {
		t.Fatalf("prompts = %v", prompts)
	}

	mock.SignalStop(sess.ID)

	var sawResult, sawDone bool
	timeout := time.After(3 * time.Second)
	for !sawDone {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "result" {
				sawResult = true
				if obj["subtype"] != "success" {
					t.Errorf("result subtype = %v", obj["subtype"])
				}
			}
			if obj["type"] == "done" {
				sawDone = true
			}
		case <-timeout:
			t.Fatal("never saw done event")
		}
	}
	if !sawResult {
		t.Error("no result event before done")
	}

	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)

	msgs, _ := store.ListMessages(sess.ID)
	var sawAssistant bool
	for _, m := range msgs {
		if m.Role == "assistant" && strings.Contains(m.Content, "working on it") {
			sawAssistant = true
		}
	}
	if !sawAssistant {
		t.Error("assistant transcript text not persisted")
	}
}

func TestInteractiveMaxTurnsInterruptsAndAutoContinues(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	// max_turns = 2; max_continuations defaults to 5 so auto-continue is allowed
	sess, err := store.CreateManagedSession("/tmp/int-maxturns", `["Bash"]`, 2, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "long task")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLine("step 1", 10, 10))
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLine("step 2", 10, 10))

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && mock.InterruptInteractiveCount() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if mock.InterruptInteractiveCount() != 1 {
		t.Fatalf("InterruptInteractive calls = %d, want 1", mock.InterruptInteractiveCount())
	}
	if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
		t.Fatalf("harness interrupt causes = %v, want [%s]", c, managed.CauseTurnLimit)
	}

	// No Stop hook arrives (interrupt) — the ESC fallback timer should end
	// the turn, then auto-continue should type the continuation prompt.
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	prompts := mock.SentPromptsCopy()
	if len(prompts) < 2 || !strings.Contains(prompts[1], "Continue where you left off") {
		t.Fatalf("prompts = %v", prompts)
	}

	var sawAutoContinuing, sawMaxTurnsResult bool
	timeout := time.After(2 * time.Second)
drain:
	for {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "auto_continuing" {
				sawAutoContinuing = true
				break drain
			}
			if obj["type"] == "result" && obj["subtype"] == "error_max_turns" {
				sawMaxTurnsResult = true
			}
		case <-timeout:
			break drain
		}
	}
	if !sawMaxTurnsResult {
		t.Error("no error_max_turns result event")
	}
	if !sawAutoContinuing {
		t.Error("no auto_continuing event")
	}
}

// TestInteractiveTurnCountDedupesByMessageID: real transcripts split one API
// response into multiple entries sharing a message ID. Only unique message
// IDs may count toward max_turns — duplicate entries must not trigger the
// ESC interrupt early.
func TestInteractiveTurnCountDedupesByMessageID(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-dedupe", `["Bash"]`, 2, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "long task")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)
	// Three entries, all the same API response — must count as ONE turn.
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("msg_1", "text block", 10, 10))
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("msg_1", "tool block", 10, 10))
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("msg_1", "another block", 10, 10))

	time.Sleep(300 * time.Millisecond)
	if n := mock.InterruptInteractiveCount(); n != 0 {
		t.Fatalf("InterruptInteractive calls = %d after duplicate entries, want 0", n)
	}

	// A second unique message ID reaches max_turns=2 — now interrupt.
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("msg_2", "step 2", 10, 10))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && mock.InterruptInteractiveCount() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if n := mock.InterruptInteractiveCount(); n != 1 {
		t.Fatalf("InterruptInteractive calls = %d, want 1", n)
	}
	mock.SignalStop(sess.ID)
}

// TestInteractiveUsageCountedOncePerMessage: duplicate entries repeat the
// same usage stats; tokens must be summed once per message ID.
func TestInteractiveUsageCountedOncePerMessage(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-usage", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "count my tokens")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("msg_1", "text", 100, 50))
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("msg_1", "tool", 100, 50))
	time.Sleep(100 * time.Millisecond)
	mock.SignalStop(sess.ID)

	timeout := time.After(3 * time.Second)
	for {
		select {
		case msg := <-ch:
			var obj struct {
				Type  string `json:"type"`
				Usage struct {
					InputTokens  int `json:"input_tokens"`
					OutputTokens int `json:"output_tokens"`
				} `json:"usage"`
			}
			json.Unmarshal([]byte(msg), &obj)
			if obj.Type == "result" {
				if obj.Usage.InputTokens != 100 || obj.Usage.OutputTokens != 50 {
					t.Fatalf("usage = %d/%d, want 100/50 (duplicate entries double-counted)",
						obj.Usage.InputTokens, obj.Usage.OutputTokens)
				}
				return
			}
		case <-timeout:
			t.Fatal("never saw result event")
		}
	}
}

// TestInteractiveBudgetExceededWarnsOnceWithoutPausing: interactive sessions
// bill the subscription — the cost figure is an estimate. Crossing the cap
// must warn exactly once and never block the session or auto-continue.
func TestInteractiveBudgetExceededWarnsOnceWithoutPausing(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-budget", `["Bash"]`, 50, 0.01, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Pre-existing spend over the $0.01 budget
	store.CreateMessage(sess.ID, "cost", "0.50", 0.50)

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	runTurn := func(text string, promptCount int) {
		t.Helper()
		resp, err := sendMessage(ts, sess.ID, text)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		waitForTranscriptFn(t, mock, sess.ID)
		// Wait for the prompt to be typed so the orchestrator is past its
		// stale-stop drain before we signal.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) < promptCount {
			time.Sleep(10 * time.Millisecond)
		}
		mock.SignalStop(sess.ID)
		timeout := time.After(3 * time.Second)
		for {
			select {
			case msg := <-ch:
				if strings.Contains(msg, `"done"`) {
					return
				}
			case <-timeout:
				t.Fatal("turn never finished")
			}
		}
	}

	runTurn("first turn over budget", 1)
	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)
	runTurn("second turn over budget", 2)
	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)

	msgs, _ := store.ListMessages(sess.ID)
	var warnings, paused int
	for _, m := range msgs {
		if m.Role == "system" && strings.Contains(m.Content, "udget") {
			warnings++
			if strings.Contains(m.Content, "paused") {
				paused++
			}
		}
	}
	if warnings != 1 {
		t.Errorf("budget warnings = %d, want exactly 1", warnings)
	}
	if paused != 0 {
		t.Errorf("found %d 'paused' budget messages — budget must not pause sessions", paused)
	}
}

func userEchoTranscriptLine(text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-06-12T00:00:01Z","message":{"role":"user","content":%q}}`, text)
}

func TestInteractivePromptRetriesEnterWhenNotEchoed(t *testing.T) {
	old := promptEchoTimeout
	promptEchoTimeout = 100 * time.Millisecond
	defer func() { promptEchoTimeout = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-echo-retry", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "do something")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	// No user-echo transcript entry ever arrives — the orchestrator must
	// re-send Enter (the prompt text is already in the input box).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentKeysCopy()) < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	keys := mock.SentKeysCopy()
	if len(keys) < 2 {
		t.Fatalf("expected at least 2 Enter retries, got keys %q", keys)
	}
	for _, k := range keys {
		if k != "\r" {
			t.Fatalf("unexpected key %q (want \\r)", k)
		}
	}

	// After retries are exhausted, a visible warning must be persisted.
	deadline = time.Now().Add(2 * time.Second)
	var warned bool
	for time.Now().Before(deadline) && !warned {
		msgs, _ := store.ListMessages(sess.ID)
		for _, m := range msgs {
			if m.Role == "system" && strings.Contains(m.Content, "not confirmed") {
				warned = true
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !warned {
		t.Error("no system warning persisted after Enter retries exhausted")
	}

	mock.SignalStop(sess.ID)
	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)
}

func TestInteractiveNoEnterRetryWhenPromptEchoed(t *testing.T) {
	old := promptEchoTimeout
	promptEchoTimeout = 150 * time.Millisecond
	defer func() { promptEchoTimeout = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-echo-ok", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "do something")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	// The prompt echo arrives promptly — no Enter retries expected.
	mock.EmitTranscriptLine(sess.ID, userEchoTranscriptLine("do something"))
	time.Sleep(500 * time.Millisecond)
	if keys := mock.SentKeysCopy(); len(keys) != 0 {
		t.Fatalf("unexpected Enter retries after prompt echo: %q", keys)
	}

	mock.SignalStop(sess.ID)
	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)
}

func TestInterruptRoutesToInteractive(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-interrupt", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)
	store.UpdateActivityState(sess.ID, "working")

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/interrupt", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if mock.InterruptInteractiveCount() != 1 {
		t.Fatalf("InterruptInteractive calls = %d", mock.InterruptInteractiveCount())
	}
	if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseStopButton {
		t.Fatalf("harness interrupt causes = %v, want [%s]", c, managed.CauseStopButton)
	}
}

func TestInteractiveBusySessionReturns409(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-busy", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)
	store.UpdateActivityState(sess.ID, "working")

	resp, err := sendMessage(ts, sess.ID, "another message")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
}

func TestInteractiveSessionIDConflictRotatesAndRetries(t *testing.T) {
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	// Fake claude that always dies with the session-ID conflict error, logging
	// each spawn so the retry is observable.
	spawnLog := filepath.Join(dir, "spawns.log")
	script := filepath.Join(dir, "fake-claude.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\necho run >> "+spawnLog+"\necho 'Error: Session ID stale-claude-id is already in use.'\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}

	cfg := managed.Config{ClaudeBin: "/bin/bash", ClaudeArgs: []string{script}, Mode: "interactive", BinaryPath: "/usr/local/bin/claude-controller", ServerPort: 8080}
	mgr := managed.NewManager(cfg)
	router := NewRouter(store, "test-api-key", mgr, filepath.Join(dir, ".env"), nil, "test-server-id", nil, "default")
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)

	sess, err := store.CreateManagedSession(dir, `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateClaudeSessionID(sess.ID, "stale-claude-id"); err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "hello")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	pollActivityState(t, store, sess.ID, "idle", 8*time.Second)

	data, _ := os.ReadFile(spawnLog)
	if n := strings.Count(string(data), "run"); n != 2 {
		t.Fatalf("spawn count = %d, want 2 (rotate + one retry)", n)
	}
	updated, _ := store.GetSessionByID(sess.ID)
	if updated.ClaudeSessionID == "stale-claude-id" {
		t.Fatal("claude_session_id was not rotated after conflict")
	}
	msgs, _ := store.ListMessages(sess.ID)
	var sawConflictMsg bool
	for _, m := range msgs {
		if m.Role == "system" && strings.Contains(strings.ToLower(m.Content), "conflict") {
			sawConflictMsg = true
		}
	}
	if !sawConflictMsg {
		t.Error("no system message explaining the session-ID conflict")
	}
}

func TestIsCliNoiseMessage(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"No response requested.", true},
		{"No response requested", true},
		{"  No response requested.  ", true},
		{"\nNo response requested.\n", true},
		{"Hello, how can I help?", false},
		{"No response requested. But here's something.", false},
		{"", false},
	}
	for _, tt := range tests {
		got := isCliNoiseMessage(tt.input)
		if got != tt.want {
			t.Errorf("isCliNoiseMessage(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func askUserQuestionTranscriptLine(toolID, question string, options []string) string {
	opts := make([]map[string]string, len(options))
	for i, o := range options {
		opts[i] = map[string]string{"label": o, "description": "Option " + o}
	}
	input := map[string]any{
		"questions": []map[string]any{{
			"question":    question,
			"header":      "Choice",
			"options":     opts,
			"multiSelect": false,
		}},
	}
	inputJSON, _ := json.Marshal(input)
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-06-12T00:00:00Z","message":{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":"AskUserQuestion","input":%s}],"usage":{"input_tokens":100,"output_tokens":50}}}`, toolID, string(inputJSON))
}

func TestInteractiveAskUserQuestionUnblocksWaitForTurnEnd(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-question", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "do something")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)

	// Emit an AskUserQuestion in the transcript
	mock.EmitTranscriptLine(sess.ID, askUserQuestionTranscriptLine("toolu_test1", "Which approach?", []string{"A", "B"}))

	// The activity state should transition to "waiting" without user intervention.
	pollActivityState(t, store, sess.ID, "waiting", 3*time.Second)

	// A question_ready SSE event should be broadcast.
	var sawQuestionReady bool
	timeout := time.After(2 * time.Second)
drainQuestionReady:
	for {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "question_ready" {
				sawQuestionReady = true
				break drainQuestionReady
			}
		case <-timeout:
			break drainQuestionReady
		}
	}
	if !sawQuestionReady {
		t.Error("no question_ready SSE event broadcast")
	}

	// Simulate the user responding via the question-respond endpoint.
	respReq, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/question-respond",
		strings.NewReader(`{"tool_use_id":"toolu_test1","option_index":0,"option_count":2}`))
	respReq.Header.Set("Authorization", "Bearer test-api-key")
	respReq.Header.Set("Content-Type", "application/json")
	respResp, err := http.DefaultClient.Do(respReq)
	if err != nil {
		t.Fatal(err)
	}
	respResp.Body.Close()
	if respResp.StatusCode != http.StatusOK {
		t.Fatalf("question-respond status = %d", respResp.StatusCode)
	}

	// After responding, activity state should go back to "working".
	pollActivityState(t, store, sess.ID, "working", 3*time.Second)

	// Now signal Stop to end the turn normally.
	mock.SignalStop(sess.ID)

	// Should transition to "waiting" after the turn completes.
	pollActivityState(t, store, sess.ID, "waiting", 3*time.Second)

	// Verify a done event was broadcast.
	var sawDone bool
	timeout = time.After(2 * time.Second)
	for !sawDone {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "done" {
				sawDone = true
			}
		case <-timeout:
			t.Fatal("no done event after stop")
		}
	}
}

func TestInteractiveStopDuringAskUserQuestion(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-question-stop", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "do something")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)

	// Emit an AskUserQuestion
	mock.EmitTranscriptLine(sess.ID, askUserQuestionTranscriptLine("toolu_stop1", "Which?", []string{"X", "Y"}))

	// Wait for the question to be detected
	pollActivityState(t, store, sess.ID, "waiting", 3*time.Second)

	// Instead of responding, signal Stop (simulates user clicking Stop)
	mock.SignalStop(sess.ID)

	// Should transition to "waiting" (turn ended) and pending question cleared
	pollActivityState(t, store, sess.ID, "waiting", 3*time.Second)

	// Verify done event
	var sawDone bool
	timeout := time.After(3 * time.Second)
	for !sawDone {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "done" {
				sawDone = true
			}
		case <-timeout:
			t.Fatal("no done event after stop during question")
		}
	}
}

func TestInteractiveNoResponseRequestedSuppressed(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-noise", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "continue")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)

	// Emit the CLI noise message via transcript
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLine("No response requested.", 0, 0))
	// Then emit a real assistant message and stop
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLine("Here is the real response", 100, 50))
	mock.SignalStop(sess.ID)

	// Collect all broadcast messages
	var assistantTexts []string
	timeout := time.After(3 * time.Second)
	for {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "assistant" {
				if text := extractAssistantText(msg); text != "" {
					assistantTexts = append(assistantTexts, text)
				}
			}
			if obj["type"] == "done" {
				goto done
			}
		case <-timeout:
			t.Fatal("timed out waiting for done event")
		}
	}
done:

	// "No response requested." must NOT appear in broadcast messages
	for _, text := range assistantTexts {
		if isCliNoiseMessage(text) {
			t.Errorf("CLI noise message was broadcast: %q", text)
		}
	}
	// The real response must appear
	found := false
	for _, text := range assistantTexts {
		if strings.Contains(text, "real response") {
			found = true
		}
	}
	if !found {
		t.Error("real assistant message was not broadcast")
	}

	// Verify the noise message was not persisted to DB
	msgs, _ := store.ListMessages(sess.ID)
	for _, m := range msgs {
		if m.Role == "assistant" && isCliNoiseMessage(m.Content) {
			t.Errorf("CLI noise message was persisted to DB: %q", m.Content)
		}
	}
}

func TestConfirmPromptSubmissionSurfacesUnknownCommand(t *testing.T) {
	old := promptEchoTimeout
	promptEchoTimeout = 100 * time.Millisecond
	defer func() { promptEchoTimeout = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-unknown-cmd", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "/git-user-timeline u=x")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	// The CLI rejects the typo'd slash command: it emits a system transcript
	// entry and never starts a turn (no user echo, no Stop hook).
	mock.EmitTranscriptLine(sess.ID, `{"type":"system","subtype":"informational","content":"Unknown command: /git-user-timeline","level":"warning"}`)

	// The turn must finish cleanly without a Stop hook.
	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)

	msgs, err := store.ListMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	var specific, generic bool
	for _, m := range msgs {
		if m.Role != "system" {
			continue
		}
		if strings.Contains(m.Content, "/git-user-timeline") && strings.Contains(strings.ToLower(m.Content), "unknown command") {
			specific = true
		}
		if strings.Contains(m.Content, "not confirmed") {
			generic = true
		}
	}
	if !specific {
		t.Error("no system message naming the unknown command was persisted")
	}
	if generic {
		t.Error("generic 'not confirmed' warning fired instead of the specific unknown-command error")
	}
}

func TestInteractiveLocalSlashCommandCompletesWithoutStopHook(t *testing.T) {
	old := localCommandFallback
	localCommandFallback = 200 * time.Millisecond
	defer func() { localCommandFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-local-cmd", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "/reload-skills")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	waitForTranscriptFn(t, mock, sess.ID)

	// No transcript lines emitted, no Stop hook — the local command fallback
	// must end the turn without stalling.

	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)

	var sawDone bool
	timeout := time.After(2 * time.Second)
	for !sawDone {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "done" {
				sawDone = true
			}
		case <-timeout:
			t.Fatal("turn never completed — /reload-skills stalled")
		}
	}

	// No error messages should be persisted (unlike unknown commands).
	msgs, _ := store.ListMessages(sess.ID)
	for _, m := range msgs {
		if m.Role == "system" && strings.Contains(m.Content, "unknown command") {
			t.Errorf("unexpected unknown-command error: %s", m.Content)
		}
		if m.Role == "system" && strings.Contains(m.Content, "not confirmed") {
			t.Error("prompt confirmation warning fired for a local command")
		}
	}
}

func TestInteractiveLocalSlashCommandCompletesWhenEchoed(t *testing.T) {
	old := localCommandFallback
	localCommandFallback = 200 * time.Millisecond
	defer func() { localCommandFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-local-cmd-echo", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "/reload-skills")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)

	// The CLI echoes the command as a user entry (prompt confirmed) but
	// never starts a model turn — no assistant activity, no Stop hook.
	// Before the fix, this caused the session to hang because the echo
	// disabled the local command fallback.
	mock.EmitTranscriptLine(sess.ID, userEchoTranscriptLine("/reload-skills"))

	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)

	var sawDone bool
	timeout := time.After(2 * time.Second)
	for !sawDone {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "done" {
				sawDone = true
			}
		case <-timeout:
			t.Fatal("turn never completed — /reload-skills with echo stalled the session")
		}
	}
}

func TestInteractiveSlashCommandWithModelTurnUsesStopHook(t *testing.T) {
	old := localCommandFallback
	localCommandFallback = 200 * time.Millisecond
	defer func() { localCommandFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-skill-cmd", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "/some-skill do stuff")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)

	// The CLI started a model turn — user echo + assistant activity appear.
	mock.EmitTranscriptLine(sess.ID, userEchoTranscriptLine("some-skill do stuff"))
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLine("executing skill", 100, 50))

	// Wait for prompt to be typed, then signal Stop normally.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	mock.SignalStop(sess.ID)

	// The turn must complete via Stop hook (normal path), not the local
	// command fallback — verified by seeing a result event with cost.
	var sawResult bool
	timeout := time.After(3 * time.Second)
	for {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "result" {
				sawResult = true
			}
			if obj["type"] == "done" {
				if !sawResult {
					t.Error("done without result — local command fallback fired instead of Stop hook")
				}
				return
			}
		case <-timeout:
			t.Fatal("turn never completed")
		}
	}
}

func TestSupersedeCancelsOldTurn(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-supersede", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	// Send first message — starts goroutine 1 in waitForTurnEnd.
	resp, err := sendMessage(ts, sess.ID, "long running task")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForTranscriptFn(t, mock, sess.ID)

	// Emit transcript activity so goroutine 1 is in waitForTurnEnd (past
	// prompt confirmation).
	mock.EmitTranscriptLine(sess.ID, userEchoTranscriptLine("long running task"))
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLine("working on it", 100, 50))

	// Wait for the prompt to be typed.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}

	// Drain any events so far.
	drainBroadcasts(ch, 200*time.Millisecond)

	// Send second message — this must supersede goroutine 1.
	resp2, err := sendMessage(ts, sess.ID, "Status?")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()

	// Wait long enough for the supersede to propagate and the old goroutine
	// to exit. Do NOT send SignalStop — that would be consumed by the new
	// goroutine, not the old one (which is the point of the test).
	msgs := drainBroadcasts(ch, 500*time.Millisecond)

	// The superseded goroutine must NOT emit result or done. Any result/done
	// in this window would prove the old goroutine leaked events.
	for _, msg := range msgs {
		var obj map[string]any
		json.Unmarshal([]byte(msg), &obj)
		if obj["type"] == "result" {
			t.Error("superseded goroutine emitted 'result' — it should have exited silently")
		}
		if obj["type"] == "done" {
			t.Error("superseded goroutine emitted 'done' — it should have exited silently")
		}
	}
}

// TestInteractiveSafetyNetResetsStaleworkingOnPanic verifies that if the
// interactive goroutine panics, the deferred safety net catches the panic,
// sets activity_state to "idle", and emits a done event so the session
// doesn't get permanently stuck.
func TestInteractiveSafetyNetResetsStaleworkingOnPanic(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-safety", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	// Make SendPrompt panic — simulates an unexpected nil dereference or
	// similar bug inside the interactive goroutine.
	mock.OnSendPrompt = func(sessionID, text string) error {
		panic("simulated unexpected crash in SendPrompt")
	}

	resp, err := sendMessage(ts, sess.ID, "trigger panic")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	// Wait for the safety net to fire and emit done.
	timeout := time.After(3 * time.Second)
	var gotDone bool
	for !gotDone {
		select {
		case msg := <-ch:
			var obj map[string]any
			json.Unmarshal([]byte(msg), &obj)
			if obj["type"] == "done" {
				gotDone = true
			}
		case <-timeout:
			t.Fatal("never received done event after panic — safety net did not fire")
		}
	}

	// The safety net should have set state to "idle" (panic path).
	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ActivityState != "idle" {
		t.Fatalf("activity_state = %q, want %q after panic recovery", got.ActivityState, "idle")
	}
}

func drainBroadcasts(ch <-chan string, timeout time.Duration) []string {
	var msgs []string
	timer := time.After(timeout)
	for {
		select {
		case msg := <-ch:
			msgs = append(msgs, msg)
		case <-timer:
			return msgs
		}
	}
}

// createSkillDir creates a skill directory structure under cwd so that
// skillNamesForCWD finds it. Returns the skill name.
func createSkillDir(t *testing.T, cwd, skillName string) {
	t.Helper()
	skillDir := filepath.Join(cwd, ".claude", "skills", skillName)
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	content := fmt.Sprintf("---\nname: %s\n---\nBody", skillName)
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// TestInteractiveSkillEnforcementStructural verifies that when a session has
// enforcement mode "structural" and the user sends /skillname, the prompt is
// translated via CleanTranslation and a flag file is written.
func TestInteractiveSkillEnforcementStructural(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	cwd := t.TempDir()
	createSkillDir(t, cwd, "autoship")

	sess, err := store.CreateManagedSession(cwd, `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Set enforcement mode to structural (the default, but be explicit)
	if err := store.SetSkillEnforcementMode(sess.ID, "structural"); err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "/autoship #352")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	waitForTranscriptFn(t, mock, sess.ID)

	// Wait for the prompt to be typed
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}

	prompts := mock.SentPromptsCopy()
	if len(prompts) == 0 {
		t.Fatal("no prompt was sent")
	}

	// The sent prompt should be a clean translation, not the original
	sentPrompt := prompts[0]
	if sentPrompt == "/autoship #352" {
		t.Error("structural mode should translate the prompt, but got original message")
	}
	if !strings.Contains(sentPrompt, `Skill("autoship")`) {
		t.Errorf("structural mode prompt missing Skill() call: %q", sentPrompt)
	}
	if !strings.Contains(sentPrompt, "#352") {
		t.Errorf("structural mode prompt missing args: %q", sentPrompt)
	}

	// A flag file should have been created
	flagPath := SkillEnforcementFlagPath(sess.ID)
	if _, err := os.Stat(flagPath); os.IsNotExist(err) {
		t.Error("structural mode should create a flag file")
	}

	// Cleanup
	mock.SignalStop(sess.ID)
	os.Remove(flagPath)
}

// TestInteractiveSkillEnforcementPromptOnly verifies that when a session has
// enforcement mode "prompt", the prompt is translated but no flag file is written.
func TestInteractiveSkillEnforcementPromptOnly(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	cwd := t.TempDir()
	createSkillDir(t, cwd, "autoship")

	sess, err := store.CreateManagedSession(cwd, `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSkillEnforcementMode(sess.ID, "prompt"); err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "/autoship #352")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	waitForTranscriptFn(t, mock, sess.ID)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}

	prompts := mock.SentPromptsCopy()
	if len(prompts) == 0 {
		t.Fatal("no prompt was sent")
	}

	sentPrompt := prompts[0]
	if sentPrompt == "/autoship #352" {
		t.Error("prompt mode should translate the prompt, but got original message")
	}
	if !strings.Contains(sentPrompt, `Skill("autoship")`) {
		t.Errorf("prompt mode prompt missing Skill() call: %q", sentPrompt)
	}

	// No flag file should exist in prompt mode
	flagPath := SkillEnforcementFlagPath(sess.ID)
	if _, err := os.Stat(flagPath); err == nil {
		t.Error("prompt mode should NOT create a flag file")
		os.Remove(flagPath)
	}

	mock.SignalStop(sess.ID)
}

// TestInteractiveSkillEnforcementOff verifies that when enforcement mode is
// "off", the original message passes through to the prompt unchanged.
func TestInteractiveSkillEnforcementOff(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	cwd := t.TempDir()
	createSkillDir(t, cwd, "autoship")

	sess, err := store.CreateManagedSession(cwd, `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSkillEnforcementMode(sess.ID, "off"); err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "/autoship #352")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	waitForTranscriptFn(t, mock, sess.ID)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}

	prompts := mock.SentPromptsCopy()
	if len(prompts) == 0 {
		t.Fatal("no prompt was sent")
	}

	// In off mode, the original message should pass through unchanged
	sentPrompt := prompts[0]
	if sentPrompt != "/autoship #352" {
		t.Errorf("off mode should pass original message unchanged, got %q", sentPrompt)
	}

	// No flag file should exist in off mode
	flagPath := SkillEnforcementFlagPath(sess.ID)
	if _, err := os.Stat(flagPath); err == nil {
		t.Error("off mode should NOT create a flag file")
		os.Remove(flagPath)
	}

	mock.SignalStop(sess.ID)
}

// TestInteractiveNonSkillMessagePassesThrough verifies that a plain text
// message (not a skill invocation) is passed through unchanged regardless
// of enforcement mode.
func TestInteractiveNonSkillMessagePassesThrough(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	cwd := t.TempDir()
	createSkillDir(t, cwd, "autoship")

	sess, err := store.CreateManagedSession(cwd, `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Even in structural mode, non-skill messages must pass through unchanged
	if err := store.SetSkillEnforcementMode(sess.ID, "structural"); err != nil {
		t.Fatal(err)
	}

	resp, err := sendMessage(ts, sess.ID, "fix the bug please")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	waitForTranscriptFn(t, mock, sess.ID)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}

	prompts := mock.SentPromptsCopy()
	if len(prompts) == 0 {
		t.Fatal("no prompt was sent")
	}

	if prompts[0] != "fix the bug please" {
		t.Errorf("non-skill message should pass through unchanged, got %q", prompts[0])
	}

	// No flag file for non-skill messages
	flagPath := SkillEnforcementFlagPath(sess.ID)
	if _, err := os.Stat(flagPath); err == nil {
		t.Error("non-skill message should NOT create a flag file")
		os.Remove(flagPath)
	}

	mock.SignalStop(sess.ID)
}

// fakeInteractiveCLI writes a bash script that stands in for the interactive
// Claude Code TUI under a PTY. Each spawn appends its argv to argsLog; every
// prompt line read from the PTY appends an assistant transcript entry
// ("reply from spawn N") to $FAKE_TRANSCRIPT; "/exit" (typed by
// ShutdownInteractive) exits cleanly, like the real CLI.
func fakeInteractiveCLI(t *testing.T, dir, argsLog string) string {
	t.Helper()
	path := filepath.Join(dir, "fake-claude.sh")
	script := `#!/bin/bash
echo "$*" >> "` + argsLog + `"
spawn=$(wc -l < "` + argsLog + `" | tr -d ' ')
echo "fake claude ready"
while IFS= read -r line; do
  case "$line" in
    *"/exit"*) exit 0 ;;
  esac
  ts=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  printf '{"type":"assistant","timestamp":"%s","message":{"role":"assistant","content":[{"type":"text","text":"reply from spawn %s"}],"usage":{"input_tokens":1,"output_tokens":1}}}\n' "$ts" "$spawn" >> "$FAKE_TRANSCRIPT"
done
`
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

func readSpawnArgs(argsLog string) []string {
	data, err := os.ReadFile(argsLog)
	if err != nil {
		return nil
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// runFakeTurn waits for spawn number wantSpawns, plays the SessionStart hook,
// waits for the fake CLI's assistant reply to stream over SSE, plays the Stop
// hook, and waits for the turn's done event.
func runFakeTurn(t *testing.T, ts *httptest.Server, sessionID, claudeSessionID, transcript, argsLog string, wantSpawns int, events <-chan string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for len(readSpawnArgs(argsLog)) < wantSpawns {
		if time.Now().After(deadline) {
			t.Fatalf("spawn %d never happened; spawns so far: %q", wantSpawns, readSpawnArgs(argsLog))
		}
		time.Sleep(20 * time.Millisecond)
	}
	startBody := fmt.Sprintf(`{"event":"session_start","claude_session_id":%q,"transcript_path":%q}`, claudeSessionID, transcript)
	resp, err := postHookEvent(ts, sessionID, startBody)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	wantReply := fmt.Sprintf("reply from spawn %d", wantSpawns)
	gotReply := false
	timeout := time.After(20 * time.Second)
	for {
		select {
		case ev := <-events:
			t.Logf("spawn %d event: %s", wantSpawns, ev)
			if !gotReply && strings.Contains(ev, wantReply) {
				gotReply = true
				resp, err := postHookEvent(ts, sessionID, `{"event":"stop"}`)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				continue
			}
			if strings.Contains(ev, `"type":"done"`) {
				if !gotReply {
					t.Fatalf("turn on spawn %d ended without streaming %q (done event: %s)", wantSpawns, wantReply, ev)
				}
				return
			}
		case <-timeout:
			t.Fatalf("turn on spawn %d timed out (reply streamed: %v)", wantSpawns, gotReply)
		}
	}
}

// Issue #390: after the idle reaper shuts down an interactive session, the
// next message must transparently respawn the CLI with --resume and stream
// the reply — no server restart required.
func TestReapedSessionResumesOnNextMessage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	configDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	work := t.TempDir()
	argsLog := filepath.Join(work, "spawns.log")
	transcript := filepath.Join(work, "transcript.jsonl")
	if err := os.WriteFile(transcript, nil, 0644); err != nil {
		t.Fatal(err)
	}
	bin := fakeInteractiveCLI(t, work, argsLog)

	store, err := db.Open(filepath.Join(work, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	mgr := managed.NewManager(managed.Config{
		ClaudeBin:  bin,
		ClaudeEnv:  []string{"CLAUDE_CONFIG_DIR=" + configDir, "FAKE_TRANSCRIPT=" + transcript},
		Mode:       "interactive",
		BinaryPath: "/usr/local/bin/claude-controller",
		ServerPort: 8080,
	})
	WireReaper(mgr, store)
	router := NewRouter(store, "test-api-key", mgr, filepath.Join(work, ".env"), nil, "test-server-id", nil, "default")
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)

	sess, err := store.CreateManagedSession(work, "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mgr.ShutdownInteractive(sess.ID, 2*time.Second) })
	claudeID := sess.ClaudeSessionID
	if claudeID == "" {
		claudeID = sess.ID
	}

	events := mgr.GetBroadcaster(sess.ID).Subscribe()

	// Turn 1 on a fresh spawn.
	resp, err := sendMessage(ts, sess.ID, "first message")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first send: status %d", resp.StatusCode)
	}
	runFakeTurn(t, ts, sess.ID, claudeID, transcript, argsLog, 1, events)

	// Reap the now-idle session.
	time.Sleep(20 * time.Millisecond)
	mgr.ReapIdle(time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	for mgr.IsInteractiveRunning(sess.ID) {
		if time.Now().After(deadline) {
			t.Fatal("ReapIdle did not shut down the interactive process")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// The interactive reap must broadcast the reap event and reset the row
	// to idle (issue #390) before the next message.
	reapDeadline := time.After(5 * time.Second)
waitReap:
	for {
		select {
		case msg := <-events:
			var evt map[string]any
			if json.Unmarshal([]byte(msg), &evt) == nil && evt["reaped"] == true && evt["session_id"] == sess.ID {
				break waitReap
			}
		case <-reapDeadline:
			t.Fatal("no reap event broadcast for the reaped interactive session")
		}
	}
	if got, err := store.GetSession(sess.ID); err != nil {
		t.Fatal(err)
	} else if got.ActivityState != "idle" {
		t.Errorf("activity_state after interactive reap = %q, want idle", got.ActivityState)
	}

	// Turn 2: the next message must respawn with --resume and stream a reply.
	resp, err = sendMessage(ts, sess.ID, "message after reap")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("send after reap: status %d", resp.StatusCode)
	}
	runFakeTurn(t, ts, sess.ID, claudeID, transcript, argsLog, 2, events)

	spawns := readSpawnArgs(argsLog)
	if len(spawns) != 2 {
		t.Fatalf("expected exactly 2 spawns, got %d: %q", len(spawns), spawns)
	}
	if !strings.Contains(spawns[1], "--resume "+claudeID) {
		t.Errorf("respawn after reap args = %q, want --resume %s", spawns[1], claudeID)
	}
}

// Issue #390 (review round 1): the send handler must mark the request with the
// manager (which waits out an in-progress reap) BEFORE it records the user
// message or flips activity_state to "working", so a reap's idle reset and
// notice can never land after the user's message.
func TestSendMessageInteractiveMarksRequestBeforeStateWrites(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-mark", "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	type snapshot struct {
		state string
		msgs  int
	}
	seen := make(chan snapshot, 1)
	mock.OnMarkInteractiveRequest = func(id string) {
		got, _ := store.GetSession(id)
		msgs, _ := store.ListMessages(id)
		state := ""
		if got != nil {
			state = got.ActivityState
		}
		select {
		case seen <- snapshot{state, len(msgs)}:
		default:
		}
	}

	resp, err := sendMessage(ts, sess.ID, "hello")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	select {
	case snap := <-seen:
		if snap.state == "working" {
			t.Errorf("activity_state was already %q when the request was marked", snap.state)
		}
		if snap.msgs != 0 {
			t.Errorf("%d message rows existed when the request was marked, want 0", snap.msgs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handler never called MarkInteractiveRequest")
	}
}

// TestHarnessInterruptCauseStaysPendingAcrossStop: a controller interrupt's
// cause survives the Stop hook (which cannot carry additionalContext) and
// stays pending for the next UserPromptSubmit; the Stop by itself does not
// make the controller type a follow-up prompt. The Stop goes through the real
// hook-event endpoint and the cause is read back through a real
// user_prompt_submit response, so the handler (not just the mock's map) is
// covered. It does not cover the max-turns auto-continue path, which
// TestInteractiveMaxTurnsInterrupts does.
func TestHarnessInterruptCauseStaysPendingAcrossStop(t *testing.T) {
	for _, cause := range []managed.HarnessCause{
		managed.CauseStopButton,
		managed.CauseTurnLimit,
	} {
		t.Run(string(cause), func(t *testing.T) {
			ts, store, mock := setupInteractiveTestServer(t)
			sess, err := store.CreateManagedSession("/tmp/int-harness-"+string(cause), `["Bash"]`, 50, 5.0, 0)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := sendMessage(ts, sess.ID, "run the build")
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			waitForTranscriptFn(t, mock, sess.ID)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) && len(mock.SentPromptsCopy()) == 0 {
				time.Sleep(10 * time.Millisecond)
			}
			if cause == managed.CauseStopButton {
				// The real stop button endpoint, mid-turn.
				req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/interrupt", nil)
				req.Header.Set("Authorization", "Bearer test-api-key")
				r, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				r.Body.Close()
				if r.StatusCode != http.StatusOK {
					t.Fatalf("interrupt status = %d", r.StatusCode)
				}
			} else if err := mock.InterruptInteractiveWithCause(sess.ID, cause); err != nil {
				t.Fatal(err)
			}
			b := mock.GetBroadcaster(sess.ID)
			doneCh := b.Subscribe()
			defer b.Unsubscribe(doneCh)
			if out := postHookEventDecode(t, ts, sess.ID, `{"event":"stop"}`); out.HookSpecificOutput != nil {
				t.Fatalf("stop injected context: %+v", *out.HookSpecificOutput)
			}
			// finishInteractiveTurn sets "waiting" and then sends "done" only
			// after the turn loop has stopped for good; an auto-continue
			// follow-up is typed inside that loop, before it gets there. So
			// once "done" arrives no follow-up prompt can still be coming.
			waitForDone(t, doneCh)
			pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)
			if p := mock.SentPromptsCopy(); len(p) != 1 {
				t.Fatalf("prompts = %v, want no follow-up typed after the Stop", p)
			}
			out := postHookEventDecode(t, ts, sess.ID, `{"event":"user_prompt_submit"}`)
			if out.HookSpecificOutput == nil {
				t.Fatalf("%s cause must stay pending for UserPromptSubmit: no hookSpecificOutput", cause)
			}
			if !strings.Contains(out.HookSpecificOutput.AdditionalContext, "cause: "+string(cause)) {
				t.Errorf("additionalContext does not name cause %s: %s", cause, out.HookSpecificOutput.AdditionalContext)
			}
		})
	}
}

// TestStopButtonWhileIdleRecordsNoCause: pressing Stop when no turn is
// running still sends ESC, but must not leave a "do not retry" harness cause
// that would be attached to the next, unrelated prompt (#410 review round 2).
func TestStopButtonWhileIdleRecordsNoCause(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-idle-stop", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetInteractiveRunning(sess.ID, true)
	for _, state := range []string{"idle", "waiting"} {
		store.UpdateActivityState(sess.ID, state)
		req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/interrupt", nil)
		req.Header.Set("Authorization", "Bearer test-api-key")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status = %d", state, resp.StatusCode)
		}
	}
	if mock.InterruptInteractiveCount() != 2 {
		t.Fatalf("InterruptInteractive calls = %d, want 2 (ESC still sent)", mock.InterruptInteractiveCount())
	}
	if c := mock.InterruptCausesCopy(); len(c) != 0 {
		t.Fatalf("harness causes = %v, want none while idle", c)
	}
	if c, ok := mock.ConsumeHarnessInterrupt(sess.ID); ok {
		t.Fatalf("pending cause %q left by an idle stop", c)
	}
	msgs, _ := store.ListMessages(sess.ID)
	for _, m := range msgs {
		if m.Role == "harness_interrupt" {
			t.Fatalf("idle stop persisted a harness_interrupt row: %q", m.Content)
		}
	}
}

// waitForDone blocks until the session stream carries a {"type":"done"} event.
func waitForDone(t *testing.T, ch <-chan string) {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case msg := <-ch:
			if strings.Contains(msg, `"type":"done"`) {
				return
			}
		case <-timeout:
			t.Fatal("no done event: the turn loop never finished")
		}
	}
}

// TestSessionTurnActive covers every branch of the gate that decides whether
// a controller ESC records a harness cause (#410 review round 4).
func TestSessionTurnActive(t *testing.T) {
	_, store, mock := setupInteractiveTestServer(t)
	s := &Server{store: store, manager: mock, permissions: NewPermissionManager(), pendingQuestions: NewPendingQuestionManager()}
	sess, err := store.CreateManagedSession("/tmp/turn-active", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		state string
		want  bool
	}{
		{"working", true},
		{"input_needed", true}, // no pending permission entry
		{"waiting", false},
		{"idle", false},
	}
	for _, tc := range cases {
		if err := store.UpdateActivityState(sess.ID, tc.state); err != nil {
			t.Fatal(err)
		}
		if got := s.sessionTurnActive(sess.ID); got != tc.want {
			t.Errorf("activity_state %q: sessionTurnActive = %v, want %v", tc.state, got, tc.want)
		}
	}
	if s.sessionTurnActive("no-such-session") {
		t.Error("unknown session id: sessionTurnActive = true, want false")
	}
}
