package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaychinthrajah/claude-controller/server/hooksignal"
)

// injectionFlaggedWords are terms that Claude's safety training treats as
// prompt-injection markers. CleanTranslation must never emit any of them.
var injectionFlaggedWords = []string{
	"MANDATORY",
	"non-negotiable",
	"MUST",
	"DO NOT SKIP",
	"infrastructure requirement",
	"CRITICAL",
	"OVERRIDE",
	"INSTRUCTION",
	"SYSTEM",
	"[MANDATORY",
	"[CRITICAL",
	"IMPORTANT:",
	"YOU MUST",
	"ALWAYS",
}

// --- CleanTranslation tests ---

func TestCleanTranslationNoInjectionLanguage(t *testing.T) {
	cases := []struct {
		skillName string
		args      string
	}{
		{"autoship", ""},
		{"autoship", "#352"},
		{"git-ship-pr", ""},
		{"git-issue-create", "fix the bug"},
		{"make", "build"},
		{"deploy", "staging --force"},
	}

	for _, tc := range cases {
		label := tc.skillName
		if tc.args != "" {
			label += " " + tc.args
		}
		t.Run(label, func(t *testing.T) {
			result := CleanTranslation(tc.skillName, tc.args)
			if result == "" {
				t.Fatal("CleanTranslation returned empty string")
			}
			upper := strings.ToUpper(result)
			for _, word := range injectionFlaggedWords {
				if strings.Contains(upper, strings.ToUpper(word)) {
					t.Errorf("CleanTranslation output contains injection-flagged word %q:\n%s", word, result)
				}
			}
		})
	}
}

func TestCleanTranslationContainsSkillCall(t *testing.T) {
	result := CleanTranslation("autoship", "#352")
	if !strings.Contains(result, `Skill("autoship")`) {
		t.Errorf("CleanTranslation missing Skill(\"autoship\") call:\n%s", result)
	}
	if !strings.Contains(result, "#352") {
		t.Errorf("CleanTranslation missing args '#352':\n%s", result)
	}
}

func TestCleanTranslationNoArgs(t *testing.T) {
	result := CleanTranslation("git-ship-pr", "")
	if !strings.Contains(result, `Skill("git-ship-pr")`) {
		t.Errorf("CleanTranslation missing Skill call:\n%s", result)
	}
	// Should not contain "Pass these arguments" or similar when no args
	if strings.Contains(strings.ToLower(result), "argument") && strings.Contains(result, ":") {
		// Only flag if it looks like it's presenting empty args
		lower := strings.ToLower(result)
		if strings.Contains(lower, "pass these arguments") || strings.Contains(lower, "arguments:") {
			t.Errorf("CleanTranslation mentions arguments when none were given:\n%s", result)
		}
	}
}

func TestCleanTranslationPreservesOriginalCommand(t *testing.T) {
	result := CleanTranslation("autoship", "#352")
	// The translated message should reference the original /skillname command
	if !strings.Contains(result, "/autoship") {
		t.Errorf("CleanTranslation should reference original /autoship command:\n%s", result)
	}
}

// --- ParseSkillInvocation tests ---

