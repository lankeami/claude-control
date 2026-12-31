package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// toolUseTranscriptLine is one model round that calls a tool: an assistant
// entry with a unique message ID carrying a single tool_use block.
func toolUseTranscriptLine(msgID, toolUseID string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-06-12T00:00:00Z","message":{"id":%q,"role":"assistant","content":[{"type":"tool_use","id":%q,"name":"Bash","input":{"command":"grep -r foo ."}}],"usage":{"input_tokens":1,"output_tokens":1}}}`, msgID, toolUseID)
}

// toolResultTranscriptLine is the user entry carrying a tool's result.
func toolResultTranscriptLine(toolUseID string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-06-12T00:00:00Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":"ok"}]}}`, toolUseID)
}

func waitUntil(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// waitTurnClosed waits until the session's current turn state is closed (the
// turn loop returned, or a CLI-internal turn ended).
func waitTurnClosed(t *testing.T, s *Server, sessionID string) {
	t.Helper()
	waitUntil(t, 2*time.Second, "turn closed", func() bool {
		v, ok := s.interactiveTurns.Load(sessionID)
		return ok && v.(*interactiveTurnState).isClosed()
	})
}

// neverWithin fails if cond becomes true within d.
func neverWithin(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			t.Fatalf("unexpected: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestInteractiveFiftyToolRoundsInOnePrompt reproduces issue #415: one user
// prompt that takes 50 tool rounds with the default max_turns=50. The turn
// count the UI shows (session turn_count + turn_count events) must be the
// same count that triggers the limit, the ESC must wait for the 50th tool's
// result instead of rejecting the tool mid-run, and auto-continue must follow.
func TestInteractiveFiftyToolRoundsInOnePrompt(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-fifty-rounds", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	maxSeenTurnCount := 0
	var seenMu sync.Mutex
	go func() {
		for msg := range ch {
			var obj map[string]any
			if json.Unmarshal([]byte(msg), &obj) != nil || obj["type"] != "turn_count" {
				continue
			}
			if n, ok := obj["turn_count"].(float64); ok {
				seenMu.Lock()
				if int(n) > maxSeenTurnCount {
					maxSeenTurnCount = int(n)
				}
				seenMu.Unlock()
			}
		}
	}()

	resp, err := sendMessage(ts, sess.ID, "big refactor")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	seenTurnCount := func() int {
		seenMu.Lock()
		defer seenMu.Unlock()
		return maxSeenTurnCount
	}
	for i := 1; i <= 49; i++ {
		tu := fmt.Sprintf("tu-%d", i)
		mock.EmitTranscriptLine(sess.ID, toolUseTranscriptLine(fmt.Sprintf("msg-%d", i), tu))
		mock.EmitTranscriptLine(sess.ID, toolResultTranscriptLine(tu))
		// Pace the rounds on the collector: the broadcaster drops messages
		// for a subscriber more than 64 behind.
		waitUntil(t, 2*time.Second, fmt.Sprintf("turn_count event %d", i), func() bool { return seenTurnCount() == i })
	}
	if n := mock.InterruptInteractiveCount(); n != 0 {
		t.Fatalf("interrupted after 49 rounds (%d calls), want no interrupt yet", n)
	}
	// The session's persisted turn_count is what the UI renders as N/50.
	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TurnCount != 49 {
		t.Fatalf("session turn_count after 49 rounds = %d, want 49 (UI must show the count the limit uses)", got.TurnCount)
	}

	// 50th round: the tool is running — the ESC must not land until its
	// result is in, or the grep is rejected mid-run.
	// EmitTranscriptLine runs the transcript callback synchronously, so the
	// line has been fully processed when the check below runs.
	mock.EmitTranscriptLine(sess.ID, toolUseTranscriptLine("msg-50", "tu-50"))
	if n := mock.InterruptInteractiveCount(); n != 0 {
		t.Fatalf("interrupted while the 50th tool was still running (%d calls)", n)
	}
	// The UI shows 50/50, the count that triggers the limit (the collector
	// runs on its own goroutine, so wait for it).
	waitUntil(t, 2*time.Second, "turn_count event 50", func() bool { return seenTurnCount() == 50 })
	mock.EmitTranscriptLine(sess.ID, toolResultTranscriptLine("tu-50"))
	waitUntil(t, 2*time.Second, "turn-limit interrupt", func() bool { return mock.InterruptInteractiveCount() == 1 })
	if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
		t.Fatalf("harness interrupt causes = %v, want [%s]", c, managed.CauseTurnLimit)
	}

	waitUntil(t, 3*time.Second, "auto-continue prompt", func() bool { return len(mock.SentPromptsCopy()) >= 2 })
	prompts := mock.SentPromptsCopy()
	if !strings.Contains(prompts[1], "Continue where you left off") {
		t.Fatalf("prompts = %v", prompts)
	}
	// Each continuation gets a fresh round budget, and the UI shows it.
	waitUntil(t, 2*time.Second, "turn_count reset for continuation", func() bool {
		s, err := store.GetSession(sess.ID)
		return err == nil && s.TurnCount == 0
	})
}

// TestInteractiveCLIInternalTurnLimitAutoContinues: a turn started inside
// the CLI (task notification, not a controller prompt) must get its own round
// count, and a turn-limit stop in it must be followed by auto-continue even
// though the controller's turn loop has already returned.
func TestInteractiveCLIInternalTurnLimitAutoContinues(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()
	oldGrace := internalTurnGrace
	internalTurnGrace = 0
	defer func() { internalTurnGrace = oldGrace }()

	ts, store, mock, srv := setupInteractiveTestServerS(t)
	sess, err := store.CreateManagedSession("/tmp/int-internal-turn", `["Bash"]`, 2, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "start background task")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	// Controller turn: one round, then the Stop hook ends it.
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("ctl-1", "started it", 1, 1))
	mock.SignalStop(sess.ID)
	waitForDone(t, ch)
	// "done" is sent just before the turn loop returns and closes the turn.
	waitTurnClosed(t, srv, sess.ID)

	// CLI-internal turn (task notification). Its first round must not be
	// added to the finished controller turn's count.
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("int-1", "task finished, checking", 1, 1))
	if n := mock.InterruptInteractiveCount(); n != 0 {
		t.Fatalf("CLI-internal turn interrupted after its first round (%d calls): stale count from the previous prompt", n)
	}
	mock.EmitTranscriptLine(sess.ID, assistantTranscriptLineWithID("int-2", "still going", 1, 1))
	waitUntil(t, 2*time.Second, "turn-limit interrupt in CLI-internal turn", func() bool { return mock.InterruptInteractiveCount() == 1 })

	waitUntil(t, 3*time.Second, "auto-continue after CLI-internal turn limit", func() bool { return len(mock.SentPromptsCopy()) >= 2 })
	prompts := mock.SentPromptsCopy()
	if !strings.Contains(prompts[1], "Continue where you left off") {
		t.Fatalf("prompts = %v", prompts)
	}
}

// pressStopButton presses the web UI's Stop button.
func pressStopButton(t *testing.T, ts *httptest.Server, sessionID string) {
	t.Helper()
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
}

// rejectedToolResultLine is the CLI's tool_result for a tool the user's ESC
// rejected mid-run.
func rejectedToolResultLine(toolUseID string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-06-12T00:00:00Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"is_error":true,"content":"The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). STOP what you are doing and wait for the user to tell you how to proceed."}]}}`, toolUseID)
}

// TestTurnLimitStopButtonCancelsHeldLimit (#423 review): the limit is held
// while the limit round's tool runs, and the user presses Stop. The rejected
// tool_result that follows must not release the held turn-limit ESC, and the
// turn must not auto-continue over the user's explicit stop.
func TestTurnLimitStopButtonCancelsHeldLimit(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()

	ts, store, mock := setupInteractiveTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/int-stop-held-limit", `["Bash"]`, 1, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "run the slow build")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	mock.EmitTranscriptLine(sess.ID, toolUseTranscriptLine("msg-1", "tu-1")) // limit held on tu-1
	pressStopButton(t, ts, sess.ID)
	mock.EmitTranscriptLine(sess.ID, rejectedToolResultLine("tu-1"))

	if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseStopButton {
		t.Fatalf("harness causes = %v, want only [%s]: the stop must cancel the held turn-limit ESC", c, managed.CauseStopButton)
	}
	mock.SignalStop(sess.ID)
	waitForDone(t, ch)
	neverWithin(t, 300*time.Millisecond, "auto-continue after Stop", func() bool { return len(mock.SentPromptsCopy()) > 1 })
}

// roundEntryLine is one content-block entry of a model round as the CLI
// writes it: entries of one round share the message ID and usually carry the
// round's final stop_reason. stopReason "" writes "stop_reason":null, as the
// CLI can on a streamed block that precedes the round's last one.
func roundEntryLine(msgID, stopReason, block string) string {
	sr := "null"
	if stopReason != "" {
		sr = fmt.Sprintf("%q", stopReason)
	}
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-06-12T00:00:00Z","message":{"id":%q,"role":"assistant","content":[%s],"stop_reason":%s,"usage":{"input_tokens":1,"output_tokens":1}}}`, msgID, block, sr)
}

func textBlock(text string) string { return fmt.Sprintf(`{"type":"text","text":%q}`, text) }

func toolUseBlock(id string) string {
	return fmt.Sprintf(`{"type":"tool_use","id":%q,"name":"Bash","input":{"command":"make build"}}`, id)
}

