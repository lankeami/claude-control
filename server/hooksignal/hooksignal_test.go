package hooksignal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRunPostsHookEvent(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte("{}"))
	}))
	defer srv.Close()

	keyFile := filepath.Join(t.TempDir(), "api.key")
	os.WriteFile(keyFile, []byte("sk-test-key"), 0600)

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	stdin := strings.NewReader(`{"hook_event_name":"Stop","session_id":"cli-uuid","transcript_path":"/tmp/t.jsonl","message":"hello"}`)
	if err := Run("stop", "managed-1", port, keyFile, stdin); err != nil {
		t.Fatal(err)
	}

	if gotPath != "/api/sessions/managed-1/hook-event" {
		t.Errorf("path = %s", gotPath)
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Errorf("auth = %s", gotAuth)
	}
	if gotBody["event"] != "stop" || gotBody["claude_session_id"] != "cli-uuid" ||
		gotBody["transcript_path"] != "/tmp/t.jsonl" || gotBody["message"] != "hello" {
		t.Errorf("body = %v", gotBody)
	}
}

func TestRunToleratesMalformedStdin(t *testing.T) {
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte("{}"))
	}))
	defer srv.Close()

	keyFile := filepath.Join(t.TempDir(), "api.key")
	os.WriteFile(keyFile, []byte("k"), 0600)

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	if err := Run("notification", "m1", port, keyFile, strings.NewReader("not json")); err != nil {
		t.Fatal(err)
	}
	if gotBody["event"] != "notification" {
		t.Errorf("body = %v", gotBody)
	}
}

func TestRunMissingKeyFileReturnsError(t *testing.T) {
	err := Run("stop", "m1", 1, filepath.Join(t.TempDir(), "nope.key"), strings.NewReader("{}"))
	if err == nil {
		t.Fatal("expected error for missing key file")
	}
}

const permReqStdin = `{"hook_event_name":"PermissionRequest","session_id":"cli-uuid","tool_name":"Bash","tool_input":{"command":"curl example.com","description":"Fetch example"}}`

func permReqServer(t *testing.T, decision string) (*httptest.Server, int, *map[string]json.RawMessage, *string, *string) {
	t.Helper()
	var gotBody map[string]json.RawMessage
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(decision))
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	return srv, port, &gotBody, &gotPath, &gotAuth
}

func writeKey(t *testing.T) string {
	t.Helper()
	keyFile := filepath.Join(t.TempDir(), "api.key")
	os.WriteFile(keyFile, []byte("sk-test-key"), 0600)
	return keyFile
}

type hookDecisionOutput struct {
	HookSpecificOutput struct {
		HookEventName string `json:"hookEventName"`
		Decision      struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		} `json:"decision"`
	} `json:"hookSpecificOutput"`
}

func TestRunPermissionRequestAllow(t *testing.T) {
	_, port, gotBody, gotPath, gotAuth := permReqServer(t, `{"decision":"allow"}`)

	var stdout strings.Builder
	if err := RunPermissionRequest("m1", port, writeKey(t), strings.NewReader(permReqStdin), &stdout); err != nil {
		t.Fatal(err)
	}

	if *gotPath != "/api/sessions/m1/permission-request" {
		t.Errorf("path = %s", *gotPath)
	}
	if *gotAuth != "Bearer sk-test-key" {
		t.Errorf("auth = %s", *gotAuth)
	}
	var toolName, desc string
	json.Unmarshal((*gotBody)["tool_name"], &toolName)
	json.Unmarshal((*gotBody)["description"], &desc)
	if toolName != "Bash" {
		t.Errorf("tool_name = %s", toolName)
	}
	if desc != "Fetch example" {
		t.Errorf("description = %s", desc)
	}
	if !strings.Contains(string((*gotBody)["input"]), "curl example.com") {
		t.Errorf("input not forwarded: %s", (*gotBody)["input"])
	}

	var out hookDecisionOutput
	if err := json.Unmarshal([]byte(stdout.String()), &out); err != nil {
		t.Fatalf("stdout not valid JSON: %v: %s", err, stdout.String())
	}
	if out.HookSpecificOutput.HookEventName != "PermissionRequest" {
		t.Errorf("hookEventName = %s", out.HookSpecificOutput.HookEventName)
	}
	if out.HookSpecificOutput.Decision.Behavior != "allow" {
		t.Errorf("behavior = %s", out.HookSpecificOutput.Decision.Behavior)
	}
}

