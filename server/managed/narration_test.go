package managed

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExtractNarrationThinkingBlock(t *testing.T) {
	line := `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"I should check the config loading path first, then trace the error."}]}}`
	events := ExtractNarration(line)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1: %+v", len(events), events)
	}
	ev := events[0]
	if ev.Kind != "thinking" {
		t.Errorf("Kind = %q, want %q", ev.Kind, "thinking")
	}
	if ev.Text != "I should check the config loading path first, then trace the error." {
		t.Errorf("Text = %q", ev.Text)
	}
	if ev.Tool != "" {
		t.Errorf("Tool = %q, want empty for a thinking event", ev.Tool)
	}
}

func TestExtractNarrationThinkingCapped(t *testing.T) {
	long := strings.Repeat("x", 1200)
	line := `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"` + long + `"}]}}`
	events := ExtractNarration(line)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	text := events[0].Text
	if n := utf8.RuneCountInString(text); n != narrationThinkingLimit+1 {
		t.Errorf("capped thinking length = %d runes, want %d (limit + ellipsis)", n, narrationThinkingLimit+1)
	}
	if !strings.HasSuffix(text, "…") {
		t.Errorf("capped thinking should end with ellipsis, got %q", text[len(text)-10:])
	}
	if !strings.HasPrefix(text, strings.Repeat("x", narrationThinkingLimit)) {
		t.Errorf("capped thinking should keep the first %d chars", narrationThinkingLimit)
	}
}

func TestExtractNarrationSkipsEmptyThinking(t *testing.T) {
	line := `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"   "}]}}`
	if events := ExtractNarration(line); len(events) != 0 {
		t.Errorf("blank thinking should produce no events, got %+v", events)
	}
}

func TestExtractNarrationToolIntents(t *testing.T) {
	cases := []struct {
		name     string
		block    string
		wantTool string
		wantText string
	}{
		{
			name:     "bash uses description",
			block:    `{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./...","description":"Run all Go tests"}}`,
			wantTool: "Bash",
			wantText: "Run all Go tests",
		},
		{
			name:     "agent uses description",
			block:    `{"type":"tool_use","id":"t2","name":"Agent","input":{"prompt":"look into the flaky test","description":"Investigate flaky test"}}`,
			wantTool: "Agent",
			wantText: "Investigate flaky test",
		},
		{
			name:     "task uses description",
			block:    `{"type":"tool_use","id":"t3","name":"Task","input":{"prompt":"look into it","description":"Chase the race condition"}}`,
			wantTool: "Task",
			wantText: "Chase the race condition",
		},
		{
			name:     "read verb plus path",
			block:    `{"type":"tool_use","id":"t4","name":"Read","input":{"file_path":"/srv/app/main.go"}}`,
			wantTool: "Read",
			wantText: "Reading /srv/app/main.go",
		},
		{
			name:     "edit verb plus path",
			block:    `{"type":"tool_use","id":"t5","name":"Edit","input":{"file_path":"/srv/app/main.go","old_string":"a","new_string":"b"}}`,
			wantTool: "Edit",
			wantText: "Editing /srv/app/main.go",
		},
		{
			name:     "write verb plus path",
			block:    `{"type":"tool_use","id":"t6","name":"Write","input":{"file_path":"/srv/app/new.go","content":"package main"}}`,
			wantTool: "Write",
			wantText: "Writing /srv/app/new.go",
		},
		{
			name:     "grep pattern",
			block:    `{"type":"tool_use","id":"t7","name":"Grep","input":{"pattern":"func main","path":"server"}}`,
			wantTool: "Grep",
			wantText: `Searching for "func main"`,
		},
		{
			name:     "glob pattern",
			block:    `{"type":"tool_use","id":"t8","name":"Glob","input":{"pattern":"**/*.go"}}`,
			wantTool: "Glob",
			wantText: `Finding files matching "**/*.go"`,
		},
		{
			name:     "fallback tool name plus compact input",
			block:    `{"type":"tool_use","id":"t9","name":"WebFetch","input":{"url":"https://example.com","prompt":"get title"}}`,
			wantTool: "WebFetch",
			wantText: `WebFetch (prompt="get title", url="https://example.com")`,
		},
		{
			name:     "fallback with no input",
			block:    `{"type":"tool_use","id":"t10","name":"Mystery","input":{}}`,
			wantTool: "Mystery",
			wantText: "Mystery",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			line := `{"type":"assistant","message":{"content":[` + tc.block + `]}}`
			events := ExtractNarration(line)
			if len(events) != 1 {
				t.Fatalf("got %d events, want 1: %+v", len(events), events)
			}
			ev := events[0]
			if ev.Kind != "tool" {
				t.Errorf("Kind = %q, want %q", ev.Kind, "tool")
			}
			if ev.Tool != tc.wantTool {
				t.Errorf("Tool = %q, want %q", ev.Tool, tc.wantTool)
			}
			if ev.Text != tc.wantText {
				t.Errorf("Text = %q, want %q", ev.Text, tc.wantText)
			}
		})
	}
}