// startLimitTurn opens a managed session with the given max_turns and sends
// one prompt, returning once the transcript callback is registered.
func startLimitTurn(t *testing.T, maxTurns int) (*MockManager, string) {
	t.Helper()
	_, mock, id, _ := startLimitTurnS(t, maxTurns)
	return mock, id
}

// startLimitTurnS is startLimitTurn that also returns the test server and the
// Server.
func startLimitTurnS(t *testing.T, maxTurns int) (*httptest.Server, *MockManager, string, *Server) {
	t.Helper()
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	t.Cleanup(func() { escStopFallback = old })
	ts, store, mock, srv := setupInteractiveTestServerS(t)
	sess, err := store.CreateManagedSession("/tmp/int-limit-"+strings.ReplaceAll(t.Name(), "/", "-"), `["Bash"]`, maxTurns, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := sendMessage(ts, sess.ID, "do the work")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)
	return ts, mock, sess.ID, srv
}

// TestTurnLimitRoundSplitAcrossEntries (#423 review): the CLI writes one
// transcript entry per content block, and a text or thinking block usually
// precedes the tool_use. The held ESC must cover the whole round, not just a
// round whose first entry is the tool_use. EmitTranscriptLine runs the
// callback synchronously, so each check sees every line already processed.
func TestTurnLimitRoundSplitAcrossEntries(t *testing.T) {
	t.Run("text then tool_use", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", textBlock("Building now.")))
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
		if n := mock.InterruptInteractiveCount(); n != 0 {
			t.Fatalf("interrupted before the round's tool ran (%d calls)", n)
		}
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-1"))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit] once the tool result is in", c)
		}
	})
	// The CLI can write stop_reason null on the streamed text block before
	// the tool_use (review round 1): only a terminal stop_reason proves the
	// round runs no tool, so a null one must hold the ESC too.
	t.Run("text with null stop_reason then tool_use", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "", textBlock("Building now.")))
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
		if n := mock.InterruptInteractiveCount(); n != 0 {
			t.Fatalf("interrupted before the round's tool ran (%d calls)", n)
		}
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-1"))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit] once the tool result is in", c)
		}
	})
	t.Run("parallel tool_use entries", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-a")))
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-b")))
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-a"))
		if n := mock.InterruptInteractiveCount(); n != 0 {
			t.Fatalf("interrupted while tu-b was still running (%d calls)", n)
		}
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-b"))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit] after every result", c)
		}
	})
	t.Run("text-only limit round interrupts at once", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "end_turn", textBlock("Done.")))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit]", c)
		}
	})
	// A tool_result the controller never matched (malformed entry, id
	// mismatch) must not disable the limit: the next model round can only
	// start after every tool returned, so it releases the held ESC.
	t.Run("next round releases a held limit", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-unrelated"))
		mock.EmitTranscriptLine(id, roundEntryLine("msg-2", "tool_use", toolUseBlock("tu-2")))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit] when the next round starts", c)
		}
	})
}

// legacyRoundEntryLine is a content-block entry with no stop_reason field at
// all, the shape assistantTranscriptLine had before the stop_reason rule.
func legacyRoundEntryLine(msgID, block string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-06-12T00:00:00Z","message":{"id":%q,"role":"assistant","content":[%s],"usage":{"input_tokens":1,"output_tokens":1}}}`, msgID, block)
}

// TestTurnLimitHeldOnUnprovenRound (#423 review round 1): a limit round whose
// entries do not prove it runs no tool (no stop_reason field, or null) holds
// the ESC. The hold is released by the next model round, or by a tool_result
// of the held round's own tool; a round that turns out to be text-only ends
// through the Stop hook with no turn-limit interrupt and no auto-continue.
func TestTurnLimitHeldOnUnprovenRound(t *testing.T) {
	assertNoLimitStop := func(t *testing.T, mock *MockManager, id string) {
		t.Helper()
		mock.SignalStop(id)
		neverWithin(t, 400*time.Millisecond, "turn-limit interrupt or auto-continue after the Stop hook", func() bool {
			return mock.InterruptInteractiveCount() > 0 || len(mock.SentPromptsCopy()) > 1
		})
	}
	t.Run("no stop_reason field, then the Stop hook", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, legacyRoundEntryLine("msg-1", textBlock("Done.")))
		if n := mock.InterruptInteractiveCount(); n != 0 {
			t.Fatalf("interrupted on a round with no stop_reason (%d calls), want the ESC held", n)
		}
		assertNoLimitStop(t, mock, id)
	})
	t.Run("no stop_reason field, then the next round", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, legacyRoundEntryLine("msg-1", textBlock("Looking.")))
		mock.EmitTranscriptLine(id, legacyRoundEntryLine("msg-2", textBlock("Still looking.")))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit] when the next round starts", c)
		}
	})
	t.Run("null stop_reason on every block, then the Stop hook", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "", textBlock("Part one.")))
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "", textBlock("Part two.")))
		assertNoLimitStop(t, mock, id)
	})
	t.Run("null then end_turn text blocks, then the Stop hook", func(t *testing.T) {
		mock, id := startLimitTurn(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "", textBlock("Part one.")))
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "end_turn", textBlock("Part two.")))
		if n := mock.InterruptInteractiveCount(); n != 0 {
			t.Fatalf("a later block of the held round released the ESC (%d calls)", n)
		}
		assertNoLimitStop(t, mock, id)
	})
	// While the hold has seen no tool_use of its round yet, a tool_result
	// (from an earlier round) must not release it: pendingToolIDs is still
	// empty, so without the limitToolsSeen guard it would fire at once.
	t.Run("earlier tool_result before the held round's tool_use", func(t *testing.T) {
		mock, id := startLimitTurn(t, 2)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-0")))
		mock.EmitTranscriptLine(id, roundEntryLine("msg-2", "", textBlock("Next step.")))
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-0"))
		if n := mock.InterruptInteractiveCount(); n != 0 {
			t.Fatalf("an earlier round's tool_result released the held ESC (%d calls)", n)
		}
		mock.EmitTranscriptLine(id, roundEntryLine("msg-2", "tool_use", toolUseBlock("tu-1")))
		if n := mock.InterruptInteractiveCount(); n != 0 {
			t.Fatalf("interrupted while the held round's tool ran (%d calls)", n)
		}
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-1"))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit] once the held round's tool returned", c)
		}
	})
}

// TestLateTranscriptLinesAfterStopStartNoInternalTurn (#423 review): the
// poll-based tailer can deliver a controller turn's last entries after its
// Stop hook ended the turn loop. Those lines (another content block of an
// already counted round, or a round the tailer read late) belong to the
// finished turn: they must not start a phantom CLI-internal turn that
// overwrites the UI's turn count or trips the limit.
func TestLateTranscriptLinesAfterStopStartNoInternalTurn(t *testing.T) {
	t.Run("default grace", func(t *testing.T) { testLateTranscriptLines(t, internalTurnGrace) })
	// With no grace window only the counted-message-ID guard keeps a late
	// block of ctl-2 out of a new internal turn.
	t.Run("grace 0", func(t *testing.T) { testLateTranscriptLines(t, 0) })
}

func testLateTranscriptLines(t *testing.T, grace time.Duration) {
	old := internalTurnGrace
	internalTurnGrace = grace
	defer func() { internalTurnGrace = old }()
	ts, store, mock, srv := setupInteractiveTestServerS(t)
	sess, err := store.CreateManagedSession("/tmp/int-late-lines-"+strings.ReplaceAll(t.Name(), "/", "-"), `["Bash"]`, 3, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)

	resp, err := sendMessage(ts, sess.ID, "two rounds")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	mock.EmitTranscriptLine(sess.ID, roundEntryLine("ctl-1", "end_turn", textBlock("one")))
	mock.EmitTranscriptLine(sess.ID, roundEntryLine("ctl-2", "end_turn", textBlock("two")))
	mock.SignalStop(sess.ID)
	waitForDone(t, ch)
	waitTurnClosed(t, srv, sess.ID)

	// Late lines from the finished turn.
	mock.EmitTranscriptLine(sess.ID, roundEntryLine("ctl-2", "end_turn", textBlock("two, second block")))
	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TurnCount != 2 {
		t.Fatalf("turn_count = %d after a late block of ctl-2, want 2 (it started a phantom CLI-internal turn)", got.TurnCount)
	}
	mock.EmitTranscriptLine(sess.ID, roundEntryLine("ctl-3", "end_turn", textBlock("read late")))
	// Inside the grace window a round with a new message ID also belongs to
	// the finished turn. A phantom internal turn would publish turn_count 1.
	if grace > 0 {
		got, err := store.GetSession(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.TurnCount != 2 {
			t.Fatalf("turn_count = %d after late round ctl-3, want 2 (it started a phantom CLI-internal turn)", got.TurnCount)
		}
	}
	mock.EmitTranscriptLine(sess.ID, roundEntryLine("ctl-4", "end_turn", textBlock("read late too")))
	if n := mock.InterruptInteractiveCount(); n != 0 {
		t.Fatalf("late lines caused %d interrupts", n)
	}
}

// internalTurnEnv drives CLI-internal turns: a controller prompt that ends,
// then transcript activity the CLI starts on its own. Its Stop hooks go
// through the real /hook-event handler, and escStopFallback is long, so a
// continuation can only come from the Stop hook ending the internal turn.
type internalTurnEnv struct {
	t         *testing.T
	ts        *httptest.Server
	st        *db.Store
	mock      *MockManager
	srv       *Server
	id        string
	events    <-chan string
	mu        sync.Mutex
	continued []int // continuation_count of each auto_continuing event
}

func newInternalTurnEnv(t *testing.T, maxTurns int) *internalTurnEnv {
	t.Helper()
	oldFallback, oldGrace := escStopFallback, internalTurnGrace
	escStopFallback, internalTurnGrace = 10*time.Second, 0
	t.Cleanup(func() { escStopFallback, internalTurnGrace = oldFallback, oldGrace })

	ts, store, mock, srv := setupInteractiveTestServerS(t)
	sess, err := store.CreateManagedSession("/tmp/int-internal-"+strings.ReplaceAll(t.Name(), "/", "-"), `["Bash"]`, maxTurns, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	e := &internalTurnEnv{t: t, ts: ts, st: store, mock: mock, srv: srv, id: sess.ID}
	b := mock.GetBroadcaster(sess.ID)
	raw := b.Subscribe()
	t.Cleanup(func() { b.Unsubscribe(raw) })
	events := make(chan string, 256)
	e.events = events
	go func() {
		for msg := range raw {
			var obj map[string]any
			if json.Unmarshal([]byte(msg), &obj) == nil && obj["type"] == "auto_continuing" {
				if n, ok := obj["continuation_count"].(float64); ok {
					e.mu.Lock()
					e.continued = append(e.continued, int(n))
					e.mu.Unlock()
				}
			}
			select {
			case events <- msg:
			default:
			}
		}
	}()
	return e
}

func (e *internalTurnEnv) store() *db.Store { return e.st }

// waitContinuations waits until the collector goroutine has seen n
// auto_continuing events, then returns them all.
func (e *internalTurnEnv) waitContinuations(n int) []int {
	e.t.Helper()
	waitUntil(e.t, 2*time.Second, fmt.Sprintf("%d auto_continuing events", n), func() bool { return len(e.continuations()) >= n })
	return e.continuations()
}

func (e *internalTurnEnv) continuations() []int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]int{}, e.continued...)
}

