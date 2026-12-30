package managed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type settingsFile struct {
	Hooks map[string][]struct {
		Hooks []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
			Timeout int    `json:"timeout"`
		} `json:"hooks"`
	} `json:"hooks"`
	Permissions struct {
		Allow []string `json:"allow"`
	} `json:"permissions"`
}

func TestWriteSessionSettings(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteSessionSettings(dir, "/usr/local/bin/claude controller", "sess-1", 8080, `["Bash","Read"]`, "/home/u/.claude controller/api.key")
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "settings.json") {
		t.Fatalf("unexpected path %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var sf settingsFile
	if err := json.Unmarshal(data, &sf); err != nil {
		t.Fatalf("settings not valid JSON: %v", err)
	}

	for _, event := range []string{"SessionStart", "Stop", "Notification"} {
		matchers, ok := sf.Hooks[event]
		if !ok || len(matchers) != 1 || len(matchers[0].Hooks) != 1 {
			t.Fatalf("missing hook for %s: %s", event, data)
		}
		cmd := matchers[0].Hooks[0].Command
		if !strings.Contains(cmd, `"/usr/local/bin/claude controller"`) {
			t.Errorf("%s hook command does not quote binary path: %s", event, cmd)
		}
		if !strings.Contains(cmd, "hook-signal") || !strings.Contains(cmd, "--session-id sess-1") || !strings.Contains(cmd, "--port 8080") {
			t.Errorf("%s hook command malformed: %s", event, cmd)
		}
		// hook-signal must read the same api.key the server generated, even
		// when the server runs with a non-default --db directory.
		if !strings.Contains(cmd, `--key-file "/home/u/.claude controller/api.key"`) {
			t.Errorf("%s hook command missing quoted --key-file: %s", event, cmd)
		}
		if matchers[0].Hooks[0].Type != "command" {
			t.Errorf("%s hook type = %s", event, matchers[0].Hooks[0].Type)
		}
	}
	if !strings.Contains(sf.Hooks["Stop"][0].Hooks[0].Command, "--event stop") {
		t.Errorf("stop hook missing event flag: %s", sf.Hooks["Stop"][0].Hooks[0].Command)
	}
	if !strings.Contains(sf.Hooks["SessionStart"][0].Hooks[0].Command, "--event session_start") {
		t.Errorf("session_start hook missing event flag")
	}

	if len(sf.Permissions.Allow) != 2 || sf.Permissions.Allow[0] != "Bash" || sf.Permissions.Allow[1] != "Read" {
		t.Errorf("permissions.allow = %v", sf.Permissions.Allow)
	}

	perm, ok := sf.Hooks["PermissionRequest"]
	if !ok || len(perm) != 1 || len(perm[0].Hooks) != 1 {
		t.Fatalf("missing PermissionRequest hook: %s", data)
	}
	pr := perm[0].Hooks[0]
	if !strings.Contains(pr.Command, "--event permission_request") {
		t.Errorf("PermissionRequest hook missing event flag: %s", pr.Command)
	}
	if !strings.Contains(pr.Command, "--session-id sess-1") || !strings.Contains(pr.Command, "--port 8080") {
		t.Errorf("PermissionRequest hook command malformed: %s", pr.Command)
	}
	// Must outlast the server's 5-minute permission long-poll so the hook,
	// not Claude Code's hook timeout, decides the outcome.
	if pr.Timeout < 330 {
		t.Errorf("PermissionRequest hook timeout = %d, want >= 330", pr.Timeout)
	}
}

func TestWriteSessionSettingsNoTools(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteSessionSettings(dir, "/bin/cc", "sess-2", 9090, "", "")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var raw map[string]json.RawMessage
	json.Unmarshal(data, &raw)
	if _, ok := raw["permissions"]; ok {
		t.Errorf("permissions should be omitted when no tools: %s", data)
	}
	if strings.Contains(string(data), "--key-file") {
		t.Errorf("--key-file should be omitted when no key path is configured: %s", data)
	}
}

func TestSessionDirIsPerSession(t *testing.T) {
	a := SessionDir("aaa")
	b := SessionDir("bbb")
	if a == b || !strings.Contains(a, "aaa") {
		t.Fatalf("SessionDir not per-session: %s vs %s", a, b)
	}
}

func TestWriteSessionSettingsPreToolUseHook(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteSessionSettings(dir, "/usr/local/bin/claude-controller", "sess-ptu", 8080, "", "/home/u/.cc/api.key")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)

	// Parse into a structure that handles multiple PreToolUse entries.
	var sf struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &sf); err != nil {
		t.Fatal(err)
	}

	matchers, ok := sf.Hooks["PreToolUse"]
	if !ok {
		t.Fatalf("missing PreToolUse hook: %s", data)
	}

	// Should have 2 entries: AskUserQuestion (specific) + catch-all (no matcher).
	if len(matchers) != 2 {
		t.Fatalf("PreToolUse should have 2 entries (AskUserQuestion + catch-all), got %d: %s", len(matchers), data)
	}

	// First entry: AskUserQuestion matcher (existing).
	if matchers[0].Matcher != "AskUserQuestion" {
		t.Errorf("first PreToolUse entry should have AskUserQuestion matcher, got %q", matchers[0].Matcher)
	}
	if len(matchers[0].Hooks) != 1 || !strings.Contains(matchers[0].Hooks[0].Command, "--event question") {
		t.Errorf("first PreToolUse entry should fire question event: %v", matchers[0].Hooks)
	}

	// Second entry: catch-all (no matcher) with shell fast-path.
	if matchers[1].Matcher != "" {
		t.Errorf("catch-all PreToolUse entry should have no matcher, got %q", matchers[1].Matcher)
	}
	if len(matchers[1].Hooks) != 1 {
		t.Fatalf("catch-all PreToolUse entry should have 1 hook command, got %d", len(matchers[1].Hooks))
	}

	cmd := matchers[1].Hooks[0].Command
	// Shell fast-path: `[ -f <flag> ] || exit 0` avoids Go binary startup.
	expectedFlagPath := SkillEnforcementFlagPath("sess-ptu")
	if !strings.Contains(cmd, "[ -f") {
		t.Errorf("catch-all command should start with shell flag-file test: %s", cmd)
	}
	if !strings.Contains(cmd, expectedFlagPath) {
		t.Errorf("catch-all command should reference flag path %q: %s", expectedFlagPath, cmd)
	}
	if !strings.Contains(cmd, "|| exit 0") {
		t.Errorf("catch-all command should exit 0 when no flag file: %s", cmd)
	}
	// When flag file exists, exec the binary with pre_tool_use event.
	if !strings.Contains(cmd, "exec") {
		t.Errorf("catch-all command should exec binary (not fork): %s", cmd)
	}
	if !strings.Contains(cmd, "--event pre_tool_use") {
		t.Errorf("catch-all command should use pre_tool_use event: %s", cmd)
	}
	if !strings.Contains(cmd, "--session-id sess-ptu") {
		t.Errorf("catch-all command should include session ID: %s", cmd)
	}
	if !strings.Contains(cmd, "--port 8080") {
		t.Errorf("catch-all command should include port: %s", cmd)
	}
	if !strings.Contains(cmd, `"/usr/local/bin/claude-controller"`) {
		t.Errorf("catch-all command should quote binary path: %s", cmd)
	}
	if !strings.Contains(cmd, `--key-file "/home/u/.cc/api.key"`) {
		t.Errorf("catch-all command should include key file: %s", cmd)
	}
	if matchers[1].Hooks[0].Type != "command" {
		t.Errorf("catch-all hook type = %s, want command", matchers[1].Hooks[0].Type)
	}
}

