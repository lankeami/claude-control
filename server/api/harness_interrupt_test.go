package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
)

// TestHarnessInterruptEvent: every interrupt the controller itself originates
// must be persisted as a harness_interrupt message carrying its cause, and
// streamed over SSE as a distinct {"type":"harness_interrupt","cause":...}
// event, so the web UI can show it apart from a real user rejection (#410).
func TestHarnessInterruptEvent(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()

	cases := []struct {
		name    string
		cause   string
		trigger func(t *testing.T, ts *httptest.Server, store *db.Store, mock *MockManager, sessionID string)
	}{
		{
			name:  "stop button",
			cause: "stop_button",
			trigger: func(t *testing.T, ts *httptest.Server, _ *db.Store, mock *MockManager, sessionID string) {
				mock.SetInteractiveRunning(sessionID, true)
				req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sessionID+"/interrupt", nil)
				req.Header.Set("Authorization", "Bearer test-api-key")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("interrupt status = %d", resp.StatusCode)
				}
			},
		},
		{
			name:  "turn limit",
			cause: "turn_limit",
			trigger: func(t *testing.T, ts *httptest.Server, _ *db.Store, mock *MockManager, sessionID string) {
				resp, err := sendMessage(ts, sessionID, "long task")
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				waitForTranscriptFn(t, mock, sessionID)
				mock.EmitTranscriptLine(sessionID, assistantTranscriptLine("step 1", 10, 10))
				mock.EmitTranscriptLine(sessionID, assistantTranscriptLine("step 2", 10, 10))
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			httpTS, store, mock := setupInteractiveTestServer(t)
			// max_turns=2 so the turn-limit case trips on the second turn.
			sess, err := store.CreateManagedSession("/tmp/harness-"+tc.cause, `["Bash"]`, 2, 5.0, 0)
			if err != nil {
				t.Fatal(err)
			}

			b := mock.GetBroadcaster(sess.ID)
			ch := b.Subscribe()
			defer b.Unsubscribe(ch)

			tc.trigger(t, httpTS, store, mock, sess.ID)

			// SSE: a harness_interrupt event naming the cause.
			var sawEvent bool
			timeout := time.After(3 * time.Second)
		drain:
			for {
				select {
				case msg := <-ch:
					var obj map[string]any
					if json.Unmarshal([]byte(msg), &obj) != nil {
						continue
					}
					if obj["type"] == "harness_interrupt" {
						if obj["cause"] != tc.cause {
							t.Fatalf("harness_interrupt cause = %v, want %q (event %s)", obj["cause"], tc.cause, msg)
						}
						sawEvent = true
						break drain
					}
				case <-timeout:
					break drain
				}
			}
			if !sawEvent {
				t.Errorf("no harness_interrupt SSE event with cause %q", tc.cause)
			}

			// DB: a harness_interrupt message persisted with the cause.
			var persisted []db.Message
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				persisted = persisted[:0]
				msgs, _ := store.ListMessages(sess.ID)
				for _, m := range msgs {
					if m.Role == "harness_interrupt" {
						persisted = append(persisted, m)
					}
				}
				if len(persisted) > 0 {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if len(persisted) != 1 {
				t.Fatalf("harness_interrupt messages = %d, want 1", len(persisted))
			}
			if !strings.Contains(persisted[0].Content, tc.cause) {
				t.Errorf("harness_interrupt content = %q, want it to contain cause %q", persisted[0].Content, tc.cause)
			}

			mock.SignalStop(sess.ID)
		})
	}
}