// controllerTurn sends a prompt (or, with prompt "", reuses the turn loop
// already started) that runs one round and stops.
func (e *internalTurnEnv) controllerTurn(prompt, msgID string) {
	e.t.Helper()
	if prompt != "" {
		resp, err := sendMessage(e.ts, e.id, prompt)
		if err != nil {
			e.t.Fatal(err)
		}
		resp.Body.Close()
		waitForTranscriptFn(e.t, e.mock, e.id)
	}
	e.mock.EmitTranscriptLine(e.id, roundEntryLine(msgID, "end_turn", textBlock("ok")))
	e.mock.SignalStop(e.id)
	waitForDone(e.t, e.events)
	// "done" is sent just before the turn loop returns and closes the turn.
	waitTurnClosed(e.t, e.srv, e.id)
}

func (e *internalTurnEnv) stopHook() {
	e.t.Helper()
	resp, err := postHookEvent(e.ts, e.id, `{"event":"stop"}`)
	if err != nil {
		e.t.Fatal(err)
	}
	resp.Body.Close()
}

func (e *internalTurnEnv) waitPrompts(n int) []string {
	e.t.Helper()
	waitUntil(e.t, 2*time.Second, fmt.Sprintf("%d prompts", n), func() bool { return len(e.mock.SentPromptsCopy()) >= n })
	return e.mock.SentPromptsCopy()
}

// TestInternalTurnContinuationsAccumulate (#423 review): every CLI-internal
// turn that hits the limit used to auto-continue at "1/N", so a CLI that
// keeps starting turns could auto-continue forever. The continuation count
// must carry across internal-turn chains until a real prompt resets it.
func TestInternalTurnContinuationsAccumulate(t *testing.T) {
	e := newInternalTurnEnv(t, 2)
	e.controllerTurn("start background work", "ctl-1")

	// Internal turn A hits the limit; its Stop hook starts continuation 1.
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("a-1", "end_turn", textBlock("a1")))
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("a-2", "end_turn", textBlock("a2")))
	if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
		t.Fatalf("causes = %v, want [turn_limit]", c)
	}
	e.stopHook()
	if p := e.waitPrompts(2); !strings.Contains(p[1], "Continue where you left off") {
		t.Fatalf("prompts = %v", p)
	}
	e.controllerTurn("", "c1-1") // the continuation finishes

	// Internal turn B hits the limit: this is continuation 2, not 1 again.
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("b-1", "end_turn", textBlock("b1")))
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("b-2", "end_turn", textBlock("b2")))
	e.stopHook()
	e.waitPrompts(3)
	if got := e.waitContinuations(2); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("auto_continuing counts = %v, want [1 2]", got)
	}
}

// TestInternalTurnLimitEdges covers continueAfterInternalTurnLimit's other
// paths: a limit round that runs a tool, and a web prompt that takes over
// before the internal turn's Stop hook.
func TestInternalTurnLimitEdges(t *testing.T) {
	t.Run("tool round holds the ESC", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("checking")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "tool_use", textBlock("running the tests")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "tool_use", toolUseBlock("tu-i")))
		if n := e.mock.InterruptInteractiveCount(); n != 0 {
			t.Fatalf("internal turn interrupted while its tool ran (%d calls)", n)
		}
		e.mock.EmitTranscriptLine(e.id, toolResultTranscriptLine("tu-i"))
		if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit]", c)
		}
		e.stopHook()
		e.waitPrompts(2)
		if got := e.waitContinuations(1); len(got) != 1 || got[0] != 1 {
			t.Fatalf("auto_continuing counts = %v, want [1]", got)
		}
	})
	// The web prompt replaces the internal turn, so its Stop hook never ends
	// the internal turn: the continuation wakes on escStopFallback and must
	// find the takeover, not resume over the user's prompt.
	t.Run("web prompt takes over", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		escStopFallback = 200 * time.Millisecond
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
		v, _ := e.srv.interactiveTurns.Load(e.id)
		internal := v.(*interactiveTurnState)
		if !internal.internal {
			t.Fatal("the limit was not hit in a CLI-internal turn")
		}
		resp, err := sendMessage(e.ts, e.id, "new instructions")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		e.stopHook()
		// The continuation closes the internal turn once it wakes; the turn
		// is still marked max_turns, so only the takeover check stops it.
		waitUntil(t, 2*time.Second, "continuation woke on the fallback", internal.isClosed)
		if _, _, _, why := internal.snapshot(); why != "max_turns" {
			t.Fatalf("internal turn interruptedFor = %q, want max_turns (the takeover guard must decide)", why)
		}
		neverWithin(t, 400*time.Millisecond, "continuation over the web prompt", func() bool {
			return len(e.mock.SentPromptsCopy()) > 2 || len(e.continuations()) > 0
		})
		if p := e.mock.SentPromptsCopy(); len(p) != 2 || p[1] != "new instructions" {
			t.Fatalf("prompts = %v, want [start, new instructions] (no continuation over the web prompt)", p)
		}
	})
	// A web prompt that takes the slot after the continuation claimed it
	// (while it reads the session and decides to continue) wins: the
	// continuation's final check backs off instead of superseding it.
	t.Run("web prompt after the claim", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		e.srv.continueHooks.afterClaim = func() {
			resp, err := sendMessage(e.ts, e.id, "new instructions")
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
		e.stopHook()
		e.waitPrompts(2)
		// Nothing of the continuation may show over the user's live turn: no
		// auto_continuing event, no "done", no waiting state.
		neverWithin(t, 400*time.Millisecond, "continuation side effects over the web prompt", func() bool {
			if len(e.mock.SentPromptsCopy()) > 2 || len(e.continuations()) > 0 {
				return true
			}
			select {
			case msg := <-e.events:
				return strings.Contains(msg, `"type":"done"`)
			default:
			}
			sess, err := e.st.GetSession(e.id)
			return err == nil && sess.ActivityState == "waiting"
		})
		if p := e.mock.SentPromptsCopy(); len(p) != 2 || p[1] != "new instructions" {
			t.Fatalf("prompts = %v, want [start, new instructions]", p)
		}
	})
	// The same race on the not-continuing paths: the continuation would stop
	// (cap exhausted), and must not mark the user's live turn done/waiting.
	t.Run("web prompt after the claim, cap exhausted", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		if err := e.store().SetMaxContinuations(e.id, 0); err != nil {
			t.Fatal(err)
		}
		e.srv.continueHooks.afterClaim = func() {
			resp, err := sendMessage(e.ts, e.id, "new instructions")
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
		e.stopHook()
		e.waitPrompts(2)
		neverWithin(t, 400*time.Millisecond, "done/waiting over the web prompt", func() bool {
			select {
			case msg := <-e.events:
				return strings.Contains(msg, `"type":"done"`) || strings.Contains(msg, `"auto_continue_exhausted"`)
			default:
			}
			sess, err := e.st.GetSession(e.id)
			return err == nil && sess.ActivityState == "waiting"
		})
	})
	// A web prompt that arrives while the continuation starts its turn waits
	// for that start, then supersedes it. Registering in between would let the
	// continuation cancel the user's turn goroutine and run on a turn state
	// that is no longer registered.
	t.Run("web prompt during the continuation start", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		var registeredInWindow bool
		hookDone := make(chan struct{})
		e.srv.continueHooks.beforeStart = func() {
			defer close(hookDone)
			// The continuation already marked the session working, which
			// turns away a request that reads the state from now on. This one
			// read it just before, so it goes on to register its turn.
			if err := e.store().UpdateActivityState(e.id, "waiting"); err != nil {
				t.Error(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				resp, err := sendMessage(e.ts, e.id, "new instructions")
				if err != nil {
					t.Error(err)
					return
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Errorf("web prompt status = %d, want 200", resp.StatusCode)
				}
			}()
			select {
			case <-done:
				registeredInWindow = true
			case <-time.After(300 * time.Millisecond):
			}
		}
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
		e.stopHook()
		select {
		case <-hookDone:
		case <-time.After(2 * time.Second):
			t.Fatal("the continuation never reached its start")
		}
		if registeredInWindow {
			t.Fatal("the web prompt registered its turn between the continuation's final check and its start")
		}
		// Both prompts go out, and the user's turn is the one left registered.
		p := e.waitPrompts(3)
		if !slices.Contains(p, "new instructions") {
			t.Fatalf("prompts = %v, want the web prompt sent", p)
		}
		// A real prompt starts at continuation 0; the continuation's turn at 1.
		v, _ := e.srv.interactiveTurns.Load(e.id)
		cur := v.(*interactiveTurnState)
		cur.mu.Lock()
		base := cur.continuationBase
		cur.mu.Unlock()
		if base != 0 {
			t.Fatalf("registered turn has continuationBase %d, want the web prompt's turn (0)", base)
		}
	})
	// The reaper or a crash can end the process without teardownSession, so
	// the internal turn is still marked max_turns: the continuation must see
	// the process is gone and finish the turn instead of spawning a new one.
	t.Run("process gone before the continuation", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
		if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit]", c)
		}
		e.mock.SetInteractiveRunning(e.id, false)
		e.stopHook()
		waitForDone(t, e.events)
		neverWithin(t, 300*time.Millisecond, "continuation after the process died", func() bool {
			return len(e.mock.SentPromptsCopy()) > 1 || e.mock.IsInteractiveRunning(e.id)
		})
		if got, err := e.store().GetSession(e.id); err != nil || got.ActivityState != "waiting" {
			t.Fatalf("activity state = %v (err %v), want waiting", got, err)
		}
		if got := e.continuations(); len(got) != 0 {
			t.Fatalf("auto_continuing counts = %v, want none", got)
		}
	})
	// A Stop button press after the internal turn's turn-limit ESC was sent
	// must win: the Stop hook that follows ends the turn with no continuation.
	t.Run("stop button after the limit", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
		if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want [turn_limit]", c)
		}
		pressStopButton(t, e.ts, e.id)
		e.stopHook()
		waitTurnClosed(t, e.srv, e.id)
		neverWithin(t, 300*time.Millisecond, "continuation after the Stop button", func() bool { return len(e.mock.SentPromptsCopy()) > 1 })
		if got := e.continuations(); len(got) != 0 {
			t.Fatalf("auto_continuing counts = %v, want none", got)
		}
	})
	// Killing, clearing, resuming or deleting the session while a
	// CLI-internal turn's continuation waits for the turn to end must not
	// start a new claude process for it.
	for _, op := range []string{"kill", "clear", "resume", "delete"} {
		t.Run(op+" while the continuation waits", func(t *testing.T) {
			e := newInternalTurnEnv(t, 2)
			escStopFallback = 200 * time.Millisecond // no Stop hook will come
			e.mock.OnTeardown = func(id string, _ time.Duration) error {
				e.mock.SetInteractiveRunning(id, false)
				e.mock.SetRunning(id, false)
				return nil
			}
			e.controllerTurn("start", "ctl-1")
			e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
			e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
			if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
				t.Fatalf("causes = %v, want [turn_limit]", c)
			}
			teardownOp(t, e, op)
			if r := e.mock.teardownReasons(); len(r) != 1 {
				t.Fatalf("teardown reasons = %v, want one teardown from %s", r, op)
			}
			neverWithin(t, 600*time.Millisecond, "continuation after "+op, func() bool {
				return len(e.mock.SentPromptsCopy()) > 1 || e.mock.IsInteractiveRunning(e.id)
			})
		})
	}
}

