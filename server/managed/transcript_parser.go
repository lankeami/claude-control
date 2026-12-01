package managed

import (
	"bufio"
	"bytes"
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
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheWrite int `json:"cache_write"`
	CacheRead  int `json:"cache_read"`
}

// ParsedTranscript is the diagnostic view of one agent transcript.
type ParsedTranscript struct {
	AgentID     string              `json:"agent_id"`
	Label       string              `json:"label"`
	Phase       string              `json:"phase"`
	Status      string              `json:"status"`
	Tokens      TokenSummary        `json:"tokens"`
	Timing      TimingSummary       `json:"timing"`
	ToolCalls   []ToolCall          `json:"tool_calls"`
	Messages    []TranscriptMessage `json:"messages"`
	Errors      []ParsedError       `json:"errors"`
	ParseErrors []string            `json:"parse_errors"`
}

type TimingSummary struct {
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
	DurationMs  int64     `json:"duration_ms"`
}

type ToolCall struct {
	ToolUseID  string                 `json:"tool_use_id"`
	Tool       string                 `json:"tool"`
	Input      map[string]interface{} `json:"input"`
	Result     ToolResult             `json:"result"`
	DurationMs int64                  `json:"duration_ms"`
	TokensUsed TokenSummary           `json:"tokens_used"`
}

type ToolResult struct {
	Content string `json:"content"`
	IsError bool   `json:"is_error"`
}

type TranscriptMessage struct {
	UUID      string    `json:"uuid"`
	Timestamp time.Time `json:"timestamp"`
	Type      string    `json:"type"` // "user", "assistant"
	Content   string    `json:"content"`
	Model     string    `json:"model"`
}

type ParsedError struct {
	ToolUseID string `json:"tool_use_id"`
	Tool      string `json:"tool"`
	Message   string `json:"message"`
	Output    string `json:"output"`
}

// TranscriptParser parses a JSONL agent transcript from disk.
type TranscriptParser struct {
	filePath string
	parseLog []string
}

func NewTranscriptParser(filePath string) *TranscriptParser {
	return &TranscriptParser{filePath: filePath}
}

// Parse reads the transcript. Malformed content is recorded in ParseErrors and
// does not fail the parse. If the context expires (or the internal 3s safeguard
// trips) it returns the partial result parsed so far together with ctx.Err().
// A nil result is returned only when the file cannot be opened.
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
	tp.parseLog = res.ParseErrors
	if err != nil {
		log.Printf("workflow transcript %s parse aborted: %v (%d lines of partial data kept)", tp.filePath, err, len(res.Messages)+len(res.ToolCalls))
	}
	if len(res.ParseErrors) > 0 {
		log.Printf("workflow transcript %s parsed with %d parse errors", tp.filePath, len(tp.parseLog))
	}
	return res, err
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

// msgUsage tracks the max-per-field usage seen for one message.id. Claude Code
// can write several transcript entries for one API message and later entries
// may carry updated (larger) output_tokens, so the max is the final value.
type msgUsage struct {
	max     TokenSummary
	toolIdx int // index in ToolCalls of the first tool_use of this message, or -1
}

// parser holds mutable state for one parse.
type parser struct {
	out     *ParsedTranscript
	pending map[string]pendingTool
	seenIDs map[string]bool
	usage   map[string]*msgUsage
	minTS   time.Time
	maxTS   time.Time
}

// readLine reads one line without ever buffering more than max bytes. If the
// line is longer, the remainder is discarded and tooLong is true.
func readLine(br *bufio.Reader, max int) (line []byte, tooLong bool, err error) {
	for {
		chunk, e := br.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > max {
				tooLong = true
				line = nil
			} else {
				line = append(line, chunk...)
			}
		}
		if e == bufio.ErrBufferFull {
			continue
		}
		return line, tooLong, e
	}
}