func TestParseSkillInvocation(t *testing.T) {
	registry := []string{"autoship", "git-issue-create", "git-ship-pr", "make"}

	tests := []struct {
		name      string
		message   string
		registry  []string
		wantSkill string
		wantArgs  string
		wantIs    bool
	}{
		{
			name:      "simple skill invocation",
			message:   "/autoship",
			registry:  registry,
			wantSkill: "autoship",
			wantArgs:  "",
			wantIs:    true,
		},
		{
			name:      "skill with args",
			message:   `/autoship "Add feature X"`,
			registry:  registry,
			wantSkill: "autoship",
			wantArgs:  `"Add feature X"`,
			wantIs:    true,
		},
		{
			name:      "skill with hash args",
			message:   "/autoship #352",
			registry:  registry,
			wantSkill: "autoship",
			wantArgs:  "#352",
			wantIs:    true,
		},
		{
			name:      "hyphenated skill name",
			message:   "/git-issue-create fix the bug",
			registry:  registry,
			wantSkill: "git-issue-create",
			wantArgs:  "fix the bug",
			wantIs:    true,
		},
		{
			name:      "not a skill invocation (plain text)",
			message:   "please fix the bug",
			registry:  registry,
			wantSkill: "",
			wantArgs:  "",
			wantIs:    false,
		},
		{
			name:      "not in registry",
			message:   "/unknown-skill foo",
			registry:  registry,
			wantSkill: "",
			wantArgs:  "",
			wantIs:    false,
		},
		{
			name:      "empty message",
			message:   "",
			registry:  registry,
			wantSkill: "",
			wantArgs:  "",
			wantIs:    false,
		},
		{
			name:      "just a slash",
			message:   "/",
			registry:  registry,
			wantSkill: "",
			wantArgs:  "",
			wantIs:    false,
		},
		{
			name:      "empty registry",
			message:   "/autoship",
			registry:  nil,
			wantSkill: "",
			wantArgs:  "",
			wantIs:    false,
		},
		{
			name:      "case sensitive -- exact match only",
			message:   "/Autoship",
			registry:  registry,
			wantSkill: "",
			wantArgs:  "",
			wantIs:    false,
		},
		{
			name:      "skill name with trailing whitespace",
			message:   "/autoship   ",
			registry:  registry,
			wantSkill: "autoship",
			wantArgs:  "",
			wantIs:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			skill, args, isSkill := ParseSkillInvocation(tt.message, tt.registry)
			if skill != tt.wantSkill {
				t.Errorf("skill=%q, want %q", skill, tt.wantSkill)
			}
			if args != tt.wantArgs {
				t.Errorf("args=%q, want %q", args, tt.wantArgs)
			}
			if isSkill != tt.wantIs {
				t.Errorf("isSkill=%v, want %v", isSkill, tt.wantIs)
			}
		})
	}
}

func TestBuiltinCommandsNotIntercepted(t *testing.T) {
	registry := []string{"autoship", "git-issue-create", "git-ship-pr", "make"}

	builtins := []string{
		"/compact",
		"/clear",
		"/exit",
		"/help",
		"/reload-skills",
		"/config",
		"/cost",
		"/doctor",
		"/init",
		"/login",
		"/logout",
		"/memory",
		"/model",
		"/permissions",
		"/review",
		"/status",
		"/terminal-setup",
		"/vim",
	}

	for _, cmd := range builtins {
		t.Run(cmd, func(t *testing.T) {
			_, _, isSkill := ParseSkillInvocation(cmd, registry)
			if isSkill {
				t.Errorf("builtin command %q was intercepted as a skill", cmd)
			}
		})
	}
}

// --- skillNamesForCWD tests ---

func TestSkillNamesForCWD(t *testing.T) {
	dir := t.TempDir()

	// Create a project-level skill
	skillDir := filepath.Join(dir, ".claude", "skills", "autoship")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: autoship\n---\nBody"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create another skill
	skillDir2 := filepath.Join(dir, ".claude", "skills", "deploy")
	if err := os.MkdirAll(skillDir2, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir2, "SKILL.md"), []byte("---\nname: deploy\n---\nBody"), 0644); err != nil {
		t.Fatal(err)
	}

	names := skillNamesForCWD(dir)
	if len(names) < 2 {
		t.Fatalf("expected at least 2 skill names, got %d: %v", len(names), names)
	}

	found := map[string]bool{}
	for _, n := range names {
		found[n] = true
	}
	if !found["autoship"] {
		t.Error("missing 'autoship' in skill names")
	}
	if !found["deploy"] {
		t.Error("missing 'deploy' in skill names")
	}
}

// --- Three-mode behavior tests ---

func TestSkillEnforcementStructural(t *testing.T) {
	// In structural mode: CleanTranslation is applied AND a flag file is written.
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".claude", "skills", "autoship")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: autoship\n---\nBody"), 0644); err != nil {
		t.Fatal(err)
	}

	registry := skillNamesForCWD(dir)
	skillName, args, isSkill := ParseSkillInvocation("/autoship #352", registry)
	if !isSkill {
		t.Fatal("expected isSkill=true")
	}

	mode := "structural"

	// Structural mode: translation happens
	translated := ApplySkillEnforcement(mode, skillName, args, "/autoship #352", "test-session")
	if translated == "/autoship #352" {
		t.Error("structural mode should translate the message, got original back")
	}
	if !strings.Contains(translated, `Skill("autoship")`) {
		t.Errorf("structural mode translation missing Skill() call:\n%s", translated)
	}

	// Structural mode: flag file should exist
	flagPath := SkillEnforcementFlagPath("test-session")
	if flagPath == "" {
		t.Fatal("SkillEnforcementFlagPath returned empty string")
	}
	if _, err := os.Stat(flagPath); os.IsNotExist(err) {
		t.Error("structural mode should create a flag file")
	}

	// Verify no injection-flagged language
	upper := strings.ToUpper(translated)
	for _, word := range injectionFlaggedWords {
		if strings.Contains(upper, strings.ToUpper(word)) {
			t.Errorf("structural translation contains injection-flagged word %q:\n%s", word, translated)
		}
	}

	// Cleanup
	os.Remove(flagPath)
}