// teardownOp tears the session down through the kill, clear, resume or
// delete endpoint.
func teardownOp(t *testing.T, e *internalTurnEnv, op string) {
	t.Helper()
	method, path, body := "POST", "/api/sessions/"+e.id+"/"+op, ""
	switch op {
	case "kill":
		killSession(t, e.ts, e.id)
		return
	case "delete":
		method, path = "DELETE", "/api/sessions/"+e.id
	case "resume":
		// Resume tears down only a running process, and only for a
		// conversation listed in the project's sessions index.
		cfg := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", cfg)
		sess, err := e.store().GetSession(e.id)
		if err != nil {
			t.Fatal(err)
		}
		projDir := filepath.Join(cfg, "projects", claudeProjectDir(sess.CWD))
		if err := os.MkdirAll(projDir, 0o755); err != nil {
			t.Fatal(err)
		}
		const target = "11111111-2222-3333-4444-777777777777"
		index := `{"version":1,"entries":[{"sessionId":"` + target + `","firstPrompt":"hi"}]}`
		if err := os.WriteFile(filepath.Join(projDir, "sessions-index.json"), []byte(index), 0o644); err != nil {
			t.Fatal(err)
		}
		e.mock.SetRunning(e.id, true)
		body = `{"session_id":"` + target + `"}`
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("%s status = %d", op, resp.StatusCode)
	}
}

// TestInternalTurnNoProgressStopsChain pins nextAutoContinue's no-progress
// rule on the CLI-internal path: with max_turns=1 every limit stop has one
// round, so once the chain has continued, the next internal-turn limit stops
// as "not making progress" instead of continuing again.
func TestInternalTurnNoProgressStopsChain(t *testing.T) {
	e := newInternalTurnEnv(t, 1)
	if err := e.store().SetMaxContinuations(e.id, 3); err != nil {
		t.Fatal(err)
	}
	// The first prompt ends without a round, so it never hits the limit.
	resp, err := sendMessage(e.ts, e.id, "start")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, e.mock, e.id)
	e.mock.SignalStop(e.id)
	waitForDone(t, e.events)
	waitTurnClosed(t, e.srv, e.id)

	// Internal turn A: continuation 1 (no progress check on the first).
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("a-1", "end_turn", textBlock("a")))
	e.stopHook()
	e.waitPrompts(2)
	// The continuation ends without a round, carrying the count of 1.
	e.mock.SignalStop(e.id)
	waitForDone(t, e.events)
	waitTurnClosed(t, e.srv, e.id)

	// Internal turn B: one round again, so the chain stops.
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("b-1", "end_turn", textBlock("b")))
	e.stopHook()
	timeout := time.After(2 * time.Second)
	for found := false; !found; {
		select {
		case msg := <-e.events:
			var obj map[string]any
			if json.Unmarshal([]byte(msg), &obj) == nil && obj["type"] == "auto_continue_exhausted" {
				if obj["reason"] != "no_progress" {
					t.Fatalf("auto_continue_exhausted = %s, want reason no_progress", msg)
				}
				found = true
			}
		case <-timeout:
			t.Fatal("no auto_continue_exhausted event for the second internal-turn limit")
		}
	}
	if p := e.mock.SentPromptsCopy(); len(p) != 2 {
		t.Fatalf("prompts = %v, want only [start, continuation 1]", p)
	}
	if got := e.waitContinuations(1); len(got) != 1 || got[0] != 1 {
		t.Fatalf("auto_continuing counts = %v, want [1]", got)
	}

	// #423 review: the stopped chain keeps its count, so internal turn C is
	// still subject to the no-progress rule instead of continuing at 1 again.
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("c-1", "end_turn", textBlock("c")))
	e.stopHook()
	waitForDone(t, e.events)
	neverWithin(t, 300*time.Millisecond, "continuation after the no-progress stop", func() bool {
		return len(e.mock.SentPromptsCopy()) > 2 || len(e.continuations()) > 1
	})
}

// TestTeardownWhileTurnLimitHeld: the session is killed while the limit
// round's tool still runs and the turn-limit ESC is held. The tool_result
// that follows must not release the held ESC, and nothing auto-continues.
func TestTeardownWhileTurnLimitHeld(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()
	ts, store, mock, srv := setupInteractiveTestServerS(t)
	sess, err := store.CreateManagedSession("/tmp/int-teardown-held", `["Bash"]`, 1, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetMaxContinuations(sess.ID, 3); err != nil {
		t.Fatal(err)
	}
	mock.OnTeardown = func(id string, _ time.Duration) error {
		mock.SetInteractiveRunning(id, false)
		return nil
	}
	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)
	resp, err := sendMessage(ts, sess.ID, "run the slow build")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	mock.EmitTranscriptLine(sess.ID, toolUseTranscriptLine("msg-1", "tu-1")) // limit held on tu-1
	killSession(t, ts, sess.ID)
	mock.EmitTranscriptLine(sess.ID, toolResultTranscriptLine("tu-1"))
	for _, c := range mock.InterruptCausesCopy() {
		if c == managed.CauseTurnLimit {
			t.Fatalf("causes = %v: the tool_result released a turn-limit ESC after the kill", mock.InterruptCausesCopy())
		}
	}
	mock.SignalStop(sess.ID)
	waitForDone(t, ch)
	waitTurnClosed(t, srv, sess.ID)
	neverWithin(t, 300*time.Millisecond, "auto-continue after kill", func() bool { return len(mock.SentPromptsCopy()) > 1 })
}

// killSession presses the web UI's Kill button.
func killSession(t *testing.T, ts *httptest.Server, sessionID string) {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sessionID+"/kill", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("kill status = %d", resp.StatusCode)
	}
}