func parseTranscriptReader(ctx context.Context, r io.Reader) (*ParsedTranscript, error) {
	p := &parser{
		out:     &ParsedTranscript{},
		pending: map[string]pendingTool{},
		seenIDs: map[string]bool{},
		usage:   map[string]*msgUsage{},
	}
	br := bufio.NewReaderSize(r, 64*1024)
	lineNo := 0
	var abortErr error
	for {
		if err := ctx.Err(); err != nil {
			abortErr = err
			p.out.ParseErrors = append(p.out.ParseErrors, fmt.Sprintf("parse aborted after line %d: %v", lineNo, err))
			break
		}
		line, tooLong, err := readLine(br, transcriptMaxLine)
		if len(line) > 0 || tooLong || err == nil {
			lineNo++
			if tooLong {
				p.out.ParseErrors = append(p.out.ParseErrors, fmt.Sprintf("line %d: exceeds max length, skipped", lineNo))
			} else if t := bytes.TrimSpace(line); len(t) > 0 {
				p.processLine(lineNo, t)
			}
		}
		if err != nil {
			if err != io.EOF {
				p.out.ParseErrors = append(p.out.ParseErrors, fmt.Sprintf("read error after line %d: %v", lineNo, err))
			}
			break
		}
	}
	p.finish(lineNo)
	return p.out, abortErr
}

// finish reports orphaned tool_uses (in transcript order) and computes timing.
func (p *parser) finish(lineNo int) {
	out := p.out
	for i, tc := range out.ToolCalls {
		if pt, ok := p.pending[tc.ToolUseID]; ok && tc.ToolUseID != "" && pt.idx == i {
			out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("tool_use %s (%s) has no result (incomplete transcript)", tc.ToolUseID, tc.Tool))
		}
	}
	if p.minTS.IsZero() {
		if lineNo > 0 {
			out.ParseErrors = append(out.ParseErrors, "no usable timestamps in transcript, timing unavailable")
		}
		return
	}
	out.Timing.StartedAt = p.minTS
	out.Timing.CompletedAt = p.maxTS
	if d := p.maxTS.Sub(p.minTS).Milliseconds(); d > 0 {
		out.Timing.DurationMs = d
	}
}

func (p *parser) errf(format string, args ...interface{}) {
	p.out.ParseErrors = append(p.out.ParseErrors, fmt.Sprintf(format, args...))
}

func (p *parser) processLine(n int, data []byte) {
	var l rawLine
	if err := json.Unmarshal(data, &l); err != nil {
		p.errf("line %d: %v (content: %s)", n, err, firstLine(string(data)))
		return
	}
	var ts time.Time
	if l.Timestamp != "" {
		if t, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
			ts = t
			if p.minTS.IsZero() || ts.Before(p.minTS) {
				p.minTS = ts
			}
			if ts.After(p.maxTS) {
				p.maxTS = ts
			}
		} else {
			p.errf("line %d: bad timestamp %q", n, l.Timestamp)
		}
	}

	switch l.Type {
	case "tool_use":
		p.startTool(n, l.ToolUseID, l.Tool, l.Input, ts)
	case "tool_result":
		p.finishTool(n, l.ToolUseID, contentText(l.Content), l.IsError || l.IsErrorSn, ts)
	case "user", "assistant":
		p.processMessage(n, l, ts)
	}
}

