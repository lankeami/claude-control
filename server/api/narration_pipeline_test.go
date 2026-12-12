package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// narrationTranscriptLine is an assistant entry carrying a thinking block and
// a tool_use block, like the CLI writes to the native transcript JSONL.
const narrationTranscriptLine = `{"type":"assistant","timestamp":"2026-06-12T00:00:00Z","message":{"id":"msg_narr1","role":"assistant","content":[{"type":"thinking","thinking":"Check the handler first."},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./...","description":"Run all Go tests"}}],"usage":{"input_tokens":10,"output_tokens":5}}}`

// narrationWire mirrors the {"type":"narration",...} SSE payload shape.
type narrationWire struct {
	Type   string `json:"type"`
	Source string `json:"source"`
	Text   string `json:"text"`
	Tool   string `json:"tool"`
}

// TestInteractiveNarrationBroadcastAndPersisted drives one assistant transcript
// line with a thinking block and a tool_use block through the interactive
// transcript pipeline and asserts narration events (1) go out on the session
// SSE stream as {"type":"narration",...} and (2) land in the messages table
// with the distinct "narration" role so /messages history includes them.
func TestInteractiveNarrationBroadcastAndPersisted(t *testing.T) {
	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-narration", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "narrate this")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	waitForTranscriptFn(t, mock, sess.ID)
	mock.EmitTranscriptLine(sess.ID, narrationTranscriptLine)

	// Collect the two narration events off the SSE stream.
	var got []narrationWire
	timeout := time.After(3 * time.Second)
	for len(got) < 2 {
		select {
		case msg := <-ch:
			var w narrationWire
			if json.Unmarshal([]byte(msg), &w) == nil && w.Type == "narration" {
				got = append(got, w)
			}
		case <-timeout:
			t.Fatalf("saw %d narration SSE events, want 2: %+v", len(got), got)
		}
	}

	if got[0].Source != "thinking" {
		t.Errorf("event 0 source = %q, want %q", got[0].Source, "thinking")
	}
	if got[0].Text != "Check the handler first." {
		t.Errorf("event 0 text = %q", got[0].Text)
	}
	if got[0].Tool != "" {
		t.Errorf("event 0 tool = %q, want empty", got[0].Tool)
	}
	if got[1].Source != "tool_intent" {
		t.Errorf("event 1 source = %q, want %q", got[1].Source, "tool_intent")
	}
	if got[1].Tool != "Bash" {
		t.Errorf("event 1 tool = %q, want %q", got[1].Tool, "Bash")
	}
	if got[1].Text != "Run all Go tests" {
		t.Errorf("event 1 text = %q", got[1].Text)
	}

	// End the turn cleanly before asserting persistence.
	mock.SignalStop(sess.ID)
	pollActivityState(t, store, sess.ID, "waiting", 2*time.Second)

	msgs, err := store.ListMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	var persisted []narrationWire
	for _, m := range msgs {
		if m.Role != "narration" {
			continue
		}
		var w narrationWire
		if err := json.Unmarshal([]byte(m.Content), &w); err != nil {
			t.Fatalf("narration message content is not JSON: %q (%v)", m.Content, err)
		}
		persisted = append(persisted, w)
	}
	if len(persisted) != 2 {
		t.Fatalf("got %d persisted narration messages, want 2: %+v", len(persisted), persisted)
	}
	if persisted[0].Source != "thinking" || persisted[0].Text != "Check the handler first." {
		t.Errorf("persisted 0 = %+v, want the thinking narration", persisted[0])
	}
	if persisted[1].Source != "tool_intent" || persisted[1].Tool != "Bash" || persisted[1].Text != "Run all Go tests" {
		t.Errorf("persisted 1 = %+v, want the tool intent narration", persisted[1])
	}
}