// TestCancelTurnLimitFor: a stop someone asked for overrides a turn-limit ESC
// that was already sent, so no auto-continue follows; an automatic cause does
// not, and the turn limit's own ESC never cancels itself.
func TestCancelTurnLimitFor(t *testing.T) {
	cases := []struct {
		name        string
		before      string
		cause       managed.HarnessCause
		want        string
		wantPending bool
	}{
		{"stop button after the turn-limit ESC", "max_turns", managed.CauseStopButton, "stop_button", false},
		{"workflow cancel after the turn-limit ESC", "max_turns", managed.CauseWorkflowCancel, "workflow_cancel", false},
		{"workflow timeout keeps the turn limit", "max_turns", managed.CauseWorkflowTimeout, "max_turns", false},
		{"first harness interrupt is recorded", "", managed.CauseWorkflowTimeout, "workflow_timeout", false},
		{"turn limit never cancels itself", "", managed.CauseTurnLimit, "", true},
		{"permission timeout keeps a held limit", "", managed.CausePermissionTimeout, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &Server{}
			turn := newInteractiveTurnState()
			turn.interruptedFor = c.before
			turn.limitPending = true
			s.interactiveTurns.Store("s1", turn)
			s.cancelTurnLimitFor("s1", c.cause)
			_, _, _, got := turn.snapshot()
			if got != c.want {
				t.Fatalf("interruptedFor = %q, want %q", got, c.want)
			}
			turn.mu.Lock()
			pending := turn.limitPending
			turn.mu.Unlock()
			if pending != c.wantPending {
				t.Fatalf("limitPending = %v, want %v", pending, c.wantPending)
			}
		})
	}
}

// TestTurnLimitStopAfterESCSent: the user presses Stop after the controller
// turn's turn-limit ESC already went out. The turn must end without an
// auto-continue over the user's stop.
func TestTurnLimitStopAfterESCSent(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()
	ts, store, mock, srv := setupInteractiveTestServerS(t)
	sess, err := store.CreateManagedSession("/tmp/int-stop-after-esc", `["Bash"]`, 1, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)
	resp, err := sendMessage(ts, sess.ID, "do the work")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	mock.EmitTranscriptLine(sess.ID, roundEntryLine("msg-1", "end_turn", textBlock("Done.")))
	if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
		t.Fatalf("causes = %v, want [turn_limit]", c)
	}
	pressStopButton(t, ts, sess.ID)
	mock.SignalStop(sess.ID)
	waitForDone(t, ch)
	waitTurnClosed(t, srv, sess.ID)
	neverWithin(t, 300*time.Millisecond, "auto-continue after Stop", func() bool { return len(mock.SentPromptsCopy()) > 1 })
}

// TestInternalTurnContinuationCap: max_continuations bounds internal-turn
// chains too — 0 disables auto-continue, and the chain stops at the cap.
func TestInternalTurnContinuationCap(t *testing.T) {
	setMax := func(t *testing.T, e *internalTurnEnv, n int) {
		t.Helper()
		if err := e.store().SetMaxContinuations(e.id, n); err != nil {
			t.Fatal(err)
		}
	}
	hitLimit := func(e *internalTurnEnv, prefix string) {
		e.mock.EmitTranscriptLine(e.id, roundEntryLine(prefix+"-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine(prefix+"-2", "end_turn", textBlock("two")))
		e.stopHook()
	}
	t.Run("max_continuations 0", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		setMax(t, e, 0)
		e.controllerTurn("start", "ctl-1")
		hitLimit(e, "a")
		waitForDone(t, e.events)
		if p := e.mock.SentPromptsCopy(); len(p) != 1 {
			t.Fatalf("prompts = %v, want no continuation with max_continuations=0", p)
		}
	})
	t.Run("stops at the cap", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		setMax(t, e, 1)
		e.controllerTurn("start", "ctl-1")
		hitLimit(e, "a")
		e.waitPrompts(2)
		e.controllerTurn("", "c1-1")
		hitLimit(e, "b")
		waitForDone(t, e.events)
		if p := e.mock.SentPromptsCopy(); len(p) != 2 {
			t.Fatalf("prompts = %v, want the chain to stop at max_continuations=1", p)
		}
		if got := e.waitContinuations(1); len(got) != 1 || got[0] != 1 {
			t.Fatalf("auto_continuing counts = %v, want [1]", got)
		}
		// #423 review: the exhausted chain's count must stick. A third
		// internal turn that hits the limit used to start again at 1/N.
		hitLimit(e, "c")
		waitForDone(t, e.events)
		neverWithin(t, 300*time.Millisecond, "continuation after the chain was exhausted", func() bool {
			return len(e.mock.SentPromptsCopy()) > 2 || len(e.continuations()) > 1
		})
	})
}

// TestTeardownAfterTurnLimitESCSent: a controller turn whose turn-limit ESC
// already went out is killed before its Stop hook. The turn loop must not
// auto-continue, which would spawn a new claude process.
func TestTeardownAfterTurnLimitESCSent(t *testing.T) {
	old := escStopFallback
	escStopFallback = 200 * time.Millisecond
	defer func() { escStopFallback = old }()
	ts, store, mock, srv := setupInteractiveTestServerS(t)
	mock.OnTeardown = func(id string, _ time.Duration) error {
		mock.SetInteractiveRunning(id, false)
		return nil
	}
	sess, err := store.CreateManagedSession("/tmp/int-kill-after-esc", `["Bash"]`, 1, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b := mock.GetBroadcaster(sess.ID)
	ch := b.Subscribe()
	defer b.Unsubscribe(ch)
	resp, err := sendMessage(ts, sess.ID, "do the work")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, mock, sess.ID)

	mock.EmitTranscriptLine(sess.ID, roundEntryLine("msg-1", "end_turn", textBlock("Done.")))
	if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
		t.Fatalf("causes = %v, want [turn_limit]", c)
	}
	killSession(t, ts, sess.ID)
	mock.SignalStop(sess.ID)
	waitForDone(t, ch)
	waitTurnClosed(t, srv, sess.ID)
	neverWithin(t, 400*time.Millisecond, "auto-continue after kill", func() bool {
		return len(mock.SentPromptsCopy()) > 1 || mock.IsInteractiveRunning(sess.ID)
	})
}

// TestTerminalStopReason: only a stop_reason that proves the round calls no
// tool sends the turn-limit ESC at once; everything else holds it.
func TestTerminalStopReason(t *testing.T) {
	for r, want := range map[string]bool{
		"end_turn":      true,
		"max_tokens":    true,
		"stop_sequence": true,
		"refusal":       true,
		"tool_use":      false,
		"pause_turn":    false,
		"":              false,
		"something_new": false,
	} {
		if got := terminalStopReason(r); got != want {
			t.Errorf("terminalStopReason(%q) = %v, want %v", r, got, want)
		}
	}
}

// TestInternalTurnStopBeforeItsLines: the tailer polls the transcript, so a
// short CLI-internal turn's Stop hook can arrive before its rounds are read.
// Those rounds belong to a finished turn: they must not trip the limit, and
// must not leave an open internal turn whose count a later turn inherits.
func TestInternalTurnStopBeforeItsLines(t *testing.T) {
	e := newInternalTurnEnv(t, 2)
	e.controllerTurn("start", "ctl-1")
	// Wide enough that the hook round trip and both lines below land inside
	// it even on a loaded or -race runner, short enough to keep the two
	// waits below cheap. Restored by newInternalTurnEnv.
	internalTurnGrace = 300 * time.Millisecond
	// Let the controller turn's window lapse: what follows is not its late lines.
	time.Sleep(internalTurnGrace + 100*time.Millisecond)

	e.stopHook()
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("x-1", "end_turn", textBlock("one")))
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("x-2", "end_turn", textBlock("two")))
	if n := e.mock.InterruptInteractiveCount(); n != 0 {
		t.Fatalf("a turn that already stopped was interrupted (%d calls)", n)
	}
	time.Sleep(internalTurnGrace + 100*time.Millisecond) // a later, separate internal turn
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("y-1", "end_turn", textBlock("next")))
	if n := e.mock.InterruptInteractiveCount(); n != 0 {
		t.Fatalf("a new internal turn's first round tripped the limit (%d calls): it inherited a stopped turn's count", n)
	}
}

// TestInternalTurnContinuationCompacts: compact_every_n_continues applies to
// a CLI-internal turn's continuation too: /compact runs before the
// continuation prompt when the continuation number is due.
func TestInternalTurnContinuationCompacts(t *testing.T) {
	e := newInternalTurnEnv(t, 2)
	if err := e.store().SetCompactEveryNContinues(e.id, 1); err != nil {
		t.Fatal(err)
	}
	e.controllerTurn("start", "ctl-1")
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
	e.stopHook()
	if p := e.waitPrompts(2); p[1] != "/compact" {
		t.Fatalf("prompts = %v, want /compact before the continuation", p)
	}
	// The internal turn's own Stop hook already signalled a Stop: that stale
	// Stop must not end the compact wait, only /compact's own Stop may.
	neverWithin(t, 200*time.Millisecond, "continuation before /compact finished", func() bool {
		return len(e.mock.SentPromptsCopy()) > 2
	})
	e.mock.SignalStop(e.id) // /compact finished
	if p := e.waitPrompts(3); !strings.Contains(p[2], "Continue where you left off") {
		t.Fatalf("prompts = %v, want the continuation after /compact", p)
	}
}