func TestExtractNarrationMixedEntryOrder(t *testing.T) {
	line := `{"type":"assistant","message":{"content":[` +
		`{"type":"thinking","thinking":"First inspect the handler."},` +
		`{"type":"text","text":"Visible reply text is not narration."},` +
		`{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/srv/app/handler.go"}}` +
		`]}}`
	events := ExtractNarration(line)
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2: %+v", len(events), events)
	}
	if events[0].Kind != "thinking" || events[0].Text != "First inspect the handler." {
		t.Errorf("event 0 = %+v, want the thinking block first", events[0])
	}
	if events[1].Kind != "tool" || events[1].Text != "Reading /srv/app/handler.go" {
		t.Errorf("event 1 = %+v, want the tool intent second", events[1])
	}
}

func TestNarrationEventPayload(t *testing.T) {
	thinking := NarrationEvent{Kind: "thinking", Text: "Inspect the handler."}
	p := thinking.Payload()
	if p.Type != "narration" {
		t.Errorf("Type = %q, want %q", p.Type, "narration")
	}
	if p.Source != "thinking" {
		t.Errorf("Source = %q, want %q", p.Source, "thinking")
	}
	if p.Text != "Inspect the handler." {
		t.Errorf("Text = %q", p.Text)
	}
	if p.Tool != "" {
		t.Errorf("Tool = %q, want empty for a thinking payload", p.Tool)
	}

	tool := NarrationEvent{Kind: "tool", Tool: "Bash", Text: "Run all Go tests"}
	p = tool.Payload()
	if p.Type != "narration" {
		t.Errorf("Type = %q, want %q", p.Type, "narration")
	}
	if p.Source != "tool_intent" {
		t.Errorf("Source = %q, want %q", p.Source, "tool_intent")
	}
	if p.Tool != "Bash" {
		t.Errorf("Tool = %q, want %q", p.Tool, "Bash")
	}
	if p.Text != "Run all Go tests" {
		t.Errorf("Text = %q", p.Text)
	}
}

func TestExtractNarrationIgnoresNonAssistant(t *testing.T) {
	cases := map[string]string{
		"user entry":     `{"type":"user","message":{"content":"run the tests"}}`,
		"system entry":   `{"type":"system","subtype":"init"}`,
		"malformed json": `{"type":"assistant","message":`,
		"text only":      `{"type":"assistant","message":{"content":[{"type":"text","text":"done"}]}}`,
		"string content": `{"type":"assistant","message":{"content":"plain reply"}}`,
		"empty line":     ``,
	}
	for name, line := range cases {
		if events := ExtractNarration(line); len(events) != 0 {
			t.Errorf("%s: want no events, got %+v", name, events)
		}
	}
}