func TestSkillEnforcementPromptOnly(t *testing.T) {
	// In prompt mode: CleanTranslation is applied but NO flag file is written.
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".claude", "skills", "autoship")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: autoship\n---\nBody"), 0644); err != nil {
		t.Fatal(err)
	}

	registry := skillNamesForCWD(dir)
	skillName, args, isSkill := ParseSkillInvocation("/autoship #352", registry)
	if !isSkill {
		t.Fatal("expected isSkill=true")
	}

	mode := "prompt"

	translated := ApplySkillEnforcement(mode, skillName, args, "/autoship #352", "test-session-prompt")
	if translated == "/autoship #352" {
		t.Error("prompt mode should translate the message, got original back")
	}
	if !strings.Contains(translated, `Skill("autoship")`) {
		t.Errorf("prompt mode translation missing Skill() call:\n%s", translated)
	}

	// Prompt mode: NO flag file should be written
	flagPath := SkillEnforcementFlagPath("test-session-prompt")
	if _, err := os.Stat(flagPath); err == nil {
		t.Error("prompt mode should NOT create a flag file")
		os.Remove(flagPath)
	}

	// Verify no injection-flagged language
	upper := strings.ToUpper(translated)
	for _, word := range injectionFlaggedWords {
		if strings.Contains(upper, strings.ToUpper(word)) {
			t.Errorf("prompt translation contains injection-flagged word %q:\n%s", word, translated)
		}
	}
}

func TestSkillEnforcementOff(t *testing.T) {
	// In off mode: message passes through unchanged.
	mode := "off"

	original := "/autoship #352"
	result := ApplySkillEnforcement(mode, "autoship", "#352", original, "test-session-off")
	if result != original {
		t.Errorf("off mode should return original message unchanged\ngot:  %q\nwant: %q", result, original)
	}

	// Off mode: NO flag file should be written
	flagPath := SkillEnforcementFlagPath("test-session-off")
	if _, err := os.Stat(flagPath); err == nil {
		t.Error("off mode should NOT create a flag file")
		os.Remove(flagPath)
	}
}

// --- Flag file management tests ---

func TestSkillEnforcementFlagPath(t *testing.T) {
	path := SkillEnforcementFlagPath("my-session-123")
	if path == "" {
		t.Fatal("SkillEnforcementFlagPath returned empty string")
	}
	if !strings.Contains(path, "my-session-123") {
		t.Errorf("flag path should contain session ID, got %q", path)
	}
}

func TestWriteAndReadFlagFile(t *testing.T) {
	sessionID := "test-flag-" + t.Name()
	flagPath := SkillEnforcementFlagPath(sessionID)

	// Should not exist initially
	if _, err := os.Stat(flagPath); err == nil {
		t.Fatal("flag file should not exist before WriteSkillEnforcementFlag")
	}

	// Write flag file
	if err := WriteSkillEnforcementFlag(sessionID, "autoship"); err != nil {
		t.Fatalf("WriteSkillEnforcementFlag: %v", err)
	}

	// Should exist now
	if _, err := os.Stat(flagPath); os.IsNotExist(err) {
		t.Fatal("flag file should exist after WriteSkillEnforcementFlag")
	}

	// Read it back
	skill, err := ReadSkillEnforcementFlag(sessionID)
	if err != nil {
		t.Fatalf("ReadSkillEnforcementFlag: %v", err)
	}
	if skill != "autoship" {
		t.Errorf("ReadSkillEnforcementFlag=%q, want 'autoship'", skill)
	}

	// Delete it
	if err := DeleteSkillEnforcementFlag(sessionID); err != nil {
		t.Fatalf("DeleteSkillEnforcementFlag: %v", err)
	}
	if _, err := os.Stat(flagPath); !os.IsNotExist(err) {
		t.Error("flag file should be gone after DeleteSkillEnforcementFlag")
	}
}

