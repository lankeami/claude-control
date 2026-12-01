package managed

import (
	"context"
	"fmt"
	"io"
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
	if len(r.ParseErrors) != 3 {
		t.Errorf("want 3 parse errors, got %v", r.ParseErrors)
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

// cancelAfterReader serves one line per Read and cancels ctx after n lines.
type cancelAfterReader struct {
	lines  []string
	n      int
	served int
	cancel context.CancelFunc
}

func (r *cancelAfterReader) Read(p []byte) (int, error) {
	if r.served >= len(r.lines) {
		return 0, io.EOF
	}
	if r.served == r.n {
		r.cancel()
	}
	c := copy(p, r.lines[r.served])
	r.served++
	return c, nil
}

func TestParseTimeoutReturnsPartial(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lines := []string{
		`{"type":"user","timestamp":"2026-11-24T03:00:00.000Z","message":{"content":"one"}}` + "\n",
		`{"type":"tool_use","toolUseId":"t1","tool":"Bash"}` + "\n",
		`{"type":"tool_result","toolUseId":"t1","content":"out"}` + "\n",
		`{"type":"user","message":{"content":"never reached"}}` + "\n",
		`{"type":"user","message":{"content":"never reached"}}` + "\n",
	}
	r := &cancelAfterReader{lines: lines, n: 2, cancel: cancel}
	res, err := parseTranscriptReader(ctx, r)
	if err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res == nil || len(res.Messages) != 1 || len(res.ToolCalls) != 1 || res.ToolCalls[0].Result.Content != "out" {
		t.Fatalf("partial data missing: %+v", res)
	}
	found := false
	for _, e := range res.ParseErrors {
		if strings.Contains(e, "parse aborted after line 3") && strings.Contains(e, "context canceled") {
			found = true
		}
	}
	if !found {
		t.Errorf("abort entry missing: %v", res.ParseErrors)
	}
}

func TestParseMalformedMessageAndContentSurfaced(t *testing.T) {
	r, err := parseTranscriptString(`{"type":"assistant","message":"not an object"}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"x","name":"Bash","input":"bad"}]}}
`)
	if err != nil {
		t.Fatal(err)
	}
	var msgErr, contentErr bool
	for _, e := range r.ParseErrors {
		msgErr = msgErr || strings.Contains(e, "line 1: malformed message")
		contentErr = contentErr || strings.Contains(e, "line 2: malformed content array")
	}
	if !msgErr || !contentErr {
		t.Errorf("parse errors = %v", r.ParseErrors)
	}
}

func TestParseOutOfOrderTimestamps(t *testing.T) {
	r, err := parseTranscriptString(`{"type":"user","timestamp":"2026-11-24T03:00:05.000Z","message":{"content":"b"}}
{"type":"user","timestamp":"2026-11-24T03:00:09.000Z","message":{"content":"c"}}
{"type":"user","timestamp":"2026-11-24T03:00:01.000Z","message":{"content":"a"}}
{"type":"user","timestamp":"2026-11-24T03:00:03.000Z","message":{"content":"d"}}
`)
	if err != nil {
		t.Fatal(err)
	}
	if r.Timing.DurationMs != 8000 || r.Timing.StartedAt.Second() != 1 || r.Timing.CompletedAt.Second() != 9 {
		t.Errorf("timing = %+v", r.Timing)
	}
}

func TestParseNoTimestamps(t *testing.T) {
	r, _ := parseTranscriptString(`{"type":"user","message":{"content":"a"}}` + "\n")
	if r.Timing.DurationMs != 0 || !r.Timing.StartedAt.IsZero() {
		t.Errorf("timing = %+v", r.Timing)
	}
	if len(r.ParseErrors) != 1 || !strings.Contains(r.ParseErrors[0], "no usable timestamps") {
		t.Errorf("parse errors = %v", r.ParseErrors)
	}
}

func TestParseTokenMaxPerField(t *testing.T) {
	// Same message.id: output_tokens grows in the later entry; input is stable.
	r, err := parseTranscriptString(`{"type":"assistant","message":{"id":"m1","usage":{"input_tokens":10,"output_tokens":2},"content":[{"type":"tool_use","id":"a","name":"Read","input":{}}]}}
{"type":"assistant","message":{"id":"m1","usage":{"input_tokens":10,"output_tokens":50},"content":[{"type":"tool_use","id":"b","name":"Bash","input":{}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"x"},{"type":"tool_result","tool_use_id":"b","content":"y"}]}}
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := (TokenSummary{Input: 10, Output: 50}); r.Tokens != want {
		t.Errorf("tokens = %+v, want %+v (max per field)", r.Tokens, want)
	}
	// First tool gets the message's usage, including later growth; second gets none, so sums match.
	if r.ToolCalls[0].TokensUsed != (TokenSummary{Input: 10, Output: 50}) || r.ToolCalls[1].TokensUsed != (TokenSummary{}) {
		t.Errorf("attribution: %+v / %+v", r.ToolCalls[0].TokensUsed, r.ToolCalls[1].TokensUsed)
	}
}

func TestParseDuplicateAndEmptyToolIDs(t *testing.T) {
	r, err := parseTranscriptString(`{"type":"tool_use","toolUseId":"t1","tool":"A"}
{"type":"tool_use","toolUseId":"t1","tool":"B"}
{"type":"tool_use","toolUseId":"","tool":"C"}
{"type":"tool_result","toolUseId":"t1","content":"ok"}
`)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.ParseErrors, "|")
	if !strings.Contains(joined, "duplicate tool_use id") || !strings.Contains(joined, "has no id") {
		t.Errorf("parse errors = %v", r.ParseErrors)
	}
	if len(r.ToolCalls) != 3 || r.ToolCalls[0].Result.Content != "ok" {
		t.Errorf("tool calls = %+v", r.ToolCalls)
	}
}

func TestParseOrphanOrderDeterministic(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&sb, `{"type":"tool_use","toolUseId":"t%02d","tool":"Bash"}`+"\n", i)
	}
	for run := 0; run < 5; run++ {
		r, _ := parseTranscriptString(sb.String())
		if len(r.ParseErrors) != 21 || !strings.Contains(r.ParseErrors[0], "t00") || !strings.Contains(r.ParseErrors[19], "t19") {
			t.Fatalf("order not deterministic: %v", r.ParseErrors)
		}
	}
}

func TestParseOversizeLineSkippedWithCorrectLineNumbers(t *testing.T) {
	big := `{"type":"user","message":{"content":"` + strings.Repeat("a", transcriptMaxLine+10) + `"}}` + "\n"
	r, err := parseTranscriptString("\n" + big + "not json\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ParseErrors) < 2 || !strings.Contains(r.ParseErrors[0], "line 2: exceeds max length") || !strings.Contains(r.ParseErrors[1], "line 3:") {
		t.Errorf("parse errors = %v", r.ParseErrors)
	}
}
