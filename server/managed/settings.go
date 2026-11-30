package managed

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type hookCmd struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

// permissionRequestHookTimeout must outlast the server's 5-minute permission
// long-poll so the hook, not Claude Code's hook timeout, decides the outcome.
const permissionRequestHookTimeout = 360

type hookMatcher struct {
	Matcher string    `json:"matcher,omitempty"`
	Hooks   []hookCmd `json:"hooks"`
}

// SkillEnforcementFlagPath returns the path to the skill-enforcement flag
// file for a managed session. When this file exists, the PreToolUse hook
// blocks non-Skill tool calls until the Skill tool is invoked.
func SkillEnforcementFlagPath(sessionID string) string {
	return filepath.Join(SessionDir(sessionID), "skill_enforcement.flag")
}

// WriteSessionSettings generates a Claude Code settings file for a managed
// interactive session: turn-lifecycle hooks pointing back at the controller
// server, plus permission allow rules mapped from the session's allowed tools
// (parity with the legacy --allowedTools flag).
func WriteSessionSettings(dir, binaryPath, sessionID string, port int, allowedToolsJSON, keyFilePath string) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	mk := func(event string, timeout int) []hookMatcher {
		cmd := fmt.Sprintf("%q hook-signal --event %s --session-id %s --port %d", binaryPath, event, sessionID, port)
		if keyFilePath != "" {
			cmd += fmt.Sprintf(" --key-file %q", keyFilePath)
		}
		return []hookMatcher{{Hooks: []hookCmd{{Type: "command", Command: cmd, Timeout: timeout}}}}
	}
	// AskUserQuestion never reaches the transcript while it is pending (the
	// CLI buffers the assistant entry until the question is resolved), so a
	// PreToolUse hook is the only real-time signal that a question is up.
	question := mk("question", 0)
	question[0].Matcher = "AskUserQuestion"

	// Catch-all PreToolUse hook with shell fast-path for skill enforcement.
	// When no flag file exists (the common case), `test -f` exits non-zero
	// and the shell exits 0 immediately -- no Go binary startup (~1ms).
	// When the flag IS present (skill enforcement active), exec into the
	// binary which decides whether to allow or block the tool call.
	flagPath := SkillEnforcementFlagPath(sessionID)
	preToolCmd := fmt.Sprintf("[ -f %q ] || exit 0; exec %q hook-signal --event pre_tool_use --session-id %s --port %d",
		flagPath, binaryPath, sessionID, port)
	if keyFilePath != "" {
		preToolCmd += fmt.Sprintf(" --key-file %q", keyFilePath)
	}
	catchAll := hookMatcher{Hooks: []hookCmd{{Type: "command", Command: preToolCmd}}}

	settings := map[string]any{
		"hooks": map[string]any{
			"SessionStart":      mk("session_start", 0),
			"Stop":              mk("stop", 0),
			"Notification":      mk("notification", 0),
			"PermissionRequest": mk("permission_request", permissionRequestHookTimeout),
			"PreToolUse":        append(question, catchAll),
		},
	}
	var tools []string
	if allowedToolsJSON != "" {
		_ = json.Unmarshal([]byte(allowedToolsJSON), &tools)
	}
	if len(tools) > 0 {
		settings["permissions"] = map[string]any{"allow": tools}
	}
	path := filepath.Join(dir, "settings.json")
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return "", err
	}
	return path, nil
}

// SkillEnforcementFlagPath returns the path to the flag file that, when
// present, tells the PreToolUse catch-all hook to invoke the Go binary for
// skill enforcement. Each session gets its own flag file so enforcement in
// one session does not affect others.
func SkillEnforcementFlagPath(sessionID string) string {
	return filepath.Join(SessionDir(sessionID), "skill-enforcement.flag")
}

// SessionDir returns the per-session scratch directory for generated files
// (settings, MCP config). Lives under the user's home so it isn't
// world-readable like /tmp.
func SessionDir(sessionID string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "claude-controller", "sessions", sessionID)
	}
	return filepath.Join(home, ".claude-controller", "sessions", sessionID)
}