// failTurnLimitESC makes every turn-limit ESC fail to reach the PTY.
func failTurnLimitESC(mock *MockManager) {
	mock.mu.Lock()
	defer mock.mu.Unlock()
	mock.OnInterruptInteractiveWithCause = func(_ string, cause managed.HarnessCause) error {
		if cause == managed.CauseTurnLimit {
			return fmt.Errorf("pty write failed")
		}
		return nil
	}
}

// TestTurnLimitESCFailureDoesNotAutoContinue: when the turn-limit ESC never
// reaches the PTY, the model was never interrupted. The turn ends naturally
// and must not be treated as a limit stop: no "You were interrupted due to
// turn limits" continuation goes to a model that was not interrupted.
func TestTurnLimitESCFailureDoesNotAutoContinue(t *testing.T) {
	t.Run("controller turn", func(t *testing.T) {
		e := newInternalTurnEnv(t, 1)
		failTurnLimitESC(e.mock)
		e.controllerTurn("start", "ctl-1")
		neverWithin(t, 300*time.Millisecond, "continuation after a failed ESC", func() bool {
			return len(e.mock.SentPromptsCopy()) > 1 || len(e.continuations()) > 0
		})
		v, _ := e.srv.interactiveTurns.Load(e.id)
		if _, _, _, why := v.(*interactiveTurnState).snapshot(); why != "" {
			t.Fatalf("interruptedFor = %q after a failed ESC, want empty", why)
		}
	})
	t.Run("CLI-internal turn", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		e.controllerTurn("start", "ctl-1")
		failTurnLimitESC(e.mock)
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
		e.stopHook()
		neverWithin(t, 300*time.Millisecond, "internal-turn continuation after a failed ESC", func() bool {
			return len(e.mock.SentPromptsCopy()) > 1 || len(e.continuations()) > 0
		})
	})
}

// TestTurnLimitHoldHasDeadline: a held turn-limit ESC waits for the limit
// round's tools, but not forever. A tool that never returns (a hung command
// or watcher) must not keep the session working past max_turns: once
// turnLimitHoldMax passes, the ESC is sent anyway.
func TestTurnLimitHoldHasDeadline(t *testing.T) {
	old := turnLimitHoldMax
	turnLimitHoldMax = 150 * time.Millisecond
	t.Cleanup(func() { turnLimitHoldMax = old })
	mock, id := startLimitTurn(t, 1)
	mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-hung")))
	if n := mock.InterruptInteractiveCount(); n != 0 {
		t.Fatalf("interrupted while the limit round's tool runs (%d calls)", n)
	}
	waitUntil(t, 2*time.Second, "turn-limit ESC after the hold deadline", func() bool {
		c := mock.InterruptCausesCopy()
		return len(c) == 1 && c[0] == managed.CauseTurnLimit
	})
	// The tool's late result must not send a second ESC.
	mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-hung"))
	if n := mock.InterruptInteractiveCount(); n != 1 {
		t.Fatalf("interrupt calls = %d, want 1", n)
	}
}

// TestTurnLimitHoldDeadlineAfterRelease: a hold released normally (the tool
// returned) does not fire a second ESC when its deadline passes.
func TestTurnLimitHoldDeadlineAfterRelease(t *testing.T) {
	old := turnLimitHoldMax
	turnLimitHoldMax = 150 * time.Millisecond
	t.Cleanup(func() { turnLimitHoldMax = old })
	mock, id := startLimitTurn(t, 1)
	mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
	mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-1"))
	if n := mock.InterruptInteractiveCount(); n != 1 {
		t.Fatalf("interrupt calls = %d, want 1 once the tool returned", n)
	}
	neverWithin(t, 400*time.Millisecond, "second ESC from the hold deadline", func() bool {
		return mock.InterruptInteractiveCount() > 1
	})
}

// TestTurnCountNeverExceedsMaxTurns: when the next model round releases a
// held limit, that round is already counted. The published turn_count must
// still read max_turns ("Turns 1/1"), not max+1.
func TestTurnCountNeverExceedsMaxTurns(t *testing.T) {
	e := newInternalTurnEnv(t, 1)
	resp, err := sendMessage(e.ts, e.id, "do the work")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitForTranscriptFn(t, e.mock, e.id)
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
	e.mock.EmitTranscriptLine(e.id, toolResultTranscriptLine("tu-unrelated"))
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("msg-2", "tool_use", toolUseBlock("tu-2")))
	if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
		t.Fatalf("causes = %v, want [turn_limit] when the next round starts", c)
	}
	sess, err := e.st.GetSession(e.id)
	if err != nil {
		t.Fatal(err)
	}
	if sess.TurnCount != 1 {
		t.Fatalf("turn_count = %d, want 1 (max_turns)", sess.TurnCount)
	}
}

// TestTranscriptTurnSwapRace: another goroutine replaces the finished turn
// between transcriptTurn reading it and swapping in a fresh internal turn.
// transcriptTurn must count against the state now in the slot, not install
// its own over it.
func TestTranscriptTurnSwapRace(t *testing.T) {
	_, _, _, srv := setupInteractiveTestServerS(t)
	finished := newInteractiveTurnState()
	finished.closed = true
	finished.closedAt = time.Now().Add(-time.Hour)
	srv.interactiveTurns.Store("s1", finished)
	other := newInteractiveTurnState()
	srv.transcriptTurnHooks.beforeSwap = func() { srv.interactiveTurns.Store("s1", other) }

	if got := srv.transcriptTurn("s1", "m-1"); got != other {
		t.Fatalf("transcriptTurn returned %p, want the state that won the slot (%p)", got, other)
	}
	if v, _ := srv.interactiveTurns.Load("s1"); v != other {
		t.Fatal("transcriptTurn overwrote the state that won the slot")
	}
}

// TestInternalTurnContinuationSessionGone: the session disappears after the
// continuation claimed the slot. Nothing is sent, and the claimed state is
// left in the slot as a finished turn carrying the chain's count.
func TestInternalTurnContinuationSessionGone(t *testing.T) {
	e := newInternalTurnEnv(t, 2)
	e.srv.continueHooks.afterClaim = func() {
		if err := e.st.DeleteSession(e.id); err != nil {
			t.Error(err)
		}
	}
	e.controllerTurn("start", "ctl-1")
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
	e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
	v, _ := e.srv.interactiveTurns.Load(e.id)
	internal := v.(*interactiveTurnState)
	e.stopHook()
	waitUntil(t, 2*time.Second, "claimed state closed", func() bool {
		v, ok := e.srv.interactiveTurns.Load(e.id)
		return ok && v != internal && v.(*interactiveTurnState).isClosed()
	})
	neverWithin(t, 300*time.Millisecond, "continuation for a deleted session", func() bool {
		return len(e.mock.SentPromptsCopy()) > 1 || len(e.continuations()) > 0
	})
}

// shortHoldMax sets turnLimitHoldMax to 150ms for the test.
func shortHoldMax(t *testing.T) time.Duration {
	t.Helper()
	old := turnLimitHoldMax
	turnLimitHoldMax = 150 * time.Millisecond
	t.Cleanup(func() { turnLimitHoldMax = old })
	return turnLimitHoldMax
}

// noTurnLimitESC fails if a turn_limit interrupt is sent within d.
func noTurnLimitESC(t *testing.T, mock *MockManager, d time.Duration) {
	t.Helper()
	neverWithin(t, d, "turn-limit ESC from a hold whose turn already ended", func() bool {
		return slices.Contains(mock.InterruptCausesCopy(), managed.CauseTurnLimit)
	})
}

// assertHoldDropped checks that a held turn-limit ESC is gone from a turn
// that ended: no pending hold, its timer stopped, and expireLimitHold for that
// hold refuses to fire. No real-time wait, so it cannot race the timer.
func assertHoldDropped(t *testing.T, held *interactiveTurnState) {
	t.Helper()
	held.mu.Lock()
	pending, timer, gen := held.limitPending, held.limitTimer, held.limitGen
	held.mu.Unlock()
	if gen == 0 {
		t.Fatal("the turn never held the limit")
	}
	if pending || timer != nil {
		t.Fatalf("ended turn still holds the limit (pending=%v, timer=%v)", pending, timer != nil)
	}
	if _, _, ok := held.expireLimitHold(gen); ok {
		t.Fatal("expireLimitHold fired for a turn that already ended")
	}
}

// currentTurn returns the session's registered turn state.
func currentTurn(t *testing.T, srv *Server, id string) *interactiveTurnState {
	t.Helper()
	v, ok := srv.interactiveTurns.Load(id)
	if !ok {
		t.Fatal("no turn registered")
	}
	return v.(*interactiveTurnState)
}

