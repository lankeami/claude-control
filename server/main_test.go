package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestHookSignalPreToolUseRouting verifies that main.go routes the
// pre_tool_use event to hooksignal.RunPreToolUse. It builds the binary,
// writes a skill-enforcement flag file, and invokes hook-signal --event
// pre_tool_use with a non-Skill tool payload. The binary should output a
// block decision on stdout.
func TestHookSignalPreToolUseRouting(t *testing.T) {
	// Build the binary.
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "claude-controller")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = filepath.Join(testProjectRoot(t), "server")
	out, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}

	// Set up the flag file in the session directory where
	// managed.SkillEnforcementFlagPath would place it.
	sessionID := "test-ptu-routing"
	home := t.TempDir()
	sessionDir := filepath.Join(home, ".claude-controller", "sessions", sessionID)
	os.MkdirAll(sessionDir, 0700)
	flagFile := filepath.Join(sessionDir, "skill-enforcement.flag")
	os.WriteFile(flagFile, []byte("deploy"), 0600)

	// Invoke the binary with pre_tool_use event.
	// Stdin provides a Bash tool call (non-Skill), which should be blocked.
	stdin := `{"tool_name":"Bash","tool_input":{"command":"ls"}}`
	cmd := exec.Command(bin, "hook-signal",
		"--event", "pre_tool_use",
		"--session-id", sessionID,
		"--port", "9999", // port is irrelevant for pre_tool_use
	)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), "HOME="+home)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("hook-signal pre_tool_use failed: %v\nstderr: %s", err, stderr.String())
	}

	// Verify the output is a block decision.
	if stdout.Len() == 0 {
		t.Fatal("expected block decision on stdout, got empty output -- pre_tool_use event is not routed to RunPreToolUse")
	}

	var decision struct {
		HookSpecificOutput struct {
			HookEventName string `json:"hookEventName"`
			Decision      struct {
				Behavior string `json:"behavior"`
				Message  string `json:"message"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &decision); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\nraw: %s", err, stdout.String())
	}
	if decision.HookSpecificOutput.HookEventName != "PreToolUse" {
		t.Errorf("hookEventName = %q, want PreToolUse", decision.HookSpecificOutput.HookEventName)
	}
	if decision.HookSpecificOutput.Decision.Behavior != "block" {
		t.Errorf("behavior = %q, want block", decision.HookSpecificOutput.Decision.Behavior)
	}
	if !strings.Contains(decision.HookSpecificOutput.Decision.Message, "deploy") {
		t.Errorf("message should include skill name 'deploy': %s", decision.HookSpecificOutput.Decision.Message)
	}
}

// testProjectRoot returns the project root directory by walking up from the
// current test file location.
func testProjectRoot(t *testing.T) string {
	t.Helper()
	// We're in server/, so project root is one level up.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(wd)
}