func TestRunPermissionRequestAllowAlways(t *testing.T) {
	_, port, _, _, _ := permReqServer(t, `{"decision":"allow_always"}`)

	var stdout strings.Builder
	if err := RunPermissionRequest("m1", port, writeKey(t), strings.NewReader(permReqStdin), &stdout); err != nil {
		t.Fatal(err)
	}
	var out hookDecisionOutput
	if err := json.Unmarshal([]byte(stdout.String()), &out); err != nil {
		t.Fatalf("stdout not valid JSON: %v", err)
	}
	if out.HookSpecificOutput.Decision.Behavior != "allow" {
		t.Errorf("behavior = %s", out.HookSpecificOutput.Decision.Behavior)
	}
}

func TestRunPermissionRequestDeny(t *testing.T) {
	_, port, _, _, _ := permReqServer(t, `{"decision":"deny","reason":"timeout"}`)

	var stdout strings.Builder
	if err := RunPermissionRequest("m1", port, writeKey(t), strings.NewReader(permReqStdin), &stdout); err != nil {
		t.Fatal(err)
	}
	var out hookDecisionOutput
	if err := json.Unmarshal([]byte(stdout.String()), &out); err != nil {
		t.Fatalf("stdout not valid JSON: %v", err)
	}
	if out.HookSpecificOutput.Decision.Behavior != "deny" {
		t.Errorf("behavior = %s", out.HookSpecificOutput.Decision.Behavior)
	}
	if !strings.Contains(out.HookSpecificOutput.Decision.Message, "timeout") {
		t.Errorf("message should include reason: %s", out.HookSpecificOutput.Decision.Message)
	}
}

func TestRunPermissionRequestServerErrorWritesNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	var stdout strings.Builder
	err := RunPermissionRequest("m1", port, writeKey(t), strings.NewReader(permReqStdin), &stdout)
	if err == nil {
		t.Fatal("expected error for server 500")
	}
	// Fail-open: no stdout output means Claude Code falls back to its TUI dialog.
	if stdout.Len() != 0 {
		t.Errorf("stdout should be empty on error, got: %s", stdout.String())
	}
}

func TestRunPermissionRequestAskUserQuestionStaysSilent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("AskUserQuestion must not be relayed to the server")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	stdin := strings.NewReader(`{"hook_event_name":"PermissionRequest","session_id":"cli-uuid","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Pick one","options":[{"label":"A"},{"label":"B"}]}]}}`)
	var stdout strings.Builder
	if err := RunPermissionRequest("m1", port, writeKey(t), stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	// Silence lets the TUI render its native question dialog, which the
	// pending-question card + PTY keystroke flow drives.
	if stdout.Len() != 0 {
		t.Errorf("stdout should be empty for AskUserQuestion, got: %s", stdout.String())
	}
}

func TestRunPermissionRequestUnknownDecisionWritesNothing(t *testing.T) {
	_, port, _, _, _ := permReqServer(t, `{"decision":"shrug"}`)

	var stdout strings.Builder
	if err := RunPermissionRequest("m1", port, writeKey(t), strings.NewReader(permReqStdin), &stdout); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout should be empty for unknown decision, got: %s", stdout.String())
	}
}

// --- RunPreToolUse tests ---

func TestRunPreToolUseBlocksNonSkillWhenFlagExists(t *testing.T) {
	// When a flag file exists, non-Skill tools should be blocked.
	flagDir := t.TempDir()
	flagPath := filepath.Join(flagDir, "skill_enforcement.flag")
	os.WriteFile(flagPath, []byte("enforce"), 0600)

	stdin := strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"ls"}}`)
	var stdout strings.Builder
	if err := RunPreToolUse(flagPath, stdin, &stdout); err != nil {
		t.Fatal(err)
	}

	// Flag file should still exist (only Skill tool deletes it).
	if _, err := os.Stat(flagPath); os.IsNotExist(err) {
		t.Error("flag file should still exist after blocking a non-Skill tool")
	}

	// Stdout should contain a deny decision.
	if stdout.Len() == 0 {
		t.Fatal("expected deny output for non-Skill tool when flag exists, got nothing")
	}
	var out hookDecisionOutput
	if err := json.Unmarshal([]byte(stdout.String()), &out); err != nil {
		t.Fatalf("stdout not valid JSON: %v: %s", err, stdout.String())
	}
	if out.HookSpecificOutput.HookEventName != "PreToolUse" {
		t.Errorf("hookEventName = %s, want PreToolUse", out.HookSpecificOutput.HookEventName)
	}
	if out.HookSpecificOutput.Decision.Behavior != "deny" {
		t.Errorf("behavior = %s, want deny", out.HookSpecificOutput.Decision.Behavior)
	}
}

func TestRunPreToolUseAllowsSkillAndDeletesFlag(t *testing.T) {
	// When a flag file exists and the tool is Skill, allow it and delete the flag.
	flagDir := t.TempDir()
	flagPath := filepath.Join(flagDir, "skill_enforcement.flag")
	os.WriteFile(flagPath, []byte("enforce"), 0600)

	stdin := strings.NewReader(`{"tool_name":"Skill","tool_input":{"skill":"my-skill"}}`)
	var stdout strings.Builder
	if err := RunPreToolUse(flagPath, stdin, &stdout); err != nil {
		t.Fatal(err)
	}

	// Flag file should be deleted after allowing Skill.
	if _, err := os.Stat(flagPath); !os.IsNotExist(err) {
		t.Error("flag file should be deleted after Skill tool is allowed")
	}

	// Stdout should be empty — no hook output means "allow" (pass through).
	if stdout.Len() != 0 {
		t.Errorf("expected no output for Skill tool (pass through), got: %s", stdout.String())
	}
}

func TestRunPreToolUsePassesThroughWhenNoFlag(t *testing.T) {
	// When no flag file exists, all tools should pass through.
	flagPath := filepath.Join(t.TempDir(), "nonexistent.flag")

	stdin := strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"ls"}}`)
	var stdout strings.Builder
	if err := RunPreToolUse(flagPath, stdin, &stdout); err != nil {
		t.Fatal(err)
	}

	// Stdout should be empty — no hook output means "allow" (pass through).
	if stdout.Len() != 0 {
		t.Errorf("expected no output when flag absent, got: %s", stdout.String())
	}
}