// TestTurnLimitHoldTimerAfterTurnEnds: the turnLimitHoldMax timer of a held
// ESC must not fire once the held turn ended, or it would interrupt (and
// auto-continue) whatever turn runs by then, possibly one the user started.
func TestTurnLimitHoldTimerAfterTurnEnds(t *testing.T) {
	t.Run("turn ended by its Stop hook", func(t *testing.T) {
		_, mock, id, srv := startLimitTurnS(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
		held := currentTurn(t, srv, id)
		mock.SignalStop(id)
		waitUntil(t, 2*time.Second, "turn closed", held.isClosed)
		assertHoldDropped(t, held)
	})
	// The web API refuses a prompt while a turn runs (409), but controller
	// paths (workflow messages) start a new turn that supersedes it.
	t.Run("turn superseded by a new turn", func(t *testing.T) {
		_, mock, id, srv := startLimitTurnS(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
		held := currentTurn(t, srv, id)
		sess, err := srv.store.GetSession(id)
		if err != nil {
			t.Fatal(err)
		}
		srv.sendMessageInteractive(sess, "new instructions", nil)
		waitUntil(t, 2*time.Second, "superseded turn closed", held.isClosed)
		assertHoldDropped(t, held)
	})
	t.Run("CLI-internal turn ended by its Stop hook", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "tool_use", toolUseBlock("tu-i")))
		held := currentTurn(t, e.srv, e.id)
		e.stopHook()
		waitUntil(t, 2*time.Second, "internal turn closed", held.isClosed)
		assertHoldDropped(t, held)
	})
	// A new prompt replaces a CLI-internal turn that holds the limit. No
	// turn loop owns that turn, so the new prompt must close it: its tool
	// results now count against the new turn, and its hold would otherwise
	// fire into the user's turn once turnLimitHoldMax passed.
	t.Run("CLI-internal turn superseded by a new prompt", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "tool_use", toolUseBlock("tu-i")))
		held := currentTurn(t, e.srv, e.id)
		if !held.internal {
			t.Fatal("expected a CLI-internal turn")
		}
		sess, err := e.srv.store.GetSession(e.id)
		if err != nil {
			t.Fatal(err)
		}
		e.srv.sendMessageInteractive(sess, "new instructions", nil)
		if !held.isClosed() {
			t.Fatal("the replaced CLI-internal turn was left open")
		}
		assertHoldDropped(t, held)
	})
}

// TestTurnLimitUndoRestore: restore puts a taken hold back only when the turn
// has not moved on since; otherwise it changes nothing.
func TestTurnLimitUndoRestore(t *testing.T) {
	cases := []struct {
		name     string
		moveOn   func(t *interactiveTurnState)
		restored bool
	}{
		{"turn unchanged", func(*interactiveTurnState) {}, true},
		{"turn closed", func(t *interactiveTurnState) { t.closed = true }, false},
		{"interrupted otherwise", func(t *interactiveTurnState) { t.interruptedFor = string(managed.CauseWorkflowTimeout) }, false},
		{"a new hold started", func(t *interactiveTurnState) { t.limitPending = true; t.pendingToolIDs = map[string]bool{"tu-new": true} }, false},
		{"hold generation changed", func(t *interactiveTurnState) { t.limitGen++ }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			turn := newInteractiveTurnState()
			turn.limitPending = true
			turn.pendingToolIDs = map[string]bool{"tu-1": true}
			turn.limitGen = 1
			turn.limitSince = time.Now()
			turn.mu.Lock()
			u := turn.takeLimitLocked(string(managed.CauseStopButton))
			turn.mu.Unlock()

			turn.mu.Lock()
			c.moveOn(turn)
			before := turn.interruptedFor
			turn.mu.Unlock()
			u.restore()

			turn.mu.Lock()
			defer turn.mu.Unlock()
			if c.restored {
				if turn.interruptedFor != "" || !turn.limitPending || !turn.pendingToolIDs["tu-1"] {
					t.Fatalf("not restored: interruptedFor=%q pending=%v tools=%v", turn.interruptedFor, turn.limitPending, turn.pendingToolIDs)
				}
				return
			}
			if turn.interruptedFor != before || turn.pendingToolIDs["tu-1"] {
				t.Fatalf("restore changed a turn that moved on: interruptedFor=%q (was %q) tools=%v", turn.interruptedFor, before, turn.pendingToolIDs)
			}
		})
	}
}

// TestTurnLimitRestoredHoldDeadlineFires: a Stop press takes a held limit,
// its ESC fails, and the hold is restored. The restored hold keeps its
// turnLimitHoldMax deadline: with no tool_result ever arriving, the
// turn-limit ESC is still sent.
func TestTurnLimitRestoredHoldDeadlineFires(t *testing.T) {
	shortHoldMax(t)
	_, mock, id, srv := startLimitTurnS(t, 1)
	mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-hung")))
	mock.mu.Lock()
	mock.OnInterruptInteractiveWithCause = func(_ string, cause managed.HarnessCause) error {
		if cause == managed.CauseStopButton {
			return fmt.Errorf("pty write failed")
		}
		return nil
	}
	mock.mu.Unlock()
	if err := srv.harnessInterrupt(id, managed.CauseStopButton); err == nil {
		t.Fatal("stop-button ESC should have failed")
	}
	held := currentTurn(t, srv, id)
	held.mu.Lock()
	pending := held.limitPending
	held.mu.Unlock()
	if !pending {
		t.Fatal("the failed stop did not restore the held limit")
	}
	waitUntil(t, 2*time.Second, "turn-limit ESC from the restored hold deadline", func() bool {
		return slices.Contains(mock.InterruptCausesCopy(), managed.CauseTurnLimit)
	})
}

// TestTurnLimitHeldReleaseESCFailure: when the ESC sent on releasing a held
// limit fails to reach the PTY, the turn is not a limit stop: interruptedFor
// is cleared, whichever path released the hold.
func TestTurnLimitHeldReleaseESCFailure(t *testing.T) {
	interruptedFor := func(srv *Server, id string) string {
		v, _ := srv.interactiveTurns.Load(id)
		_, _, _, why := v.(*interactiveTurnState).snapshot()
		return why
	}
	release := map[string]func(mock *MockManager, id string){
		"last tool result": func(mock *MockManager, id string) {
			mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-1"))
		},
		"next round": func(mock *MockManager, id string) {
			mock.EmitTranscriptLine(id, roundEntryLine("msg-2", "end_turn", textBlock("next")))
		},
		"hold deadline": func(mock *MockManager, id string) {},
	}
	for name, rel := range release {
		t.Run(name, func(t *testing.T) {
			shortHoldMax(t)
			_, mock, id, srv := startLimitTurnS(t, 1)
			var attempts atomic.Int32
			mock.mu.Lock()
			mock.OnInterruptInteractiveWithCause = func(_ string, cause managed.HarnessCause) error {
				if cause == managed.CauseTurnLimit {
					attempts.Add(1)
					return fmt.Errorf("pty write failed")
				}
				return nil
			}
			mock.mu.Unlock()
			mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
			rel(mock, id)
			waitUntil(t, 2*time.Second, "the failed turn-limit ESC", func() bool { return attempts.Load() > 0 })
			neverWithin(t, 200*time.Millisecond, "interruptedFor left set after a failed ESC", func() bool {
				return interruptedFor(srv, id) != ""
			})
		})
	}
}

// failCause makes every ESC with the given cause fail to reach the PTY.
func failCause(mock *MockManager, failing managed.HarnessCause) {
	mock.mu.Lock()
	defer mock.mu.Unlock()
	mock.OnInterruptInteractiveWithCause = func(_ string, cause managed.HarnessCause) error {
		if cause == failing {
			return fmt.Errorf("pty write failed")
		}
		return nil
	}
}

// turnLimitState reads the session's current turn's limit fields.
func turnLimitState(srv *Server, id string) (why string, pending bool, timer bool, closed bool) {
	v, _ := srv.interactiveTurns.Load(id)
	turn := v.(*interactiveTurnState)
	turn.mu.Lock()
	defer turn.mu.Unlock()
	return turn.interruptedFor, turn.limitPending, turn.limitTimer != nil, turn.closed
}

// TestHarnessInterruptESCFailureRestoresTurnLimit (#423 review round 1): a
// controller interrupt records its cause and drops a held limit before its
// ESC goes out. When that ESC never reaches the PTY the model was not
// interrupted, so the turn limit must stay in force: the held ESC (and its
// deadline) come back, and an un-held turn still stops at max_turns.
func TestHarnessInterruptESCFailureRestoresTurnLimit(t *testing.T) {
	t.Run("held limit is restored", func(t *testing.T) {
		_, mock, id, srv := startLimitTurnS(t, 1)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
		failCause(mock, managed.CauseStopButton)
		if err := srv.harnessInterrupt(id, managed.CauseStopButton); err == nil {
			t.Fatal("harnessInterrupt returned nil for a failed ESC")
		}
		why, pending, timer, _ := turnLimitState(srv, id)
		if why != "" || !pending || !timer {
			t.Fatalf("after a failed stop ESC: interruptedFor=%q limitPending=%v timer=%v, want \"\", true, true", why, pending, timer)
		}
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-1"))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want the held turn-limit ESC once the tool returned", c)
		}
	})
	t.Run("max_turns still enforced", func(t *testing.T) {
		_, mock, id, srv := startLimitTurnS(t, 2)
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "end_turn", textBlock("one")))
		failCause(mock, managed.CauseStopButton)
		if err := srv.harnessInterrupt(id, managed.CauseStopButton); err == nil {
			t.Fatal("harnessInterrupt returned nil for a failed ESC")
		}
		mock.EmitTranscriptLine(id, roundEntryLine("msg-2", "end_turn", textBlock("two")))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want a turn-limit ESC at max_turns after a failed stop", c)
		}
	})
}

