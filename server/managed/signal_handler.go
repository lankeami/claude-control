package managed

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"
)

// InterruptStatusTimeout is how long InterruptAgent waits, after signaling,
// for the agent's transcript to show activity. Overridden in tests.
var InterruptStatusTimeout = 500 * time.Millisecond

const interruptPollInterval = 25 * time.Millisecond

// interruptTailBytes bounds how much of the agent transcript is read when
// extracting the last tool call.
const interruptTailBytes = 256 * 1024

var (
	// ErrSessionNotRunning is returned when the session that owns the agent
	// has no live process to signal.
	ErrSessionNotRunning = errors.New("session not running")
)

// InterruptRequest is the HTTP request body for an agent interrupt.
type InterruptRequest struct {
	Reason string `json:"reason"` // "User triggered" | "timeout" | "explicit_mark"
}

// AgentStatus is the last-known state of an interrupted agent, derived from
// its transcript.
type AgentStatus struct {
	AgentID         string    `json:"agentId"`
	LastKnownStatus string    `json:"lastKnownStatus"`
	LastToolUseID   string    `json:"lastToolUseId,omitempty"`
	LastToolName    string    `json:"lastToolName,omitempty"`
	LastToolInput   string    `json:"lastToolInput,omitempty"`
	Timestamp       time.Time `json:"timestamp"`
	ResponseTimeMs  int       `json:"responseTimeMs"`
}

// InterruptResponse reports the outcome of an interrupt. Responded is false
// when the agent's transcript showed no activity within the timeout; the
// signal was still sent, so this is a soft condition, not an error.
type InterruptResponse struct {
	Interrupted    bool         `json:"interrupted"`
	SignalSent     string       `json:"signalSent"` // "ESC" (PTY) or "SIGINT" (process)
	Responded      bool         `json:"responded"`
	StatusResponse *AgentStatus `json:"statusResponse,omitempty"`
	// Scope is always "session": the interrupt stops the entire workflow turn,
	// not just the targeted agent.
	Scope string `json:"scope"`
}

// AgentSignaler is the subset of Manager used to deliver an interrupt to the
// session that hosts a workflow subagent.
type AgentSignaler interface {
	IsInteractiveRunning(sessionID string) bool
	InterruptInteractiveWithCause(sessionID string, cause HarnessCause) error
	IsRunning(sessionID string) bool
	Interrupt(sessionID string) error
}

// AgentInterruptTarget identifies one workflow subagent and where it lives.
type AgentInterruptTarget struct {
	SessionID   string
	RunID       string
	AgentID     string
	AgentStatus string // from WorkflowAgentStatus.Status
	RunDir      string // directory holding agent-<id>.jsonl; "" if unknown
}

// InterruptAgent signals the session hosting the agent and captures its
// last-known status from the agent transcript.
//
// Workflow subagents run inside their parent Claude Code process, so they
// have no PID of their own: the signal goes to the owning session (ESC for a
// PTY session, SIGINT for a print-mode process), which interrupts the
// in-flight turn and its subagents.
//
// The agent's own status is deliberately not checked: the journal can be stale
// (an agent shown as complete/pending may still be live), and the signal
// targets the whole session anyway. Only a session with no live process fails.
func InterruptAgent(sig AgentSignaler, t AgentInterruptTarget, reason string) (*InterruptResponse, error) {
	transcript := ""
	if t.RunDir != "" {
		transcript = filepath.Join(t.RunDir, "agent-"+t.AgentID+".jsonl")
	}
	baseline := fileSize(transcript)

	var signalName string
	var err error
	switch {
	case sig.IsInteractiveRunning(t.SessionID):
		signalName = "ESC"
		err = sig.InterruptInteractiveWithCause(t.SessionID, CauseWorkflowCancel)
	case sig.IsRunning(t.SessionID):
		signalName = "SIGINT"
		err = sig.Interrupt(t.SessionID)
	default:
		return nil, ErrSessionNotRunning
	}
	if err != nil {
		log.Printf("workflow %s agent %s: interrupt via %s failed: %v", t.RunID, t.AgentID, signalName, err)
		return nil, err
	}
	log.Printf("workflow %s agent %s: interrupt requested (%s), signal %s sent", t.RunID, t.AgentID, reason, signalName)

	start := time.Now()
	responded := false
	if transcript != "" {
		deadline := start.Add(InterruptStatusTimeout)
		for {
			if fileSize(transcript) > baseline {
				responded = true
				break
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(interruptPollInterval)
		}
	}
	elapsed := int(time.Since(start) / time.Millisecond)

	status := readAgentStatus(transcript, t.AgentID)
	status.ResponseTimeMs = elapsed
	if !responded {
		log.Printf("workflow %s agent %s: no status response within %dms", t.RunID, t.AgentID, elapsed)
	} else {
		log.Printf("workflow %s agent %s: status response in %dms", t.RunID, t.AgentID, elapsed)
	}
	return &InterruptResponse{
		Interrupted:    true,
		SignalSent:     signalName,
		Responded:      responded,
		StatusResponse: status,
		Scope:          "session",
	}, nil
}

func fileSize(path string) int64 {
	if path == "" {
		return 0
	}
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

// readAgentStatus derives last-known status from the tail of the agent
// transcript. Always returns a non-nil status; unreadable or empty
// transcripts yield "unknown".
func readAgentStatus(path, agentID string) *AgentStatus {
	st := &AgentStatus{AgentID: agentID, LastKnownStatus: "unknown", Timestamp: time.Now().UTC()}
	if path == "" {
		return st
	}
	f, err := os.Open(path)
	if err != nil {
		return st
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return st
	}
	offset := int64(0)
	if fi.Size() > interruptTailBytes {
		offset = fi.Size() - interruptTailBytes
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return st
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return st
	}
	lines := bytes.Split(data, []byte("\n"))
	if offset > 0 && len(lines) > 0 {
		lines = lines[1:] // first line is likely cut mid-record
	}

	resolved := map[string]bool{} // tool_use ids with a tool_result
	var lastTS time.Time
	type toolUse struct{ id, name, input string }
	var last *toolUse
	for _, line := range lines {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var entry struct {
			Timestamp string `json:"timestamp"`
			Message   struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &entry) != nil {
			continue
		}
		if ts, err := time.Parse(time.RFC3339, entry.Timestamp); err == nil {
			lastTS = ts
		}
		var blocks []struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
			ToolUseID string          `json:"tool_use_id"`
		}
		if json.Unmarshal(entry.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				last = &toolUse{id: b.ID, name: b.Name, input: string(b.Input)}
			case "tool_result":
				resolved[b.ToolUseID] = true
			}
		}
	}
	if !lastTS.IsZero() {
		st.Timestamp = lastTS
	}
	if last == nil {
		return st
	}
	st.LastToolUseID, st.LastToolName, st.LastToolInput = last.id, last.name, last.input
	if resolved[last.id] {
		st.LastKnownStatus = "after tool call: " + last.name
	} else {
		st.LastKnownStatus = "executing tool call: " + last.name
	}
	return st
}
