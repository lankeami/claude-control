package managed

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseBasicTranscript(t *testing.T) {
	transcript := `{"type":"user","timestamp":"2026-11-24T03:49:51.129Z","message":{"content":"init"}}
{"type":"assistant","timestamp":"2026-11-24T03:49:52.000Z","message":{"content":"response","stop_reason":"tool_use"}}
{"type":"tool_use","toolUseId":"t1","tool":"Bash","input":{"command":"echo test"}}
{"type":"tool_result","toolUseId":"t1","content":"test","isError":false}
`
	result, err := parseTranscriptString(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.ToolCalls) != 1 {
		t.Fatalf("want 1 tool call, got %d", len(result.ToolCalls))
	}
	tc := result.ToolCalls[0]
	if tc.Tool != "Bash" || tc.Input["command"] != "echo test" || tc.Result.Content != "test" {
		t.Errorf("unexpected tool call: %+v", tc)
	}
	if len(result.ParseErrors) != 0 {
		t.Errorf("unexpected parse errors: %v", result.ParseErrors)
	}
	if len(result.Messages) != 2 || result.Messages[1].Content != "response" {
		t.Errorf("unexpected messages: %+v", result.Messages)
	}
	if result.Timing.DurationMs != 871 {
		t.Errorf("duration = %d, want 871", result.Timing.DurationMs)
	}
}

func TestParseMalformedTranscript(t *testing.T) {
	transcript := `{"type":"user","content":"valid"}
{"type":"assistant","content":invalid json
{"type":"tool_use","toolUseId":"t1","tool":"Bash"}
`
	result, err := parseTranscriptString(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.ParseErrors) < 1 || !strings.Contains(result.ParseErrors[0], "invalid json") {
		t.Errorf("parse errors = %v", result.ParseErrors)
	}
	if len(result.Messages) != 1 {
		t.Errorf("valid line should still be parsed, got %+v", result.Messages)
	}
}

func TestParseNativeFormatTokensAndErrors(t *testing.T) {
	transcript := `{"type":"assistant","uuid":"a1","timestamp":"2026-11-24T03:00:00.000Z","message":{"id":"m1","model":"claude-x","usage":{"input_tokens":10,"output_tokens":5,"cache_creation_input_tokens":2,"cache_read_input_tokens":3},"content":[{"type":"text","text":"hi"},{"type":"tool_use","id":"tu1","name":"Read","input":{"file_path":"/x"}}]}}
{"type":"assistant","uuid":"a2","timestamp":"2026-11-24T03:00:01.000Z","message":{"id":"m1","model":"claude-x","usage":{"input_tokens":10,"output_tokens":5,"cache_creation_input_tokens":2,"cache_read_input_tokens":3},"content":[{"type":"tool_use","id":"tu2","name":"Bash","input":{}}]}}
{"type":"user","uuid":"u1","timestamp":"2026-11-24T03:00:02.000Z","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":"boom\nmore","is_error":true},{"type":"tool_result","tool_use_id":"tu2","content":[{"type":"text","text":"ok"}]}]}}
{"type":"assistant","timestamp":"2026-11-24T03:00:03.000Z","message":{"id":"m2","content":"done"}}
`
	r, err := parseTranscriptString(transcript)
	if err != nil {
		t.Fatal(err)
	}
	want := TokenSummary{Input: 10, Output: 5, CacheWrite: 2, CacheRead: 3}
	if r.Tokens != want {
		t.Errorf("tokens = %+v, want %+v (deduped by message id)", r.Tokens, want)
	}
	if len(r.ToolCalls) != 2 || r.ToolCalls[0].TokensUsed != want {
		t.Fatalf("tool calls: %+v", r.ToolCalls)
	}
	if r.ToolCalls[0].DurationMs != 2000 || r.ToolCalls[1].Result.Content != "ok" {
		t.Errorf("unexpected: %+v", r.ToolCalls)
	}
	if len(r.Errors) != 1 || r.Errors[0].Tool != "Read" || r.Errors[0].Message != "boom" {
		t.Errorf("errors: %+v", r.Errors)
	}
	if r.Timing.DurationMs != 3000 {
		t.Errorf("duration = %d", r.Timing.DurationMs)
	}
	if len(r.ParseErrors) != 0 {
		t.Errorf("parse errors: %v", r.ParseErrors)
	}
}

func TestParseOrphansSurfaced(t *testing.T) {
	r, err := parseTranscriptString(`{"type":"tool_use","toolUseId":"t1","tool":"Bash"}
{"type":"tool_result","toolUseId":"zz","content":"x"}
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ParseErrors) != 2 {
		t.Errorf("want 2 parse errors, got %v", r.ParseErrors)
	}
}

func TestParseFileAndTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-1.jsonl")
	var sb strings.Builder
	for i := 0; i < 2000; i++ {
		sb.WriteString(`{"type":"user","message":{"content":"x"}}` + "\n")
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	tp := NewTranscriptParser(path)

	r, err := tp.Parse(context.Background())
	if err != nil || len(r.Messages) != 2000 {
		t.Fatalf("err=%v msgs=%d", err, len(r.Messages))
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	if _, err := tp.Parse(ctx); err != context.DeadlineExceeded {
		t.Errorf("err = %v, want DeadlineExceeded", err)
	}

	if _, err := NewTranscriptParser(path + ".missing").Parse(context.Background()); err == nil {
		t.Error("expected error for missing file")
	}
}

func TestParseLargeTranscriptSpeed(t *testing.T) {
	line := `{"type":"assistant","timestamp":"2026-11-24T03:00:00.000Z","message":{"id":"m","usage":{"input_tokens":1},"content":"` + strings.Repeat("a", 500) + `"}}` + "\n"
	s := strings.Repeat(line, 2000) // ~1MB
	start := time.Now()
	if _, err := parseTranscriptString(s); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}
