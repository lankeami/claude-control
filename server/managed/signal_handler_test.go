package managed

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeSignaler struct {
	interactive bool
	process     bool
	esc, intr   int
	causes      []HarnessCause
	err         error
	onSignal    func()
}

func (f *fakeSignaler) IsInteractiveRunning(string) bool { return f.interactive }
func (f *fakeSignaler) IsRunning(string) bool            { return f.process }
func (f *fakeSignaler) InterruptInteractiveWithCause(_ string, cause HarnessCause) error {
	f.esc++
	f.causes = append(f.causes, cause)
	if f.onSignal != nil {
		f.onSignal()
	}
	return f.err
}
func (f *fakeSignaler) Interrupt(string) error {
	f.intr++
	if f.onSignal != nil {
		f.onSignal()
	}
	return f.err
}

const toolUseLine = `{"timestamp":"2026-11-24T04:15:32Z","message":{"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"find . | head"}}]}}` + "\n"

func writeAgentTranscript(t *testing.T, content string) (runDir, path string) {
	t.Helper()
	runDir = t.TempDir()
	path = filepath.Join(runDir, "agent-a1.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString(s)
}

func target(runDir, status string) AgentInterruptTarget {
	return AgentInterruptTarget{SessionID: "s1", RunID: "r1", AgentID: "a1", AgentStatus: status, RunDir: runDir}
}

func TestInterruptRunningAgent(t *testing.T) {
	runDir, path := writeAgentTranscript(t, toolUseLine)
	sig := &fakeSignaler{interactive: true}
	// Agent "responds" by appending to its transcript when signaled.
	sig.onSignal = func() {
		go func() {
			time.Sleep(50 * time.Millisecond)
			appendTo(t, path, `{"timestamp":"2026-11-24T04:15:33Z","message":{"content":[{"type":"text","text":"interrupted"}]}}`+"\n")
		}()
	}

	res, err := InterruptAgent(sig, target(runDir, "running"), "User triggered")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Interrupted || res.SignalSent != "ESC" || sig.esc != 1 {
		t.Fatalf("unexpected result %+v esc=%d", res, sig.esc)
	}
	if len(sig.causes) != 1 || sig.causes[0] != CauseWorkflowCancel {
		t.Fatalf("harness causes = %v, want [%s]", sig.causes, CauseWorkflowCancel)
	}
	if !res.Responded || res.StatusResponse == nil {
		t.Fatalf("expected responded with status, got %+v", res)
	}
	st := res.StatusResponse
	if st.LastToolName != "Bash" || st.LastToolUseID != "toolu_1" || st.LastKnownStatus != "executing tool call: Bash" {
		t.Errorf("bad status: %+v", st)
	}
	if !strings.Contains(st.LastToolInput, "find .") {
		t.Errorf("bad tool input: %q", st.LastToolInput)
	}
	if st.ResponseTimeMs >= 1000 {
		t.Errorf("response time %dms too slow", st.ResponseTimeMs)
	}
}

func TestInterruptStaleAgent(t *testing.T) {
	// Stale run: agent still journaled "running" but transcript is silent.
	old := InterruptStatusTimeout
	InterruptStatusTimeout = 100 * time.Millisecond
	defer func() { InterruptStatusTimeout = old }()

	runDir, _ := writeAgentTranscript(t, toolUseLine)
	sig := &fakeSignaler{process: true}

	res, err := InterruptAgent(sig, target(runDir, "running"), "timeout")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Interrupted || res.SignalSent != "SIGINT" || sig.intr != 1 {
		t.Fatalf("unexpected result %+v", res)
	}
	if res.Responded {
		t.Error("silent agent should report Responded=false (soft timeout)")
	}
	if res.StatusResponse == nil || res.StatusResponse.LastToolName != "Bash" {
		t.Errorf("expected last-known status from transcript, got %+v", res.StatusResponse)
	}
}

func TestInterruptNonRunningAgentStillSignals(t *testing.T) {
	for _, status := range []string{"complete", "pending", ""} {
		sig := &fakeSignaler{interactive: true}
		res, err := InterruptAgent(sig, target("", status), "User triggered")
		if err != nil {
			t.Fatalf("status %q: unexpected error %v", status, err)
		}
		if sig.esc != 1 || res.Scope != "session" {
			t.Errorf("status %q: expected signal and session scope, got esc=%d res=%+v", status, sig.esc, res)
		}
	}
}

func TestInterruptSessionNotRunning(t *testing.T) {
	_, err := InterruptAgent(&fakeSignaler{}, target("", "running"), "User triggered")
	if !errors.Is(err, ErrSessionNotRunning) {
		t.Fatalf("expected ErrSessionNotRunning, got %v", err)
	}
}

func TestInterruptSignalError(t *testing.T) {
	sig := &fakeSignaler{interactive: true, err: errors.New("pty closed")}
	if _, err := InterruptAgent(sig, target("", "running"), "x"); err == nil {
		t.Fatal("expected signal error to propagate")
	}
}

func TestReadAgentStatusResolvedTool(t *testing.T) {
	_, path := writeAgentTranscript(t, toolUseLine+
		`{"timestamp":"2026-11-24T04:15:40Z","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]}}`+"\nnot json\n")
	st := readAgentStatus(path, "a1")
	if st.LastKnownStatus != "after tool call: Bash" {
		t.Errorf("got %q", st.LastKnownStatus)
	}
	if st.Timestamp.Format(time.RFC3339) != "2026-11-24T04:15:40Z" {
		t.Errorf("timestamp %v", st.Timestamp)
	}
	if got := readAgentStatus(filepath.Join(t.TempDir(), "missing.jsonl"), "a1"); got.LastKnownStatus != "unknown" {
		t.Errorf("missing file: %q", got.LastKnownStatus)
	}
}
