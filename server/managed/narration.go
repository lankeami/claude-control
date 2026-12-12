package managed

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// narrationThinkingLimit caps how much of a thinking block is surfaced as
// narration. Longer thinking is truncated and suffixed with an ellipsis.
const narrationThinkingLimit = 500

// narrationValueLimit caps individual input values in fallback summaries.
const narrationValueLimit = 60

// narrationMaxSummaryKeys caps how many input keys a fallback summary names.
const narrationMaxSummaryKeys = 3

// NarrationEvent is a human-readable line derived from one content block of an
// assistant transcript entry: either a capped excerpt of a thinking block
// (Kind "thinking") or a one-line intent for a tool_use block (Kind "tool").
type NarrationEvent struct {
	Kind string `json:"kind"`           // "thinking" or "tool"
	Text string `json:"text"`           // narration line shown to the user
	Tool string `json:"tool,omitempty"` // tool name, set for Kind "tool"
}

// NarrationPayload is the wire form of a NarrationEvent: broadcast on the
// session SSE stream as a {"type":"narration",...} message and persisted as
// the content of a "narration" message so /messages history includes it.
type NarrationPayload struct {
	Type   string `json:"type"`           // always "narration"
	Source string `json:"source"`         // "thinking" or "tool_intent"
	Text   string `json:"text"`           // narration line shown to the user
	Tool   string `json:"tool,omitempty"` // tool name, set for source "tool_intent"
}

// Payload converts the event to its wire form, mapping Kind "thinking" to
// source "thinking" and Kind "tool" to source "tool_intent".
func (e NarrationEvent) Payload() NarrationPayload {
	source := "thinking"
	if e.Kind == "tool" {
		source = "tool_intent"
	}
	return NarrationPayload{Type: "narration", Source: source, Text: e.Text, Tool: e.Tool}
}

// narrationLine mirrors the subset of a raw transcript JSONL line that
// narration extraction needs.
type narrationLine struct {
	Type    string `json:"type"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// narrationBlock mirrors the subset of a content block narration needs.
type narrationBlock struct {
	Type     string                 `json:"type"`
	Thinking string                 `json:"thinking"`
	Name     string                 `json:"name"`
	Input    map[string]interface{} `json:"input"`
}

// ExtractNarration parses one raw transcript JSONL line and returns narration
// events for its thinking and tool_use content blocks, in block order. Lines
// that are not assistant entries, are malformed, or contain no narratable
// blocks yield no events.
func ExtractNarration(line string) []NarrationEvent {
	var l narrationLine
	if err := json.Unmarshal([]byte(line), &l); err != nil || l.Type != "assistant" {
		return nil
	}
	raw := l.Message.Content
	if len(raw) == 0 || raw[0] != '[' {
		return nil
	}
	var blocks []narrationBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil
	}

	var events []NarrationEvent
	for _, b := range blocks {
		switch b.Type {
		case "thinking":
			text := capRunes(strings.TrimSpace(b.Thinking), narrationThinkingLimit)
			if text == "" {
				continue
			}
			events = append(events, NarrationEvent{Kind: "thinking", Text: text})
		case "tool_use":
			if b.Name == "" {
				continue
			}
			events = append(events, NarrationEvent{Kind: "tool", Tool: b.Name, Text: toolIntent(b.Name, b.Input)})
		}
	}
	return events
}

// toolIntent derives a one-line narration of what a tool call is about to do.
func toolIntent(name string, input map[string]interface{}) string {
	str := func(key string) string {
		s, _ := input[key].(string)
		return strings.TrimSpace(s)
	}
	switch name {
	case "Bash", "Agent", "Task":
		if d := str("description"); d != "" {
			return capRunes(d, narrationThinkingLimit)
		}
	case "Read":
		if p := str("file_path"); p != "" {
			return "Reading " + p
		}
	case "Edit", "MultiEdit":
		if p := str("file_path"); p != "" {
			return "Editing " + p
		}
	case "Write":
		if p := str("file_path"); p != "" {
			return "Writing " + p
		}
	case "Grep":
		if p := str("pattern"); p != "" {
			return fmt.Sprintf("Searching for %q", p)
		}
	case "Glob":
		if p := str("pattern"); p != "" {
			return fmt.Sprintf("Finding files matching %q", p)
		}
	}
	return compactInputSummary(name, input)
}

// compactInputSummary renders "Name (key="value", …)" from a tool input,
// naming at most narrationMaxSummaryKeys keys in sorted order with each value
// truncated. An empty input yields just the tool name.
func compactInputSummary(name string, input map[string]interface{}) string {
	if len(input) == 0 {
		return name
	}
	keys := make([]string, 0, len(input))
	for k := range input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > narrationMaxSummaryKeys {
		keys = keys[:narrationMaxSummaryKeys]
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		var v string
		switch val := input[k].(type) {
		case string:
			v = fmt.Sprintf("%q", capRunes(firstLine(val), narrationValueLimit))
		default:
			v = capRunes(fmt.Sprintf("%v", val), narrationValueLimit)
		}
		parts = append(parts, k+"="+v)
	}
	return name + " (" + strings.Join(parts, ", ") + ")"
}

// capRunes truncates s to limit runes, appending an ellipsis when truncated.
func capRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}