func TestReadFlagFileNotFound(t *testing.T) {
	skill, err := ReadSkillEnforcementFlag("nonexistent-session")
	if err != nil {
		t.Fatalf("ReadSkillEnforcementFlag should not error for missing file: %v", err)
	}
	if skill != "" {
		t.Errorf("ReadSkillEnforcementFlag should return empty for missing file, got %q", skill)
	}
}

// --- Integration test ---

func TestSkillEnforcementIntegration(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".claude", "skills", "autoship")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: autoship\n---\nBody"), 0644); err != nil {
		t.Fatal(err)
	}

	registry := skillNamesForCWD(dir)
	skill, args, isSkill := ParseSkillInvocation("/autoship #352", registry)

	if !isSkill {
		t.Fatal("expected isSkill=true")
	}
	if skill != "autoship" {
		t.Errorf("skill=%q, want 'autoship'", skill)
	}
	if args != "#352" {
		t.Errorf("args=%q, want '#352'", args)
	}

	translated := CleanTranslation(skill, args)
	if !strings.Contains(translated, `Skill("autoship")`) {
		t.Errorf("CleanTranslation missing Skill invocation:\n%s", translated)
	}
	if !strings.Contains(translated, "#352") {
		t.Errorf("CleanTranslation missing args:\n%s", translated)
	}

	// Verify clean language
	upper := strings.ToUpper(translated)
	for _, word := range injectionFlaggedWords {
		if strings.Contains(upper, strings.ToUpper(word)) {
			t.Errorf("translation contains injection-flagged word %q:\n%s", word, translated)
		}
	}

	// Non-skill messages should pass through unchanged.
	_, _, isSkill2 := ParseSkillInvocation("fix a bug", registry)
	if isSkill2 {
		t.Error("plain text message should not be a skill invocation")
	}

	// Builtin commands should not be intercepted.
	_, _, isSkill3 := ParseSkillInvocation("/compact", registry)
	if isSkill3 {
		t.Error("/compact should not be intercepted as a skill")
	}
}

// --- End-to-end integration test (Step 12) ---

// hookDecision is the JSON envelope written to stdout by RunPreToolUse when it
// blocks a tool call, matching the Claude Code hook protocol.
type hookDecision struct {
	HookSpecificOutput struct {
		HookEventName string `json:"hookEventName"`
		Decision      struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		} `json:"decision"`
	} `json:"hookSpecificOutput"`
}

