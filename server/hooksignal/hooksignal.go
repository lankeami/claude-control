// Package hooksignal implements the `claude-controller hook-signal`
// subcommand. It runs as a Claude Code hook inside managed interactive
// sessions and relays hook events (SessionStart, Stop, Notification) to the
// local controller server so it can drive the turn lifecycle.
package hooksignal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

func readAPIKey(keyFile string) (string, error) {
	if keyFile == "" {
		keyFile = os.Getenv("CLAUDE_CONTROLLER_KEY_FILE")
	}
	if keyFile == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		keyFile = filepath.Join(home, ".claude-controller", "api.key")
	}
	keyData, err := os.ReadFile(keyFile)
	if err != nil {
		return "", fmt.Errorf("read api key: %w", err)
	}
	return strings.TrimSpace(string(keyData)), nil
}

// Run reads the Claude Code hook payload from stdin and POSTs a hook-event to
// the local server. Callers must treat errors as non-fatal: a broken relay
// must never block Claude (main.go ignores the returned error and exits 0).
func Run(event, sessionID string, port int, keyFile string, stdin io.Reader) error {
	return RunWithOutput(event, sessionID, port, keyFile, stdin, io.Discard)
}

// RunWithOutput is Run, but for the user_prompt_submit event forwards the
// server's UserPromptSubmit additionalContext (labeling a harness interrupt)
// to stdout so Claude Code injects it. Every other event, and any other
// response shape, writes nothing.
func RunWithOutput(event, sessionID string, port int, keyFile string, stdin io.Reader, stdout io.Writer) error {
	apiKey, err := readAPIKey(keyFile)
	if err != nil {
		return err
	}

	var input struct {
		SessionID      string          `json:"session_id"`
		TranscriptPath string          `json:"transcript_path"`
		Message        string          `json:"message"`
		ToolUseID      string          `json:"tool_use_id"`
		ToolInput      json.RawMessage `json:"tool_input"`
	}
	raw, _ := io.ReadAll(io.LimitReader(stdin, 1<<20))
	_ = json.Unmarshal(raw, &input) // tolerate malformed input

	payload := map[string]any{
		"event":             event,
		"claude_session_id": input.SessionID,
		"transcript_path":   input.TranscriptPath,
		"message":           input.Message,
	}
	if input.ToolUseID != "" {
		payload["tool_use_id"] = input.ToolUseID
	}
	if len(input.ToolInput) > 0 {
		payload["tool_input"] = input.ToolInput
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	url := fmt.Sprintf("http://localhost:%d/api/sessions/%s/hook-event", port, sessionID)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server returned %d", resp.StatusCode)
	}
	if event != "user_prompt_submit" {
		return nil
	}
	return writeUserPromptSubmitContext(respBody, stdout)
}

// maxAdditionalContext caps the forwarded additionalContext so a misbehaving
// responder on the hook port cannot flood the model's context.
const maxAdditionalContext = 4096

type userPromptSubmitOutput struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// writeUserPromptSubmitContext forwards only a well-formed UserPromptSubmit
// additionalContext, re-marshaled to exactly {hookSpecificOutput:
// {hookEventName, additionalContext}}: whatever answers on the hook port can
// never pass decisions, permission fields or other top-level keys to Claude
// Code through this path. Anything else writes nothing.
func writeUserPromptSubmitContext(respBody []byte, stdout io.Writer) error {
	var in userPromptSubmitOutput
	if json.Unmarshal(respBody, &in) != nil {
		return nil
	}
	ctx := in.HookSpecificOutput.AdditionalContext
	if in.HookSpecificOutput.HookEventName != "UserPromptSubmit" || ctx == "" {
		return nil
	}
	if len(ctx) > maxAdditionalContext {
		ctx = ctx[:maxAdditionalContext]
		for len(ctx) > 0 && !utf8.ValidString(ctx) { // don't split a rune
			ctx = ctx[:len(ctx)-1]
		}
	}
	var out userPromptSubmitOutput
	out.HookSpecificOutput.HookEventName = "UserPromptSubmit"
	out.HookSpecificOutput.AdditionalContext = ctx
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	_, err = stdout.Write(b)
	return err
}

