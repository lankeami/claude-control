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

// TestWriteSessionSettingsPreToolUseHook verifies that WriteSessionSettings
// produces a catch-all PreToolUse hook with a shell fast-path (flag-file guard)
// alongside the AskUserQuestion matcher. The catch-all hook should:
//  1. Have no matcher (applies to every tool call)
//  2. Use a shell command that checks for a flag file first (`[ -f ... ] || exit 0`)
//     so the Go binary is never spawned when no enforcement is active (~1ms exit)
//  3. exec into the binary with --event pre_tool_use when the flag file exists
func TestWriteSessionSettingsPreToolUseHook(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteSessionSettings(dir, "/usr/local/bin/claude-controller", "sess-enforce", 8080, "", "/home/u/.cc/api.key")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)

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
		t.Fatalf("PreToolUse hook missing entirely: %s", data)
	}

	// There must be at least two PreToolUse entries: the AskUserQuestion
	// matcher and the catch-all enforcement hook.
	if len(matchers) < 2 {
		t.Fatalf("PreToolUse has %d entries, want at least 2 (AskUserQuestion + catch-all): %s", len(matchers), data)
	}

	// Find the AskUserQuestion matcher and the catch-all (no matcher).
	var askFound, catchAllFound bool
	for _, m := range matchers {
		if m.Matcher == "AskUserQuestion" {
			askFound = true
			if len(m.Hooks) < 1 || !strings.Contains(m.Hooks[0].Command, "--event question") {
				t.Errorf("AskUserQuestion hook missing --event question: %v", m.Hooks)
			}
			continue
		}
		if m.Matcher == "" {
			catchAllFound = true
			if len(m.Hooks) < 1 {
				t.Fatalf("catch-all PreToolUse has no hooks: %s", data)
			}
			cmd := m.Hooks[0].Command

			// Shell fast-path: must check for flag file before spawning Go binary.
			if !strings.Contains(cmd, "[ -f") {
				t.Errorf("catch-all PreToolUse hook missing shell fast-path guard ([ -f ...): %s", cmd)
			}
			if !strings.Contains(cmd, "exit 0") {
				t.Errorf("catch-all PreToolUse hook missing early exit when no flag: %s", cmd)
			}

			// Must include the session ID in the flag file path so each
			// session's enforcement is independent.
			if !strings.Contains(cmd, "sess-enforce") {
				t.Errorf("catch-all PreToolUse hook flag path missing session ID: %s", cmd)
			}

			// Must exec into the binary with --event pre_tool_use.
			if !strings.Contains(cmd, "--event pre_tool_use") {
				t.Errorf("catch-all PreToolUse hook missing --event pre_tool_use: %s", cmd)
			}

			// Must reference the binary path.
			if !strings.Contains(cmd, "claude-controller") {
				t.Errorf("catch-all PreToolUse hook missing binary path: %s", cmd)
			}

			// Must include standard hook-signal args.
			if !strings.Contains(cmd, "--session-id sess-enforce") {
				t.Errorf("catch-all PreToolUse hook missing --session-id: %s", cmd)
			}
			if !strings.Contains(cmd, "--port 8080") {
				t.Errorf("catch-all PreToolUse hook missing --port: %s", cmd)
			}

			// Must propagate --key-file when provided.
			if !strings.Contains(cmd, "--key-file") {
				t.Errorf("catch-all PreToolUse hook missing --key-file: %s", cmd)
			}

			if m.Hooks[0].Type != "command" {
				t.Errorf("catch-all PreToolUse hook type = %q, want command", m.Hooks[0].Type)
			}
			continue
		}
	}

	if !askFound {
		t.Errorf("PreToolUse missing AskUserQuestion matcher entry: %s", data)
	}
	if !catchAllFound {
		t.Errorf("PreToolUse missing catch-all (no matcher) entry: %s", data)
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
