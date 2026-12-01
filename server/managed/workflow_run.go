package managed

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// WorkflowRunPollInterval controls how often the workflow-run watcher scans
// for new run directories and journal appends. Overridden in tests.
var WorkflowRunPollInterval = 500 * time.Millisecond

// WorkflowRunStaleAfter is how long a run's journal (or, for a run dir with
// no journal yet, the dir itself) may go unmodified before an incomplete run
// is reported as "stale" instead of "running". Abandoned or killed workflows
// never write a final result, so without this they'd show as running forever.
var WorkflowRunStaleAfter = 10 * time.Minute

// WorkflowAgentStatus is the derived state of one subagent in a Workflow
// tool run.
type WorkflowAgentStatus struct {
	ID          string          `json:"id"`
	Label       string          `json:"label,omitempty"`
	Description string          `json:"description,omitempty"`
	Phase       string          `json:"phase,omitempty"`
	AgentType   string          `json:"agent_type,omitempty"`
	Status      string          `json:"status"` // "pending" | "running" | "complete"
	Result      json.RawMessage `json:"result,omitempty"`

	// Card summary data. ToolsUsed comes from the journal result entry (empty,
	// non-nil slice for a completed agent that used no tools); TokenCount and
	// TimingMs are derived from the agent's transcript and are absent/zero
	// when no transcript exists yet.
	ToolsUsed  []string      `json:"tools_used,omitempty"`
	TokenCount *TokenSummary `json:"token_count,omitempty"`
	TimingMs   int64         `json:"timing_ms,omitempty"`
}

// WorkflowRunSnapshot is the full state of one Workflow tool run, emitted on
// every observed change. Shapes match what the web UI renders from the
// per-session SSE stream.
type WorkflowRunSnapshot struct {
	Type   string                `json:"type"` // always "workflow_run"
	RunID  string                `json:"run_id"`
	Status string                `json:"status"` // "running" | "completed" | "stale"
	Agents []WorkflowAgentStatus `json:"agents"`
}

// WorkflowsDirForTranscript maps a session transcript JSONL path to the
// sidecar directory where the Claude Code Workflow tool writes per-run
// subagent transcripts and journals.
func WorkflowsDirForTranscript(transcriptPath string) string {
	base := strings.TrimSuffix(transcriptPath, ".jsonl")
	return filepath.Join(base, "subagents", "workflows")
}

// WatchWorkflowRuns polls workflowsDir for Workflow tool run directories and
// emits a full WorkflowRunSnapshot whenever a run's derived state changes.
// Tolerates the directory not existing yet (nothing has run). Blocks until
// ctx is done; callers run it on a goroutine.
func WatchWorkflowRuns(ctx context.Context, workflowsDir string, emit func(WorkflowRunSnapshot)) {
	lastEmitted := map[string]string{} // runID -> serialized last snapshot
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(WorkflowRunPollInterval):
		}

		entries, err := os.ReadDir(workflowsDir)
		if err != nil {
			continue // dir doesn't exist yet, or transient error — keep polling
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			runID := e.Name()
			snap := readWorkflowRun(filepath.Join(workflowsDir, runID), runID)
			key, err := json.Marshal(snap)
			if err != nil {
				continue
			}
			if lastEmitted[runID] == string(key) {
				continue
			}
			lastEmitted[runID] = string(key)
			emit(snap)
		}
	}
}

// readWorkflowRun derives the current snapshot for one run directory.
func readWorkflowRun(runDir, runID string) WorkflowRunSnapshot {
	agents := readWorkflowAgents(runDir)
	status := "running"
	if len(agents) > 0 {
		status = "completed"
		for _, a := range agents {
			if a.Status != "complete" {
				status = "running"
				break
			}
		}
	}
	if status == "running" && workflowRunStale(runDir) {
		status = "stale"
	}
	if agents == nil {
		agents = []WorkflowAgentStatus{}
	}
	return WorkflowRunSnapshot{
		Type:   "workflow_run",
		RunID:  runID,
		Status: status,
		Agents: agents,
	}
}