func TestWriteSessionSettingsQuestionHook(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteSessionSettings(dir, "/usr/local/bin/claude-controller", "sess-q", 9999, "", "")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var sf struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &sf); err != nil {
		t.Fatal(err)
	}
	matchers, ok := sf.Hooks["PreToolUse"]
	if !ok || len(matchers) < 1 {
		t.Fatalf("missing PreToolUse hook: %s", data)
	}
	// Find the AskUserQuestion entry (may not be first due to catch-all).
	var askIdx = -1
	for i, m := range matchers {
		if m.Matcher == "AskUserQuestion" {
			askIdx = i
			break
		}
	}
	if askIdx < 0 {
		t.Fatalf("PreToolUse missing AskUserQuestion matcher: %s", data)
	}
	if len(matchers[askIdx].Hooks) != 1 || !strings.Contains(matchers[askIdx].Hooks[0].Command, "--event question") {
		t.Errorf("PreToolUse hook command = %v", matchers[askIdx].Hooks)
	}
	// The lifecycle hooks must not gain a matcher (they apply to all events).
	if m := sf.Hooks["Stop"]; len(m) != 1 || m[0].Matcher != "" {
		t.Errorf("Stop hook unexpectedly has matcher %q", m[0].Matcher)
	}
}

// TestWriteSessionSettingsUserPromptSubmitHook: the UserPromptSubmit hook is
// the delivery channel for harness-interrupt additionalContext, so it must be
// wired to hook-signal --event user_prompt_submit.
func TestWriteSessionSettingsUserPromptSubmitHook(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteSessionSettings(dir, "/usr/local/bin/claude-controller", "sess-ups", 9999, "", "/k/api.key")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var sf struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &sf); err != nil {
		t.Fatal(err)
	}
	m := sf.Hooks["UserPromptSubmit"]
	if len(m) != 1 || len(m[0].Hooks) != 1 {
		t.Fatalf("UserPromptSubmit hook missing: %s", data)
	}
	cmd := m[0].Hooks[0].Command
	for _, want := range []string{"hook-signal", "--event user_prompt_submit", "--session-id sess-ups", "--key-file"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("UserPromptSubmit command %q missing %q", cmd, want)
		}
	}
}
