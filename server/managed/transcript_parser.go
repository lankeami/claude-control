package managed

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"
)

const (
	transcriptParseTimeout = 3 * time.Second
	transcriptWarnSize     = 5 * 1024 * 1024
	transcriptMaxLine      = 16 * 1024 * 1024
)

// TokenSummary is the summed token usage of one agent or tool call.
type TokenSummary struct {
	Input      int
	Output     int
	CacheWrite int
	CacheRead  int
}

// ParsedTranscript is the diagnostic view of one agent transcript.
type ParsedTranscript struct {
	AgentID     string
	Label       string
	Phase       string
	Status      string
	Tokens      TokenSummary
	Timing      TimingSummary
	ToolCalls   []ToolCall
	Messages    []TranscriptMessage
	Errors      []ParsedError
	ParseErrors []string
}

type TimingSummary struct {
	StartedAt   time.Time
	CompletedAt time.Time
	DurationMs  int64
}

type ToolCall struct {
	ToolUseID  string
	Tool       string
	Input      map[string]interface{}
	Result     ToolResult
	DurationMs int64
	TokensUsed TokenSummary
}

type ToolResult struct {
	Content string
	IsError bool
}

type TranscriptMessage struct {
	UUID      string
	Timestamp time.Time
	Type      string // "user", "assistant"
	Content   string
	Model     string
}

type ParsedError struct {
	ToolUseID string
	Tool      string
	Message   string
	Output    string
}

// TranscriptParser parses a JSONL agent transcript from disk.
type TranscriptParser struct {
	filePath string
	parseLog []string
}

func NewTranscriptParser(filePath string) *TranscriptParser {
	return &TranscriptParser{filePath: filePath}
}

// Parse reads the transcript. It returns ctx.Err() (e.g. context.DeadlineExceeded)
// if the context expires or the internal 3s safeguard trips. Malformed lines are
// recorded in ParseErrors and do not fail the parse.
func (tp *TranscriptParser) Parse(ctx context.Context) (*ParsedTranscript, error) {
	f, err := os.Open(tp.filePath)
	if err != nil {
		return nil, fmt.Errorf("open transcript: %w", err)
	}
	defer f.Close()

	if st, err := f.Stat(); err == nil && st.Size() > transcriptWarnSize {
		log.Printf("workflow transcript %s is large (%d bytes), parsing may be slow", tp.filePath, st.Size())
	}

	ctx, cancel := context.WithTimeout(ctx, transcriptParseTimeout)
	defer cancel()

	res, err := parseTranscriptReader(ctx, f)
	if err != nil {
		log.Printf("workflow transcript %s parse aborted: %v", tp.filePath, err)
		return nil, err
	}
	tp.parseLog = res.ParseErrors
	return res, nil
}

// parseTranscriptString parses an in-memory transcript (used by tests).
func parseTranscriptString(s string) (*ParsedTranscript, error) {
	return parseTranscriptReader(context.Background(), strings.NewReader(s))
}

type rawLine struct {
	Type      string          `json:"type"`
	UUID      string          `json:"uuid"`
	Timestamp string          `json:"timestamp"`
	Message   json.RawMessage `json:"message"`
	// Flat (simplified) tool entries.
	ToolUseID string                 `json:"toolUseId"`
	Tool      string                 `json:"tool"`
	Input     map[string]interface{} `json:"input"`
	Content   json.RawMessage        `json:"content"`
	IsError   bool                   `json:"isError"`
	IsErrorSn bool                   `json:"is_error"`
}