// workflowRunStale reports whether an incomplete run has gone quiet for
// longer than WorkflowRunStaleAfter. The journal's mtime is the liveness
// signal (every agent start/result appends to it); a run dir without a
// journal yet falls back to the dir's own mtime so zero-agent runs can't
// report running indefinitely.
func workflowRunStale(runDir string) bool {
	fi, err := os.Stat(filepath.Join(runDir, "journal.jsonl"))
	if err != nil {
		fi, err = os.Stat(runDir)
		if err != nil {
			return false
		}
	}
	return time.Since(fi.ModTime()) > WorkflowRunStaleAfter
}

// workflowJournalEntry is a tolerant parse of one journal.jsonl line.
type workflowJournalEntry struct {
	Type    string          `json:"type"`
	AgentID string          `json:"agentId"`
	Label   string          `json:"label"`
	Phase   string          `json:"phase"`
	Result  json.RawMessage `json:"result"`

	ToolsUsed []string `json:"toolsUsed"`
}

// readWorkflowAgents derives per-agent status from the run's journal.jsonl.
// The journal is tiny (one started + one result line per stage), so it is
// re-read whole on each change instead of tailed incrementally. A trailing
// line without a newline is a write caught mid-append — skipped now, parsed
// on the next poll. Unknown or unparseable lines are skipped, never fatal.
func readWorkflowAgents(runDir string) []WorkflowAgentStatus {
	data, err := os.ReadFile(filepath.Join(runDir, "journal.jsonl"))
	if err != nil {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	if !strings.HasSuffix(string(data), "\n") && len(lines) > 0 {
		lines = lines[:len(lines)-1] // drop trailing partial line
	}

	var agents []WorkflowAgentStatus
	index := map[string]int{} // agentID -> position in agents
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var entry workflowJournalEntry
		if json.Unmarshal([]byte(line), &entry) != nil || entry.AgentID == "" {
			continue
		}
		switch entry.Type {
		case "started":
			if _, ok := index[entry.AgentID]; !ok {
				index[entry.AgentID] = len(agents)
				agents = append(agents, WorkflowAgentStatus{
					ID:     entry.AgentID,
					Label:  entry.Label,
					Phase:  entry.Phase,
					Status: "running",
				})
			}
		case "result":
			i, ok := index[entry.AgentID]
			if !ok {
				i = len(agents)
				index[entry.AgentID] = i
				agents = append(agents, WorkflowAgentStatus{ID: entry.AgentID})
			}
			agents[i].Status = "complete"
			agents[i].Result = entry.Result
			agents[i].ToolsUsed = entry.ToolsUsed
			if agents[i].ToolsUsed == nil {
				agents[i].ToolsUsed = []string{}
			}
		}
	}

	// Agents with a meta file but no journal entry yet were spawned but
	// haven't reported — surface them as pending, after journal-ordered ones.
	entries, err := os.ReadDir(runDir)
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".meta.json") {
				continue
			}
			id := strings.TrimSuffix(strings.TrimPrefix(name, "agent-"), ".meta.json")
			if _, ok := index[id]; !ok {
				index[id] = len(agents)
				agents = append(agents, WorkflowAgentStatus{ID: id, Status: "pending"})
			}
		}
	}

	for i := range agents {
		meta := readAgentMeta(runDir, agents[i].ID)
		agents[i].AgentType = meta.AgentType
		agents[i].Description = meta.Description
		if agents[i].Label == "" {
			agents[i].Label = meta.Description
		}
		if agents[i].Label == "" {
			agents[i].Label = readAgentLabel(runDir, agents[i].ID)
		}
		if agents[i].Phase == "" {
			agents[i].Phase = meta.WorkflowPhase
		}
		agents[i].TokenCount, agents[i].TimingMs = readAgentTranscriptSummary(runDir, agents[i].ID)
	}
	return agents
}

// transcriptSummary is the cached result of summarizing one transcript.
type transcriptSummary struct {
	size    int64
	modTime time.Time
	tokens  *TokenSummary
	timing  int64
}

// transcriptSummaryCache avoids re-parsing unchanged transcripts on every
// watcher poll. Keyed by transcript path; entries are validated by size+mtime.
var transcriptSummaryCache sync.Map