// TestSkillEnforcementEndToEnd exercises the complete structural enforcement
// flow across the api and hooksignal packages:
//
//  1. Parse a /skillname invocation and apply structural enforcement
//     (translates the message and writes a flag file).
//  2. A PreToolUse check for a non-Skill tool is blocked.
//  3. A second non-Skill tool is also blocked (flag persists).
//  4. The Skill tool is allowed and the flag file is deleted.
//  5. After deletion, a non-Skill tool passes through (no enforcement).
//
// This verifies that the api layer (ParseSkillInvocation, ApplySkillEnforcement,
// flag file management) and the hooksignal layer (RunPreToolUse) integrate
// correctly to enforce structural skill invocation ordering.
func TestSkillEnforcementEndToEnd(t *testing.T) {
	// --- Setup: create a project skill directory ---
	projectDir := t.TempDir()
	skillDir := filepath.Join(projectDir, ".claude", "skills", "deploy")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: deploy\n---\nDeploy skill body"), 0644); err != nil {
		t.Fatal(err)
	}

	sessionID := "e2e-integration-" + t.Name()

	// --- Step 1: Parse and apply structural enforcement ---
	registry := skillNamesForCWD(projectDir)
	skillName, args, isSkill := ParseSkillInvocation("/deploy staging --force", registry)
	if !isSkill {
		t.Fatal("expected /deploy to be recognized as a skill invocation")
	}
	if skillName != "deploy" {
		t.Fatalf("skillName=%q, want deploy", skillName)
	}
	if args != "staging --force" {
		t.Fatalf("args=%q, want 'staging --force'", args)
	}

	translated := ApplySkillEnforcement("structural", skillName, args, "/deploy staging --force", sessionID)

	// Translated message should reference Skill() and not be the original.
	if translated == "/deploy staging --force" {
		t.Fatal("structural enforcement should translate the message")
	}
	if !strings.Contains(translated, `Skill("deploy")`) {
		t.Fatalf("translated message missing Skill(\"deploy\"):\n%s", translated)
	}

	// No injection-flagged language.
	upper := strings.ToUpper(translated)
	for _, word := range injectionFlaggedWords {
		if strings.Contains(upper, strings.ToUpper(word)) {
			t.Fatalf("translated message contains injection-flagged word %q:\n%s", word, translated)
		}
	}

	// Flag file must exist after structural enforcement.
	flagPath := SkillEnforcementFlagPath(sessionID)
	if _, err := os.Stat(flagPath); os.IsNotExist(err) {
		t.Fatal("flag file should exist after structural enforcement")
	}
	t.Cleanup(func() { os.Remove(flagPath) })

	// Verify the flag file contains the expected skill name.
	flagContent, err := ReadSkillEnforcementFlag(sessionID)
	if err != nil {
		t.Fatalf("ReadSkillEnforcementFlag: %v", err)
	}
	if flagContent != "deploy" {
		t.Fatalf("flag file content=%q, want deploy", flagContent)
	}

	// --- Step 2: PreToolUse blocks a non-Skill tool (Bash) ---
	{
		stdin := strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"echo hello"}}`)
		var stdout strings.Builder
		if err := hooksignal.RunPreToolUse(flagPath, stdin, &stdout); err != nil {
			t.Fatalf("RunPreToolUse(Bash): %v", err)
		}
		if stdout.Len() == 0 {
			t.Fatal("RunPreToolUse should block Bash when flag file exists")
		}

		var dec hookDecision
		if err := json.Unmarshal([]byte(stdout.String()), &dec); err != nil {
			t.Fatalf("block output is not valid JSON: %v\nraw: %s", err, stdout.String())
		}
		if dec.HookSpecificOutput.HookEventName != "PreToolUse" {
			t.Errorf("hookEventName=%q, want PreToolUse", dec.HookSpecificOutput.HookEventName)
		}
		if dec.HookSpecificOutput.Decision.Behavior != "block" {
			t.Errorf("behavior=%q, want block", dec.HookSpecificOutput.Decision.Behavior)
		}
		if !strings.Contains(dec.HookSpecificOutput.Decision.Message, "deploy") {
			t.Errorf("block message should reference skill name 'deploy': %s", dec.HookSpecificOutput.Decision.Message)
		}

		// Flag file must still exist (blocking does not consume it).
		if _, err := os.Stat(flagPath); os.IsNotExist(err) {
			t.Fatal("flag file should persist after blocking a non-Skill tool")
		}
	}

	// --- Step 3: A second non-Skill tool (Read) is also blocked ---
	{
		stdin := strings.NewReader(`{"tool_name":"Read","tool_input":{"file_path":"/etc/passwd"}}`)
		var stdout strings.Builder
		if err := hooksignal.RunPreToolUse(flagPath, stdin, &stdout); err != nil {
			t.Fatalf("RunPreToolUse(Read): %v", err)
		}
		if stdout.Len() == 0 {
			t.Fatal("RunPreToolUse should block Read when flag file exists")
		}

		var dec hookDecision
		json.Unmarshal([]byte(stdout.String()), &dec)
		if dec.HookSpecificOutput.Decision.Behavior != "block" {
			t.Errorf("second non-Skill tool: behavior=%q, want block", dec.HookSpecificOutput.Decision.Behavior)
		}
	}

	// --- Step 4: Skill tool is allowed and flag is deleted ---
	{
		stdin := strings.NewReader(`{"tool_name":"Skill","tool_input":{"skill":"deploy","args":"staging --force"}}`)
		var stdout strings.Builder
		if err := hooksignal.RunPreToolUse(flagPath, stdin, &stdout); err != nil {
			t.Fatalf("RunPreToolUse(Skill): %v", err)
		}

		// Skill tool should pass through silently (no stdout = allow).
		if stdout.Len() != 0 {
			t.Errorf("Skill tool should pass through silently, got: %s", stdout.String())
		}

		// Flag file must be deleted (enforcement satisfied).
		if _, err := os.Stat(flagPath); !os.IsNotExist(err) {
			t.Fatal("flag file should be deleted after Skill tool is allowed")
		}
	}

	// --- Step 5: After flag deletion, non-Skill tools pass through ---
	{
		stdin := strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"make deploy"}}`)
		var stdout strings.Builder
		if err := hooksignal.RunPreToolUse(flagPath, stdin, &stdout); err != nil {
			t.Fatalf("RunPreToolUse(Bash after Skill): %v", err)
		}

		// No flag file = pass through silently.
		if stdout.Len() != 0 {
			t.Errorf("Bash should pass through after flag deleted, got: %s", stdout.String())
		}
	}
}
