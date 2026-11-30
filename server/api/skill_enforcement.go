package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// isBuiltinCommand checks whether a name (without the leading /) matches one
// of the CLI's built-in slash commands defined in commands.go.
func isBuiltinCommand(name string) bool {
	target := "/" + name
	for _, cmd := range builtinCommands {
		if cmd.Name == target {
			return true
		}
	}
	// Additional commands not in the commands.go listing but known to exist
	// in the CLI and must not be intercepted.
	switch name {
	case "exit", "login", "logout", "memory", "permissions",
		"terminal-setup", "vim", "approved-tools", "bug",
		"listen", "pr-review", "reload-skills":
		return true
	}
	return false
}

// ParseSkillInvocation checks whether a user message invokes a registered
// skill via the /skillname pattern. It returns the skill name, any trailing
// arguments, and whether the message is a skill invocation at all.
//
// A message is a skill invocation when it starts with "/" followed by a name
// that appears in the registry and is NOT a builtin CLI command.
func ParseSkillInvocation(message string, registry []string) (skillName, args string, isSkill bool) {
	if message == "" || message[0] != '/' {
		return "", "", false
	}

	// Extract the command name (everything between "/" and the first space).
	rest := message[1:]
	name := rest
	var argStr string
	if idx := strings.IndexByte(rest, ' '); idx >= 0 {
		name = rest[:idx]
		argStr = strings.TrimSpace(rest[idx+1:])
	}

	if name == "" {
		return "", "", false
	}

	// Exclude builtin CLI commands.
	if isBuiltinCommand(name) {
		return "", "", false
	}

	// Check the registry.
	for _, registered := range registry {
		if registered == name {
			return name, argStr, true
		}
	}

	return "", "", false
}

// skillNamesForCWD returns a list of registered skill names for a given
// working directory by scanning the same directories as handleListSkills.
func skillNamesForCWD(cwd string) []string {
	home, _ := os.UserHomeDir()

	dirs := []string{
		filepath.Join(cwd, ".claude", "skills"),
	}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".claude", "skills"),
			filepath.Join(home, ".claud-bb", "skills"),
		)
	}

	seen := map[string]bool{}
	var names []string
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			skillFile := filepath.Join(d, entry.Name(), "SKILL.md")
			data, err := os.ReadFile(skillFile)
			if err != nil {
				continue
			}
			name, _ := parseSkillFrontmatter(data)
			if name == "" {
				name = entry.Name()
			}
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

// CleanTranslation converts a /skillname invocation into a natural-language
// instruction that asks the model to call the Skill tool, without using
// language that triggers prompt-injection detection.
func CleanTranslation(skillName, args string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("The user typed /%s", skillName))
	if args != "" {
		b.WriteString(fmt.Sprintf(" %s", args))
	}
	b.WriteString(". ")
	b.WriteString(fmt.Sprintf("Please invoke Skill(\"%s\")", skillName))
	if args != "" {
		b.WriteString(fmt.Sprintf(" with args %q", args))
	}
	b.WriteString(" to handle this request.")
	return b.String()
}

// SkillEnforcementFlagPath returns the path to the flag file used by the
// PreToolUse hook to know when structural enforcement is active for a session.
func SkillEnforcementFlagPath(sessionID string) string {
	return filepath.Join(sessionDir(sessionID), "skill-enforcement.flag")
}

// sessionDir returns the per-session scratch directory, matching the layout
// used by managed/settings.go.
func sessionDir(sessionID string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "claude-controller", "sessions", sessionID)
	}
	return filepath.Join(home, ".claude-controller", "sessions", sessionID)
}

// WriteSkillEnforcementFlag creates the flag file for a session, recording
// which skill is expected.
func WriteSkillEnforcementFlag(sessionID, skillName string) error {
	flagPath := SkillEnforcementFlagPath(sessionID)
	dir := filepath.Dir(flagPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create session dir: %w", err)
	}
	return os.WriteFile(flagPath, []byte(skillName), 0600)
}

// ReadSkillEnforcementFlag reads the skill name from the flag file for a
// session. Returns ("", nil) if the flag file does not exist.
func ReadSkillEnforcementFlag(sessionID string) (string, error) {
	data, err := os.ReadFile(SkillEnforcementFlagPath(sessionID))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// DeleteSkillEnforcementFlag removes the flag file for a session.
func DeleteSkillEnforcementFlag(sessionID string) error {
	err := os.Remove(SkillEnforcementFlagPath(sessionID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// ApplySkillEnforcement applies the enforcement mode logic:
//   - "structural": translate the message cleanly and write a flag file
//   - "prompt": translate the message cleanly but do not write a flag file
//   - "off": return the original message unchanged
func ApplySkillEnforcement(mode, skillName, args, originalMessage, sessionID string) string {
	switch mode {
	case "structural":
		// Write the flag file so the PreToolUse hook can enforce tool ordering
		_ = WriteSkillEnforcementFlag(sessionID, skillName)
		return CleanTranslation(skillName, args)
	case "prompt":
		return CleanTranslation(skillName, args)
	default: // "off" or unknown
		return originalMessage
	}
}