// TestTeardownFailureRestoresTurn (#423 review round 1): when the teardown
// fails (resume returns 409 and the process keeps running) the turn was not
// torn down: its held limit and its interruptedFor come back, and a
// CLI-internal turn stays open.
func TestTeardownFailureRestoresTurn(t *testing.T) {
	t.Run("held limit is restored", func(t *testing.T) {
		_, mock, id, srv := startLimitTurnS(t, 1)
		mock.OnTeardown = func(string, time.Duration) error { return fmt.Errorf("process did not exit") }
		mock.EmitTranscriptLine(id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-1")))
		if err := srv.teardownSession(id, time.Second, managed.ShutdownReasonResume); err == nil {
			t.Fatal("teardownSession returned nil for a failed teardown")
		}
		why, pending, timer, _ := turnLimitState(srv, id)
		if why != "" || !pending || !timer {
			t.Fatalf("after a failed teardown: interruptedFor=%q limitPending=%v timer=%v, want \"\", true, true", why, pending, timer)
		}
		mock.EmitTranscriptLine(id, toolResultTranscriptLine("tu-1"))
		if c := mock.InterruptCausesCopy(); len(c) != 1 || c[0] != managed.CauseTurnLimit {
			t.Fatalf("causes = %v, want the held turn-limit ESC once the tool returned", c)
		}
	})
	t.Run("CLI-internal turn stays open", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		e.controllerTurn("start", "ctl-1")
		e.mock.OnTeardown = func(string, time.Duration) error { return fmt.Errorf("process did not exit") }
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		if err := e.srv.teardownSession(e.id, time.Second, managed.ShutdownReasonResume); err == nil {
			t.Fatal("teardownSession returned nil for a failed teardown")
		}
		why, _, _, closed := turnLimitState(e.srv, e.id)
		if why != "" || closed {
			t.Fatalf("after a failed teardown: interruptedFor=%q closed=%v, want \"\", false", why, closed)
		}
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "end_turn", textBlock("two")))
		e.stopHook()
		if got := e.waitContinuations(1); got[0] != 1 {
			t.Fatalf("continuations = %v, want [1]", got)
		}
	})
}

// TestCancelAndAbandonStopHoldTimer: dropping a held limit also stops its
// deadline timer, so whether it can fire rests on one rule, not three guards.
func TestCancelAndAbandonStopHoldTimer(t *testing.T) {
	drop := map[string]func(s *Server){
		"cancelTurnLimitFor":     func(s *Server) { s.cancelTurnLimitFor("s1", managed.CauseStopButton) },
		"abandonInteractiveTurn": func(s *Server) { s.abandonInteractiveTurn("s1", "kill") },
	}
	for name, f := range drop {
		t.Run(name, func(t *testing.T) {
			s := &Server{}
			turn := newInteractiveTurnState()
			turn.limitPending = true
			var fired atomic.Bool
			turn.limitTimer = time.AfterFunc(50*time.Millisecond, func() { fired.Store(true) })
			s.interactiveTurns.Store("s1", turn)
			f(s)
			turn.mu.Lock()
			timer := turn.limitTimer
			turn.mu.Unlock()
			if timer != nil {
				t.Fatal("limitTimer still set after the hold was dropped")
			}
			neverWithin(t, 150*time.Millisecond, "hold timer fired after the hold was dropped", fired.Load)
		})
	}
}

// TestExpireLimitHold pins expireLimitHold's guards on their own: a hold
// fires only while it is pending, current (gen), un-interrupted and its turn
// still open. close() alone also makes a pending hold unfireable.
func TestExpireLimitHold(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(turn *interactiveTurnState)
		want   bool
	}{
		{"pending current hold fires", func(*interactiveTurnState) {}, true},
		{"closed turn never fires", func(turn *interactiveTurnState) { turn.closed = true }, false},
		{"hold no longer pending", func(turn *interactiveTurnState) { turn.limitPending = false }, false},
		{"stale gen", func(turn *interactiveTurnState) { turn.limitGen = 2 }, false},
		{"interrupted otherwise", func(turn *interactiveTurnState) { turn.interruptedFor = "stop_button" }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			turn := newInteractiveTurnState()
			turn.limitPending = true
			turn.limitGen = 1
			turn.pendingToolIDs = map[string]bool{"tu-1": true}
			c.mutate(turn)
			before := turn.interruptedFor
			_, ids, ok := turn.expireLimitHold(1)
			if ok != c.want {
				t.Fatalf("expireLimitHold ok = %v, want %v", ok, c.want)
			}
			_, _, _, why := turn.snapshot()
			if c.want {
				if why != interruptedTurnLimit || !slices.Equal(ids, []string{"tu-1"}) {
					t.Fatalf("fired: interruptedFor=%q ids=%v, want max_turns [tu-1]", why, ids)
				}
			} else if why != before {
				t.Fatalf("interruptedFor = %q, want it left at %q", why, before)
			}
		})
	}
	t.Run("close() on a pending hold", func(t *testing.T) {
		turn := newInteractiveTurnState()
		turn.limitPending = true
		turn.limitGen = 1
		turn.limitTimer = time.AfterFunc(time.Hour, func() {})
		turn.close()
		turn.mu.Lock()
		pending, timer := turn.limitPending, turn.limitTimer
		turn.mu.Unlock()
		if pending || timer != nil {
			t.Fatalf("after close: limitPending=%v limitTimer set=%v, want false, false", pending, timer != nil)
		}
		if _, _, ok := turn.expireLimitHold(1); ok {
			t.Fatal("expireLimitHold fired for a closed turn")
		}
	})
}

// TestTurnLimitHoldDeadlineAutoContinues: the ESC sent by the hold deadline
// is a turn-limit stop like any other, so the turn auto-continues, on a
// controller turn (turn loop) and on a CLI-internal turn (the timer
// goroutine starts continueAfterInternalTurnLimit).
func TestTurnLimitHoldDeadlineAutoContinues(t *testing.T) {
	t.Run("controller turn", func(t *testing.T) {
		e := newInternalTurnEnv(t, 1)
		shortHoldMax(t)
		resp, err := sendMessage(e.ts, e.id, "do the work")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		waitForTranscriptFn(t, e.mock, e.id)
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("msg-1", "tool_use", toolUseBlock("tu-hung")))
		waitUntil(t, 2*time.Second, "turn-limit ESC after the hold deadline", func() bool {
			return slices.Contains(e.mock.InterruptCausesCopy(), managed.CauseTurnLimit)
		})
		e.mock.SignalStop(e.id)
		if p := e.waitPrompts(2); !strings.Contains(p[1], "Continue where you left off") {
			t.Fatalf("prompts = %v, want the auto-continue after the deadline ESC", p)
		}
		if got := e.waitContinuations(1); got[0] != 1 {
			t.Fatalf("continuations = %v, want [1]", got)
		}
	})
	t.Run("CLI-internal turn", func(t *testing.T) {
		e := newInternalTurnEnv(t, 2)
		shortHoldMax(t)
		e.controllerTurn("start", "ctl-1")
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-1", "end_turn", textBlock("one")))
		e.mock.EmitTranscriptLine(e.id, roundEntryLine("i-2", "tool_use", toolUseBlock("tu-hung")))
		waitUntil(t, 2*time.Second, "turn-limit ESC after the hold deadline", func() bool {
			return slices.Contains(e.mock.InterruptCausesCopy(), managed.CauseTurnLimit)
		})
		e.stopHook()
		if got := e.waitContinuations(1); len(got) != 1 || got[0] != 1 {
			t.Fatalf("continuations = %v, want one auto_continuing with count 1", got)
		}
		if p := e.waitPrompts(2); !strings.Contains(p[1], "Continue where you left off") {
			t.Fatalf("prompts = %v, want the internal turn's continuation", p)
		}
	})
}

// TestToolIDParsers: releasing a held ESC rests on these two parsers, so
// malformed or unusual entries must yield no ids instead of a wrong release.
func TestToolIDParsers(t *testing.T) {
	use := []struct {
		name, line string
		want       []string
	}{
		{"malformed JSON", `{"message":`, nil},
		{"string content", `{"message":{"content":"plain text"}}`, nil},
		{"no content", `{"message":{}}`, nil},
		{"mixed blocks", `{"message":{"content":[{"type":"text","text":"hi"},{"type":"tool_use","id":"a"},{"type":"thinking"}]}}`, []string{"a"}},
		{"empty id skipped", `{"message":{"content":[{"type":"tool_use","id":""},{"type":"tool_use","id":"b"}]}}`, []string{"b"}},
		{"several ids", `{"message":{"content":[{"type":"tool_use","id":"a"},{"type":"tool_use","id":"b"}]}}`, []string{"a", "b"}},
		{"tool_result is not a tool_use", `{"message":{"content":[{"type":"tool_result","tool_use_id":"a"}]}}`, nil},
	}
	for _, c := range use {
		t.Run("extractToolUseIDs/"+c.name, func(t *testing.T) {
			if got := extractToolUseIDs(c.line); !slices.Equal(got, c.want) {
				t.Fatalf("extractToolUseIDs = %v, want %v", got, c.want)
			}
		})
	}
	result := []struct {
		name, content string
		want          []string
	}{
		{"malformed JSON", `[{"type":`, nil},
		{"string content", `"plain text"`, nil},
		{"null", `null`, nil},
		{"mixed blocks", `[{"type":"text","text":"hi"},{"type":"tool_result","tool_use_id":"a","content":"ok"}]`, []string{"a"}},
		{"empty id skipped", `[{"type":"tool_result","tool_use_id":""},{"type":"tool_result","tool_use_id":"b"}]`, []string{"b"}},
		{"several ids", `[{"type":"tool_result","tool_use_id":"a"},{"type":"tool_result","tool_use_id":"b","is_error":true}]`, []string{"a", "b"}},
		{"tool_use is not a tool_result", `[{"type":"tool_use","id":"a"}]`, nil},
	}
	for _, c := range result {
		t.Run("toolResultIDs/"+c.name, func(t *testing.T) {
			if got := toolResultIDs(json.RawMessage(c.content)); !slices.Equal(got, c.want) {
				t.Fatalf("toolResultIDs = %v, want %v", got, c.want)
			}
		})
	}
}