func TestRunPreToolUseBlocksMultipleNonSkillToolsPreservingFlag(t *testing.T) {
	// Flag persists across multiple non-Skill denials.
	flagDir := t.TempDir()
	flagPath := filepath.Join(flagDir, "skill_enforcement.flag")
	os.WriteFile(flagPath, []byte("enforce"), 0600)

	for _, toolName := range []string{"Bash", "Read", "Write", "Edit", "WebFetch"} {
		stdin := strings.NewReader(`{"tool_name":"` + toolName + `"}`)
		var stdout strings.Builder
		if err := RunPreToolUse(flagPath, stdin, &stdout); err != nil {
			t.Fatalf("tool %s: %v", toolName, err)
		}
		if stdout.Len() == 0 {
			t.Errorf("tool %s: expected deny output, got nothing", toolName)
		}
		var out hookDecisionOutput
		if err := json.Unmarshal([]byte(stdout.String()), &out); err != nil {
			t.Fatalf("tool %s: stdout not valid JSON: %v", toolName, err)
		}
		if out.HookSpecificOutput.Decision.Behavior != "deny" {
			t.Errorf("tool %s: behavior = %s, want deny", toolName, out.HookSpecificOutput.Decision.Behavior)
		}
	}

	// Flag should still exist.
	if _, err := os.Stat(flagPath); os.IsNotExist(err) {
		t.Error("flag file should persist after blocking non-Skill tools")
	}
}

func TestRunPreToolUseSkillThenNonSkillPassesThrough(t *testing.T) {
	// After Skill deletes the flag, subsequent tools pass through.
	flagDir := t.TempDir()
	flagPath := filepath.Join(flagDir, "skill_enforcement.flag")
	os.WriteFile(flagPath, []byte("enforce"), 0600)

	// First: Skill call deletes the flag.
	stdin := strings.NewReader(`{"tool_name":"Skill","tool_input":{"skill":"my-skill"}}`)
	var stdout strings.Builder
	if err := RunPreToolUse(flagPath, stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 {
		t.Errorf("Skill should pass through silently, got: %s", stdout.String())
	}

	// Second: Bash should now pass through since the flag is gone.
	stdin2 := strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"ls"}}`)
	var stdout2 strings.Builder
	if err := RunPreToolUse(flagPath, stdin2, &stdout2); err != nil {
		t.Fatal(err)
	}
	if stdout2.Len() != 0 {
		t.Errorf("Bash should pass through after flag deleted, got: %s", stdout2.String())
	}
}

func TestRunQuestionForwardsToolInput(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte("{}"))
	}))
	defer srv.Close()

	keyFile := filepath.Join(t.TempDir(), "api.key")
	os.WriteFile(keyFile, []byte("sk-test-key"), 0600)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	stdin := strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"cli-uuid","tool_name":"AskUserQuestion","tool_use_id":"toolu_q","tool_input":{"questions":[{"question":"Which?","options":[{"label":"A"}]}]}}`)
	if err := Run("question", "managed-1", port, keyFile, stdin); err != nil {
		t.Fatal(err)
	}

	if gotBody["event"] != "question" || gotBody["tool_use_id"] != "toolu_q" {
		t.Errorf("body = %v", gotBody)
	}
	ti, ok := gotBody["tool_input"].(map[string]any)
	if !ok {
		t.Fatalf("tool_input missing or wrong type: %v", gotBody["tool_input"])
	}
	if _, ok := ti["questions"]; !ok {
		t.Errorf("tool_input.questions missing: %v", ti)
	}
}