// readAgentTranscriptSummary sums token usage and computes elapsed time
// (first to last entry timestamp) from the agent's transcript. Tolerates a
// missing, empty, partially written, or malformed transcript: unparseable
// lines are skipped and a missing file yields (nil, 0).
//
// Claude Code writes one transcript entry per content block, repeating the
// same message.id and usage on each, so usage is counted once per message id.
func readAgentTranscriptSummary(runDir, agentID string) (*TokenSummary, int64) {
	path := filepath.Join(runDir, "agent-"+agentID+".jsonl")
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0
	}
	if v, ok := transcriptSummaryCache.Load(path); ok {
		c := v.(transcriptSummary)
		if c.size == fi.Size() && c.modTime.Equal(fi.ModTime()) {
			return c.tokens, c.timing
		}
	}
	f, err := os.Open(path)
	if err != nil {
		log.Printf("workflow %s agent %s: open transcript: %v", filepath.Base(runDir), agentID, err)
		return nil, 0
	}
	defer f.Close()

	type usage struct {
		Input         int `json:"input_tokens"`
		Output        int `json:"output_tokens"`
		CacheRead     int `json:"cache_read_input_tokens"`
		CacheCreation int `json:"cache_creation_input_tokens"`
	}
	byMsg := map[string]usage{}
	var first, last time.Time
	reader := bufio.NewReaderSize(f, 64*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' { // skip trailing partial line
			var e struct {
				Timestamp string `json:"timestamp"`
				Message   struct {
					ID    string `json:"id"`
					Usage *usage `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &e) == nil {
				if ts, perr := time.Parse(time.RFC3339Nano, e.Timestamp); perr == nil {
					if first.IsZero() || ts.Before(first) {
						first = ts
					}
					if ts.After(last) {
						last = ts
					}
				}
				if e.Message.Usage != nil && e.Message.ID != "" {
					byMsg[e.Message.ID] = *e.Message.Usage // later entries carry final output_tokens
				}
			}
		}
		if err != nil {
			break
		}
	}

	var tokens *TokenSummary
	if len(byMsg) > 0 {
		tokens = &TokenSummary{}
		for _, u := range byMsg {
			tokens.Input += u.Input
			tokens.Output += u.Output
			tokens.CacheRead += u.CacheRead
			tokens.CacheWrite += u.CacheCreation
		}
	}
	var timing int64
	if !first.IsZero() && last.After(first) {
		timing = last.Sub(first).Milliseconds()
	}
	transcriptSummaryCache.Store(path, transcriptSummary{fi.Size(), fi.ModTime(), tokens, timing})
	return tokens, timing
}

type agentMeta struct {
	AgentType     string `json:"agentType"`
	Description   string `json:"description"`
	WorkflowPhase string `json:"workflowPhase"`
}

func readAgentMeta(runDir, agentID string) agentMeta {
	data, err := os.ReadFile(filepath.Join(runDir, "agent-"+agentID+".meta.json"))
	if err != nil {
		return agentMeta{}
	}
	var meta agentMeta
	json.Unmarshal(data, &meta)
	return meta
}

const workflowAgentLabelMax = 120

// readAgentLabel derives a human-readable stage label from the first line of
// the agent's transcript — the prompt the workflow script gave it. Only a
// bounded prefix of the file is read; the label is the prompt's first line,
// truncated.
func readAgentLabel(runDir, agentID string) string {
	f, err := os.Open(filepath.Join(runDir, "agent-"+agentID+".jsonl"))
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 16*1024)
	n, _ := f.Read(buf)
	if n == 0 {
		return ""
	}
	line := buf[:n]
	if idx := bytes.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	var entry struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &entry) != nil {
		return ""
	}
	text := extractPromptText(entry.Message.Content)
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	text = strings.TrimSpace(text)
	if runes := []rune(text); len(runes) > workflowAgentLabelMax {
		text = string(runes[:workflowAgentLabelMax]) + "…"
	}
	return text
}

// extractPromptText handles both content shapes: a plain string or an array
// of content blocks with text fields.
func extractPromptText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "text" && b.Text != "" {
				return b.Text
			}
		}
	}
	return ""
}