// recordUsage folds a message's usage into the totals using max-per-field per
// message.id, and returns the delta added to the totals.
func (p *parser) recordUsage(id string, u TokenSummary) (delta TokenSummary, st *msgUsage) {
	if id == "" {
		p.out.addTokens(u)
		return u, nil
	}
	st = p.usage[id]
	if st == nil {
		st = &msgUsage{toolIdx: -1}
		p.usage[id] = st
	}
	prev := st.max
	st.max = TokenSummary{
		Input:      maxInt(prev.Input, u.Input),
		Output:     maxInt(prev.Output, u.Output),
		CacheWrite: maxInt(prev.CacheWrite, u.CacheWrite),
		CacheRead:  maxInt(prev.CacheRead, u.CacheRead),
	}
	delta = TokenSummary{
		Input:      st.max.Input - prev.Input,
		Output:     st.max.Output - prev.Output,
		CacheWrite: st.max.CacheWrite - prev.CacheWrite,
		CacheRead:  st.max.CacheRead - prev.CacheRead,
	}
	p.out.addTokens(delta)
	return delta, st
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (out *ParsedTranscript) addTokens(t TokenSummary) {
	out.Tokens.Input += t.Input
	out.Tokens.Output += t.Output
	out.Tokens.CacheWrite += t.CacheWrite
	out.Tokens.CacheRead += t.CacheRead
}

func (tc *ToolCall) addTokens(t TokenSummary) {
	tc.TokensUsed.Input += t.Input
	tc.TokensUsed.Output += t.Output
	tc.TokensUsed.CacheWrite += t.CacheWrite
	tc.TokensUsed.CacheRead += t.CacheRead
}

func (p *parser) processMessage(n int, l rawLine, ts time.Time) {
	msg := TranscriptMessage{UUID: l.UUID, Timestamp: ts, Type: l.Type}
	var blocks []rawBlock
	var st *msgUsage
	var lineDelta TokenSummary

	if len(l.Message) > 0 {
		var m rawMessage
		if err := json.Unmarshal(l.Message, &m); err != nil {
			p.errf("line %d: malformed message object, tool calls and tokens on this line dropped: %v", n, err)
			return
		}
		msg.Model = m.Model
		if m.Usage != nil {
			lineDelta, st = p.recordUsage(m.ID, TokenSummary{Input: m.Usage.Input, Output: m.Usage.Output, CacheWrite: m.Usage.CacheWrite, CacheRead: m.Usage.CacheRead})
		}
		if len(m.Content) > 0 && m.Content[0] == '[' {
			if err := json.Unmarshal(m.Content, &blocks); err != nil {
				p.errf("line %d: malformed content array, partially decoded: %v", n, err)
			}
		} else {
			msg.Content = contentText(m.Content)
		}
	} else {
		msg.Content = contentText(l.Content)
	}

	var texts []string
	lineToolAttributed := false
	for _, b := range blocks {
		switch b.Type {
		case "text":
			texts = append(texts, b.Text)
		case "tool_use":
			idx := p.startTool(n, b.ID, b.Name, b.Input, ts)
			tc := &p.out.ToolCalls[idx]
			switch {
			case st != nil && st.toolIdx < 0:
				// First tool of this message.id: it takes all usage seen so far.
				st.toolIdx = idx
				tc.addTokens(st.max)
				lineToolAttributed = true
			case st == nil && !lineToolAttributed:
				tc.addTokens(lineDelta)
				lineToolAttributed = true
			}
		case "tool_result":
			p.finishTool(n, b.ToolUseID, contentText(b.Content), b.IsError, ts)
		}
	}
	// Later entries of an already-attributed message may raise usage; credit the delta to its tool.
	if st != nil && st.toolIdx >= 0 && !lineToolAttributed {
		p.out.ToolCalls[st.toolIdx].addTokens(lineDelta)
	}
	if len(texts) > 0 {
		msg.Content = strings.Join(texts, "\n")
	}
	if msg.Content != "" || len(blocks) == 0 {
		p.out.Messages = append(p.out.Messages, msg)
	}
}

func (p *parser) startTool(n int, id, tool string, input map[string]interface{}, ts time.Time) int {
	out := p.out
	out.ToolCalls = append(out.ToolCalls, ToolCall{ToolUseID: id, Tool: tool, Input: input})
	idx := len(out.ToolCalls) - 1
	switch {
	case id == "":
		p.errf("line %d: tool_use (%s) has no id, its result cannot be matched", n, tool)
	case p.seenIDs[id]:
		p.errf("line %d: duplicate tool_use id %q (%s)", n, id, tool)
	default:
		p.seenIDs[id] = true
		p.pending[id] = pendingTool{idx: idx, started: ts}
	}
	return idx
}

func (p *parser) finishTool(n int, id, content string, isErr bool, ts time.Time) {
	out := p.out
	pt, ok := p.pending[id]
	if !ok {
		p.errf("line %d: tool_result %q has no matching tool_use", n, id)
		return
	}
	delete(p.pending, id)
	tc := &out.ToolCalls[pt.idx]
	tc.Result = ToolResult{Content: content, IsError: isErr}
	if !pt.started.IsZero() && !ts.IsZero() && ts.After(pt.started) {
		tc.DurationMs = ts.Sub(pt.started).Milliseconds()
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