// RunPermissionRequest handles the PermissionRequest hook: it forwards the
// pending tool call to the local server, which long-polls the remote user for
// an allow/deny decision, then writes the corresponding hook decision JSON to
// stdout. On error or an unrecognized decision it writes nothing, so Claude
// Code falls back to its normal TUI permission dialog (fail-open).
func RunPermissionRequest(sessionID string, port int, keyFile string, stdin io.Reader, stdout io.Writer) error {
	apiKey, err := readAPIKey(keyFile)
	if err != nil {
		return err
	}

	var input struct {
		ToolName  string          `json:"tool_name"`
		ToolInput json.RawMessage `json:"tool_input"`
	}
	raw, _ := io.ReadAll(io.LimitReader(stdin, 1<<20))
	_ = json.Unmarshal(raw, &input) // tolerate malformed input

	// AskUserQuestion is answered via the pending-question card + PTY
	// keystrokes, not Allow/Deny. Stay silent so the TUI renders its native
	// question dialog instead of blocking on a relayed permission prompt.
	if input.ToolName == "AskUserQuestion" {
		return nil
	}

	var toolInputFields struct {
		Description string `json:"description"`
	}
	_ = json.Unmarshal(input.ToolInput, &toolInputFields)

	body, err := json.Marshal(map[string]any{
		"tool_name":   input.ToolName,
		"description": toolInputFields.Description,
		"input":       input.ToolInput,
	})
	if err != nil {
		return err
	}

	url := fmt.Sprintf("http://localhost:%d/api/sessions/%s/permission-request", port, sessionID)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	// Must outlast the server's 5-minute permission long-poll.
	client := &http.Client{Timeout: 5*time.Minute + 30*time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server returned %d", resp.StatusCode)
	}

	var result struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
		Source   string `json:"source"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return err
	}

	var behavior, message string
	switch result.Decision {
	case "allow", "allow_always":
		behavior = "allow"
	case "deny":
		behavior = "deny"
		message = permissionDenyMessage(result.Source, result.Reason)
	default:
		return nil // unknown decision: stay silent, TUI dialog takes over
	}

	decision := map[string]any{"behavior": behavior}
	if message != "" {
		decision["message"] = message
	}
	out, err := json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName": "PermissionRequest",
			"decision":      decision,
		},
	})
	if err != nil {
		return err
	}
	_, err = stdout.Write(out)
	return err
}

// permissionDenyMessage labels a relayed deny. A deny the claude-controller
// harness produced (source "harness", or a legacy server's reason "timeout")
// must never read as the user's decision, so the model checks with the user
// instead of treating it as a rejection (#410).
func permissionDenyMessage(source, reason string) string {
	if reason == "timeout" {
		reason = "permission_timeout"
		source = "harness"
	}
	if source == "harness" {
		// Only a known cause is named; anything else on the hook port is
		// reported as unknown so arbitrary text never reaches the model.
		if !managed.HarnessCause(reason).Valid() {
			reason = "unknown"
		}
		return fmt.Sprintf("Denied by the claude-controller harness, not the user (cause: %s). "+
			"The user did not reject this tool call; check with the user before assuming they do not want it.", reason)
	}
	msg := "Denied by user via Claude Controller"
	if reason != "" {
		msg += " (" + reason + ")"
	}
	return msg
}

// RunPreToolUse handles the pre_tool_use hook event for skill enforcement.
// It checks whether a flag file exists at flagPath; if it does, non-Skill
// tool calls are blocked with a message instructing the model to call the
// Skill tool first. When the Skill tool is detected the flag file is
// deleted (enforcement satisfied) and execution passes through silently.
// When no flag file exists, execution passes through (no stdout output),
// which is the normal fast-path for sessions without active enforcement.
func RunPreToolUse(flagPath string, stdin io.Reader, stdout io.Writer) error {
	// Read the flag file. If it doesn't exist, pass through.
	skillName, err := os.ReadFile(flagPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return nil // unreadable flag: fail open, don't block Claude
	}

	// Parse stdin to get tool_name.
	var input struct {
		ToolName string `json:"tool_name"`
	}
	raw, _ := io.ReadAll(io.LimitReader(stdin, 1<<20))
	_ = json.Unmarshal(raw, &input)

	// If the tool is Skill, enforcement is satisfied: delete the flag and
	// pass through silently (no stdout output = allow).
	if input.ToolName == "Skill" {
		os.Remove(flagPath)
		return nil
	}

	// Block non-Skill tools with a message directing the model to call Skill first.
	name := strings.TrimSpace(string(skillName))
	message := fmt.Sprintf("You must call the Skill tool with skill %q before using other tools. Call Skill(%q) first.", name, name)

	out, err := json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName": "PreToolUse",
			"decision": map[string]any{
				"behavior": "block",
				"message":  message,
			},
		},
	})
	if err != nil {
		return err
	}
	_, err = stdout.Write(out)
	return err
}
