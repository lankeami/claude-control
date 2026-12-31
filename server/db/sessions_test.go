package db

import (
	"fmt"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// createManagedSession is a test helper that creates a managed session with defaults.
func createManagedSession(t *testing.T, store *Store, cwd string) *Session {
	t.Helper()
	sess, err := store.CreateManagedSession(cwd, `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatalf("CreateManagedSession(%s): %v", cwd, err)
	}
	return sess
}

func TestUpsertSession(t *testing.T) {
	store := newTestStore(t)

	// First upsert creates
	s1, err := store.UpsertSession("mac1", "/project/a", "")
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if s1.ComputerName != "mac1" || s1.ProjectPath != "/project/a" {
		t.Errorf("unexpected session: %+v", s1)
	}

	// Second upsert returns same ID, updates last_seen_at
	s2, err := store.UpsertSession("mac1", "/project/a", "")
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if s2.ID != s1.ID {
		t.Errorf("expected same ID %s, got %s", s1.ID, s2.ID)
	}

	// Different project creates new session
	s3, err := store.UpsertSession("mac1", "/project/b", "")
	if err != nil {
		t.Fatalf("third upsert: %v", err)
	}
	if s3.ID == s1.ID {
		t.Error("expected different ID for different project")
	}
}

func TestListSessions(t *testing.T) {
	store := newTestStore(t)

	store.UpsertSession("mac1", "/project/a", "")
	store.UpsertSession("mac1", "/project/b", "")

	sessions, err := store.ListSessions(false)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Errorf("expected 2 sessions, got %d", len(sessions))
	}
}

func TestArchiveSession(t *testing.T) {
	store := newTestStore(t)

	s, _ := store.UpsertSession("mac1", "/project/a", "")
	err := store.SetArchived(s.ID, true)
	if err != nil {
		t.Fatalf("SetArchived: %v", err)
	}

	// Archived sessions excluded by default
	sessions, _ := store.ListSessions(false)
	if len(sessions) != 0 {
		t.Errorf("expected 0 non-archived sessions, got %d", len(sessions))
	}

	// Included when requested
	sessions, _ = store.ListSessions(true)
	if len(sessions) != 1 {
		t.Errorf("expected 1 session with archived, got %d", len(sessions))
	}
}

func TestCreateManagedSession(t *testing.T) {
	store := newTestStore(t)

	sess, err := store.CreateManagedSession("/tmp/project", `["Bash","Read"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Mode != "managed" {
		t.Errorf("mode=%s, want managed", sess.Mode)
	}
	if sess.CWD != "/tmp/project" {
		t.Errorf("cwd=%s, want /tmp/project", sess.CWD)
	}
	if sess.Initialized {
		t.Error("new session should not be initialized")
	}

	_, err = store.CreateManagedSession("/tmp/project", `["Bash"]`, 50, 5.0, 0)
	if err == nil {
		t.Error("expected error for duplicate cwd, got nil")
	}
}

func TestHeartbeat(t *testing.T) {
	store := newTestStore(t)

	s, _ := store.UpsertSession("mac1", "/project/a", "")
	err := store.Heartbeat(s.ID)
	if err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}

	// Heartbeat for nonexistent session
	err = store.Heartbeat("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent session")
	}
}

func TestAutoContinueDefaults(t *testing.T) {
	store := newTestStore(t)
	sess, err := store.CreateManagedSession("/tmp/test-ac", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sess.MaxContinuations != 5 {
		t.Errorf("expected max_continuations 5, got %d", sess.MaxContinuations)
	}
}

func TestUpdateActivityState(t *testing.T) {
	store := newTestStore(t)
	sess, err := store.CreateManagedSession("/tmp/test-activity", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sess.ActivityState != "idle" {
		t.Errorf("expected initial activity_state='idle', got %q", sess.ActivityState)
	}
	if err := store.UpdateActivityState(sess.ID, "working"); err != nil {
		t.Fatalf("update to working: %v", err)
	}
	updated, _ := store.GetSessionByID(sess.ID)
	if updated.ActivityState != "working" {
		t.Errorf("expected activity_state='working', got %q", updated.ActivityState)
	}
	if err := store.UpdateActivityState(sess.ID, "waiting"); err != nil {
		t.Fatalf("update to waiting: %v", err)
	}
	updated, _ = store.GetSessionByID(sess.ID)
	if updated.ActivityState != "waiting" {
		t.Errorf("expected activity_state='waiting', got %q", updated.ActivityState)
	}
	if err := store.UpdateActivityState(sess.ID, "idle"); err != nil {
		t.Fatalf("update to idle: %v", err)
	}
	updated, _ = store.GetSessionByID(sess.ID)
	if updated.ActivityState != "idle" {
		t.Errorf("expected activity_state='idle', got %q", updated.ActivityState)
	}
}

func TestRecentDirectories(t *testing.T) {
	store := newTestStore(t)

	// Empty store returns empty slice
	dirs, err := store.RecentDirectories(5)
	if err != nil {
		t.Fatalf("RecentDirectories: %v", err)
	}
	if len(dirs) != 0 {
		t.Errorf("expected 0 dirs, got %d", len(dirs))
	}

	// Create some managed sessions
	store.CreateManagedSession("/projects/alpha", `["Bash"]`, 50, 5.0, 0)
	store.CreateManagedSession("/projects/beta", `["Bash"]`, 50, 5.0, 0)

	dirs, err = store.RecentDirectories(5)
	if err != nil {
		t.Fatalf("RecentDirectories: %v", err)
	}
	if len(dirs) != 2 {
		t.Fatalf("expected 2 dirs, got %d", len(dirs))
	}
	// Most recent first
	if dirs[0].Path != "/projects/beta" {
		t.Errorf("dirs[0].Path = %s, want /projects/beta", dirs[0].Path)
	}
	if dirs[0].Name != "beta" {
		t.Errorf("dirs[0].Name = %s, want beta", dirs[0].Name)
	}
	if dirs[1].Path != "/projects/alpha" {
		t.Errorf("dirs[1].Path = %s, want /projects/alpha", dirs[1].Path)
	}
}

func TestRecentDirectories_Limit(t *testing.T) {
	store := newTestStore(t)

	for i := 0; i < 7; i++ {
		store.CreateManagedSession(fmt.Sprintf("/projects/p%d", i), `["Bash"]`, 50, 5.0, 0)
	}

	dirs, err := store.RecentDirectories(5)
	if err != nil {
		t.Fatalf("RecentDirectories: %v", err)
	}
	if len(dirs) != 5 {
		t.Errorf("expected 5 dirs, got %d", len(dirs))
	}
}

func TestRecentDirectories_IncludesArchived(t *testing.T) {
	store := newTestStore(t)

	sess, _ := store.CreateManagedSession("/projects/archived-proj", `["Bash"]`, 50, 5.0, 0)
	store.SetArchived(sess.ID, true)

	dirs, err := store.RecentDirectories(5)
	if err != nil {
		t.Fatalf("RecentDirectories: %v", err)
	}
	if len(dirs) != 1 {
		t.Fatalf("expected 1 dir (archived included), got %d", len(dirs))
	}
	if dirs[0].Path != "/projects/archived-proj" {
		t.Errorf("path = %s, want /projects/archived-proj", dirs[0].Path)
	}
}

func TestRecentDirectories_DeduplicatesCWD(t *testing.T) {
	store := newTestStore(t)

	// Create first session, then delete it so the unique constraint allows a second
	sess1, err := store.CreateManagedSession("/projects/same", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	if err := store.DeleteSession(sess1.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.CreateManagedSession("/projects/same", `["Bash"]`, 50, 5.0, 0); err != nil {
		t.Fatalf("recreate after soft-delete: %v", err)
	}

	dirs, err := store.RecentDirectories(5)
	if err != nil {
		t.Fatalf("RecentDirectories: %v", err)
	}
	if len(dirs) != 1 {
		t.Errorf("expected 1 deduplicated dir, got %d", len(dirs))
	}
}

func TestCreateManagedSession_AfterSoftDelete(t *testing.T) {
	store := newTestStore(t)

	sess1, err := store.CreateManagedSession("/projects/recycle", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	if err := store.DeleteSession(sess1.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	sess2, err := store.CreateManagedSession("/projects/recycle", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatalf("recreate after soft-delete: %v", err)
	}
	if sess2.ID == sess1.ID {
		t.Errorf("expected new session ID, got same: %s", sess2.ID)
	}
	if sess2.CWD != "/projects/recycle" {
		t.Errorf("cwd=%s, want /projects/recycle", sess2.CWD)
	}
}

func TestUpsertSession_AfterSoftDelete(t *testing.T) {
	store := newTestStore(t)

	s1, err := store.UpsertSession("mac1", "/proj", "")
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if err := store.DeleteSession(s1.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	s2, err := store.UpsertSession("mac1", "/proj", "")
	if err != nil {
		t.Fatalf("upsert after soft-delete: %v", err)
	}
	if s2.ID == s1.ID {
		t.Errorf("expected new session ID after soft-delete, got same: %s", s2.ID)
	}
}

func TestClearSession(t *testing.T) {
	store := newTestStore(t)
	sess, err := store.CreateManagedSession("/tmp/test-clear", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate some usage: add messages, set initialized
	store.CreateMessage(sess.ID, "user", "hello", 0)
	store.CreateMessage(sess.ID, "assistant", "hi there", 0)
	store.SetInitialized(sess.ID)
	store.UpdateActivityState(sess.ID, "waiting")

	oldSessionID := sess.ClaudeSessionID

	// Clear the session
	if err := store.ClearSession(sess.ID); err != nil {
		t.Fatalf("ClearSession: %v", err)
	}

	// Verify messages deleted
	msgs, err := store.ListMessages(sess.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(msgs) != 0 {
		t.Errorf("expected 0 messages after clear, got %d", len(msgs))
	}

	// Verify session state reset
	updated, err := store.GetSessionByID(sess.ID)
	if err != nil {
		t.Fatalf("GetSessionByID: %v", err)
	}
	if updated.Initialized {
		t.Error("expected initialized=false after clear")
	}
	if updated.ActivityState != "idle" {
		t.Errorf("expected activity_state='idle', got %q", updated.ActivityState)
	}
	if updated.ClaudeSessionID == oldSessionID {
		t.Error("expected new claude_session_id after clear")
	}
	if updated.ClaudeSessionID == "" {
		t.Error("expected non-empty claude_session_id after clear")
	}

	// Verify settings preserved
	if updated.CWD != "/tmp/test-clear" {
		t.Errorf("expected cwd preserved, got %q", updated.CWD)
	}
	if updated.AllowedTools != `["Bash"]` {
		t.Errorf("expected allowed_tools preserved, got %q", updated.AllowedTools)
	}
	if updated.MaxTurns != 50 {
		t.Errorf("expected max_turns preserved, got %d", updated.MaxTurns)
	}
}

func TestResetStaleActivityStates(t *testing.T) {
	store := newTestStore(t)
	s1, _ := store.CreateManagedSession("/tmp/stale1", `["Bash"]`, 50, 5.0, 0)
	s2, _ := store.CreateManagedSession("/tmp/stale2", `["Bash"]`, 50, 5.0, 0)
	store.UpdateActivityState(s1.ID, "working")
	store.UpdateActivityState(s2.ID, "waiting")
	if err := store.ResetStaleActivityStates(); err != nil {
		t.Fatalf("reset stale: %v", err)
	}
	got1, _ := store.GetSessionByID(s1.ID)
	if got1.ActivityState != "idle" {
		t.Errorf("s1: expected 'idle', got %q", got1.ActivityState)
	}
	got2, _ := store.GetSessionByID(s2.ID)
	if got2.ActivityState != "waiting" {
		t.Errorf("s2: expected 'waiting' (unchanged), got %q", got2.ActivityState)
	}
}

func TestGetManagedSessionNamesByCliIDs(t *testing.T) {
	store := newTestStore(t)

	// Create managed session with a CLI session ID and a user-defined name
	sess1, err := store.CreateManagedSession("/tmp/proj-a", "", 10, 5.0, 0)
	if err != nil {
		t.Fatalf("create managed session 1: %v", err)
	}
	if _, err := store.db.Exec(
		`UPDATE sessions SET claude_session_id = ?, name = ? WHERE id = ?`,
		"cli-uuid-named", "auth JWT refactor", sess1.ID,
	); err != nil {
		t.Fatalf("set cli session id + name: %v", err)
	}

	// Create managed session with a CLI session ID but NO name
	sess2, err := store.CreateManagedSession("/tmp/proj-b", "", 10, 5.0, 0)
	if err != nil {
		t.Fatalf("create managed session 2: %v", err)
	}
	if _, err := store.db.Exec(
		`UPDATE sessions SET claude_session_id = ? WHERE id = ?`,
		"cli-uuid-unnamed", sess2.ID,
	); err != nil {
		t.Fatalf("set cli session id: %v", err)
	}

	t.Run("returns name for matching CLI session with name set", func(t *testing.T) {
		got, err := store.GetManagedSessionNamesByCliIDs([]string{"cli-uuid-named", "cli-uuid-unnamed", "cli-uuid-unknown"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("expected 1 entry, got %d: %v", len(got), got)
		}
		if got["cli-uuid-named"] != "auth JWT refactor" {
			t.Errorf("expected 'auth JWT refactor', got %q", got["cli-uuid-named"])
		}
	})

	t.Run("returns empty map for empty input without querying", func(t *testing.T) {
		got, err := store.GetManagedSessionNamesByCliIDs([]string{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("expected empty map, got %v", got)
		}
	})

	t.Run("returns empty map when no IDs match", func(t *testing.T) {
		got, err := store.GetManagedSessionNamesByCliIDs([]string{"does-not-exist"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("expected empty map, got %v", got)
		}
	})
}

func TestRotateClaudeSessionID(t *testing.T) {
	store := newTestStore(t)
	sess, err := store.CreateManagedSession("/tmp/rotate", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateClaudeSessionID(sess.ID, "old-claude-id"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetInitialized(sess.ID); err != nil {
		t.Fatal(err)
	}

	newID, err := store.RotateClaudeSessionID(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if newID == "" || newID == "old-claude-id" {
		t.Fatalf("newID = %q, want fresh UUID", newID)
	}

	updated, err := store.GetSessionByID(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ClaudeSessionID != newID {
		t.Fatalf("claude_session_id = %q, want %q", updated.ClaudeSessionID, newID)
	}
	if updated.Initialized {
		t.Fatal("initialized should be reset by rotation")
	}
}

func TestSessionAgent_DefaultsClaude(t *testing.T) {
	store := newTestStore(t)
	sess, err := store.CreateManagedSession("/tmp/agent-default", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Agent != "claude" {
		t.Errorf("agent=%q, want claude", sess.Agent)
	}
	got, _ := store.GetSessionByID(sess.ID)
	if got.Agent != "claude" {
		t.Errorf("re-read agent=%q, want claude", got.Agent)
	}
}

func TestSessionAgent_ExplicitValue(t *testing.T) {
	store := newTestStore(t)
	sess, err := store.CreateManagedSession("/tmp/agent-codex", `["Bash"]`, 50, 5.0, 0, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Agent != "codex" {
		t.Errorf("agent=%q, want codex", sess.Agent)
	}
}

func TestSessionAgent_PreMigrationRowsDefaultClaude(t *testing.T) {
	store := newTestStore(t)
	// Simulate a pre-migration row by inserting without the agent column value
	_, err := store.QueryRows("INSERT INTO sessions (id, computer_name, project_path, mode, cwd, status) VALUES ('legacy-id', '__managed__', '/tmp/legacy', 'managed', '/tmp/legacy', 'idle')")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.GetSessionByID("legacy-id")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Agent != "claude" {
		t.Errorf("legacy row agent=%q, want claude", sess.Agent)
	}
}

func TestSessionAgent_HookSessionsDefaultClaude(t *testing.T) {
	store := newTestStore(t)
	sess, err := store.UpsertSession("mac1", "/project/agent-test", "")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Agent != "claude" {
		t.Errorf("hook session agent=%q, want claude", sess.Agent)
	}
}

func TestSkillEnforcementMode_DefaultStructural(t *testing.T) {
	store := newTestStore(t)
	sess := createManagedSession(t, store, "/tmp/enforcement-default")
	got, err := store.GetSkillEnforcementMode(sess.ID)
	if err != nil {
		t.Fatalf("GetSkillEnforcementMode: %v", err)
	}
	if got != "structural" {
		t.Errorf("default enforcement mode=%q, want structural", got)
	}
}

func TestSkillEnforcementMode_HookSessionDefault(t *testing.T) {
	store := newTestStore(t)

	sess, err := store.UpsertSession("mac1", "/project/skill-enforce", "")
	if err != nil {
		t.Fatal(err)
	}
	if sess.SkillEnforcementMode != "structural" {
		t.Errorf("hook session skill_enforcement_mode=%q, want structural", sess.SkillEnforcementMode)
	}
}

func TestSkillEnforcementMode_SetAndGet(t *testing.T) {
	store := newTestStore(t)
	sess := createManagedSession(t, store, "/tmp/enforcement-set")

	for _, mode := range []string{"prompt", "off", "structural"} {
		if err := store.SetSkillEnforcementMode(sess.ID, mode); err != nil {
			t.Fatalf("SetSkillEnforcementMode(%q): %v", mode, err)
		}
		got, err := store.GetSkillEnforcementMode(sess.ID)
		if err != nil {
			t.Fatalf("GetSkillEnforcementMode after set(%q): %v", mode, err)
		}
		if got != mode {
			t.Errorf("enforcement mode=%q after set(%q)", got, mode)
		}
	}
}

func TestSkillEnforcementMode_InvalidModeRejected(t *testing.T) {
	store := newTestStore(t)
	sess := createManagedSession(t, store, "/tmp/enforcement-invalid")

	err := store.SetSkillEnforcementMode(sess.ID, "bogus")
	if err == nil {
		t.Fatal("expected error for invalid enforcement mode, got nil")
	}
}

func TestSkillEnforcementMode_SessionJSON(t *testing.T) {
	store := newTestStore(t)
	sess := createManagedSession(t, store, "/tmp/enforcement-json")
	if err := store.SetSkillEnforcementMode(sess.ID, "prompt"); err != nil {
		t.Fatalf("SetSkillEnforcementMode: %v", err)
	}
	updated, err := store.GetSessionByID(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.SkillEnforcementMode != "prompt" {
		t.Errorf("session JSON field=%q, want prompt", updated.SkillEnforcementMode)
	}
}

func TestSkillEnforcementMode_PreMigrationRowsDefaultStructural(t *testing.T) {
	store := newTestStore(t)

	// Simulate a pre-migration row
	_, err := store.QueryRows("INSERT INTO sessions (id, computer_name, project_path, mode, cwd, status) VALUES ('legacy-skill-id', '__managed__', '/tmp/legacy-skill', 'managed', '/tmp/legacy-skill', 'idle')")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.GetSessionByID("legacy-skill-id")
	if err != nil {
		t.Fatal(err)
	}
	if sess.SkillEnforcementMode != "structural" {
		t.Errorf("legacy row skill_enforcement_mode=%q, want structural", sess.SkillEnforcementMode)
	}
}

func TestSetMaxContinuations(t *testing.T) {
	store := newTestStore(t)
	sess := createManagedSession(t, store, "/tmp/set-max-continuations")
	if err := store.SetMaxContinuations(sess.ID, 0); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxContinuations != 0 {
		t.Fatalf("max_continuations = %d, want 0", got.MaxContinuations)
	}
	// A soft-deleted session is left alone.
	if err := store.DeleteSession(sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMaxContinuations(sess.ID, 7); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.db.QueryRow(`SELECT max_continuations FROM sessions WHERE id = ?`, sess.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("soft-deleted session max_continuations = %d, want 0 (unchanged)", n)
	}
}

func TestSetCompactEveryNContinues(t *testing.T) {
	store := newTestStore(t)
	sess := createManagedSession(t, store, "/tmp/set-compact-every-n")
	if err := store.SetCompactEveryNContinues(sess.ID, 3); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CompactEveryNContinues != 3 {
		t.Fatalf("compact_every_n_continues = %d, want 3", got.CompactEveryNContinues)
	}

	// A soft-deleted session is left alone.
	if err := store.DeleteSession(sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetCompactEveryNContinues(sess.ID, 9); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.db.QueryRow(`SELECT compact_every_n_continues FROM sessions WHERE id = ?`, sess.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("soft-deleted session compact_every_n_continues = %d, want 3 (unchanged)", n)
	}
}

func TestSetTurnCount(t *testing.T) {
	store := newTestStore(t)
	sess := createManagedSession(t, store, "/tmp/set-turn-count")
	if err := store.SetTurnCount(sess.ID, 7); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TurnCount != 7 {
		t.Fatalf("turn_count = %d, want 7", got.TurnCount)
	}

	// A soft-deleted session is left alone.
	if err := store.DeleteSession(sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTurnCount(sess.ID, 3); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.db.QueryRow(`SELECT turn_count FROM sessions WHERE id = ?`, sess.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 7 {
		t.Fatalf("soft-deleted session turn_count = %d, want 7 (unchanged)", n)
	}
}