type rawMessage struct {
	ID      string          `json:"id"`
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
	Usage   *struct {
		Input      int `json:"input_tokens"`
		Output     int `json:"output_tokens"`
		CacheWrite int `json:"cache_creation_input_tokens"`
		CacheRead  int `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

type rawBlock struct {
	Type      string                 `json:"type"`
	Text      string                 `json:"text"`
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Input     map[string]interface{} `json:"input"`
	ToolUseID string                 `json:"tool_use_id"`
	Content   json.RawMessage        `json:"content"`
	IsError   bool                   `json:"is_error"`
}

type pendingTool struct {
	idx     int
	started time.Time
}

func parseTranscriptReader(ctx context.Context, r io.Reader) (*ParsedTranscript, error) {
	out := &ParsedTranscript{}
	pending := map[string]pendingTool{}
	seenUsage := map[string]bool{}
	var first, last time.Time

	br := bufio.NewReaderSize(r, 64*1024)
	lineNo := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := br.ReadBytes('\n')
		if len(line) > transcriptMaxLine {
			out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("line %d: exceeds max length, skipped", lineNo+1))
			line = nil
		}
		if len(line) > 0 {
			lineNo++
			if t := strings.TrimSpace(string(line)); t != "" {
				ts := out.processLine(lineNo, []byte(t), pending, seenUsage)
				if !ts.IsZero() {
					if first.IsZero() {
						first = ts
					}
					last = ts
				}
			}
		}
		if err != nil {
			if err != io.EOF {
				out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("read error after line %d: %v", lineNo, err))
			}
			break
		}
	}

	for id, p := range pending {
		out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("tool_use %s (%s) has no result (incomplete transcript)", id, out.ToolCalls[p.idx].Tool))
	}

	out.Timing.StartedAt = first
	out.Timing.CompletedAt = last
	if !first.IsZero() {
		out.Timing.DurationMs = last.Sub(first).Milliseconds()
	}
	if len(out.ParseErrors) > 0 {
		log.Printf("workflow transcript parsed with %d parse errors", len(out.ParseErrors))
	}
	return out, nil
}

func (out *ParsedTranscript) addTokens(t TokenSummary) {
	out.Tokens.Input += t.Input
	out.Tokens.Output += t.Output
	out.Tokens.CacheWrite += t.CacheWrite
	out.Tokens.CacheRead += t.CacheRead
}

func (out *ParsedTranscript) processLine(n int, data []byte, pending map[string]pendingTool, seenUsage map[string]bool) time.Time {
	var l rawLine
	if err := json.Unmarshal(data, &l); err != nil {
		out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("line %d: %v (content: %s)", n, err, firstLine(string(data))))
		return time.Time{}
	}
	var ts time.Time
	if l.Timestamp != "" {
		if t, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
			ts = t
		} else {
			out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("line %d: bad timestamp %q", n, l.Timestamp))
		}
	}

	switch l.Type {
	case "tool_use":
		out.startTool(l.ToolUseID, l.Tool, l.Input, ts, TokenSummary{}, pending)
	case "tool_result":
		out.finishTool(l.ToolUseID, contentText(l.Content), l.IsError || l.IsErrorSn, ts, pending)
	case "user", "assistant":
		out.processMessage(l, ts, pending, seenUsage)
	}
	return ts
}

func (out *ParsedTranscript) processMessage(l rawLine, ts time.Time, pending map[string]pendingTool, seenUsage map[string]bool) {
	msg := TranscriptMessage{UUID: l.UUID, Timestamp: ts, Type: l.Type}
	var usage TokenSummary
	var blocks []rawBlock

	if len(l.Message) > 0 {
		var m rawMessage
		if err := json.Unmarshal(l.Message, &m); err == nil {
			msg.Model = m.Model
			if m.Usage != nil && (m.ID == "" || !seenUsage[m.ID]) {
				if m.ID != "" {
					seenUsage[m.ID] = true
				}
				usage = TokenSummary{Input: m.Usage.Input, Output: m.Usage.Output, CacheWrite: m.Usage.CacheWrite, CacheRead: m.Usage.CacheRead}
				out.addTokens(usage)
			}
			if len(m.Content) > 0 && m.Content[0] == '[' {
				_ = json.Unmarshal(m.Content, &blocks)
			} else {
				msg.Content = contentText(m.Content)
			}
		}
	} else {
		msg.Content = contentText(l.Content)
	}

	var texts []string
	firstTool := true
	for _, b := range blocks {
		switch b.Type {
		case "text":
			texts = append(texts, b.Text)
		case "tool_use":
			tu := TokenSummary{}
			if firstTool { // attribute the turn's usage to its first tool call
				tu = usage
				firstTool = false
			}
			out.startTool(b.ID, b.Name, b.Input, ts, tu, pending)
		case "tool_result":
			out.finishTool(b.ToolUseID, contentText(b.Content), b.IsError, ts, pending)
		}
	}
	if len(texts) > 0 {
		msg.Content = strings.Join(texts, "\n")
	}
	if msg.Content != "" || len(blocks) == 0 {
		out.Messages = append(out.Messages, msg)
	}
}

func (out *ParsedTranscript) startTool(id, tool string, input map[string]interface{}, ts time.Time, tok TokenSummary, pending map[string]pendingTool) {
	out.ToolCalls = append(out.ToolCalls, ToolCall{ToolUseID: id, Tool: tool, Input: input, TokensUsed: tok})
	if id != "" {
		pending[id] = pendingTool{idx: len(out.ToolCalls) - 1, started: ts}
	}
}

func (out *ParsedTranscript) finishTool(id, content string, isErr bool, ts time.Time, pending map[string]pendingTool) {
	p, ok := pending[id]
	if !ok {
		out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("tool_result %q has no matching tool_use", id))
		return
	}
	delete(pending, id)
	tc := &out.ToolCalls[p.idx]
	tc.Result = ToolResult{Content: content, IsError: isErr}
	if !p.started.IsZero() && !ts.IsZero() && ts.After(p.started) {
		tc.DurationMs = ts.Sub(p.started).Milliseconds()
	}
	if isErr {
		out.Errors = append(out.Errors, ParsedError{ToolUseID: id, Tool: tc.Tool, Message: firstLine(content), Output: content})
	}
}

// contentText flattens a JSON content value (string or array of text blocks).
func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var blocks []rawBlock
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var parts []string
		for _, b := range blocks {
			if b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return string(raw)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
