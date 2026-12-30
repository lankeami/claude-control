package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// Issue #314: every reap must leave a durable system message row.
func TestReapInsertsSystemMessage(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	sess, err := store.CreateManagedSession(t.TempDir(), "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	mgr := managed.NewManager(managed.Config{ClaudeBin: "cat"})
	WireReaper(mgr, store)

	proc, err := mgr.EnsureProcess(sess.ID, managed.SpawnOpts{CWD: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	proc.LastActivity = time.Now().Add(-1 * time.Hour)

	mgr.ReapIdle(30 * time.Minute)

	select {
	case <-proc.Done:
	case <-time.After(5 * time.Second):
		t.Fatal("process was not reaped")
	}

	// The reap callback runs synchronously inside ReapIdle, but poll briefly
	// to stay robust if it ever moves to a goroutine.
	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs, err := store.ListMessages(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range msgs {
			if m.Role == "system" {
				if !strings.Contains(m.Content, sess.ID) {
					t.Errorf("system message %q does not name the session %s", m.Content, sess.ID)
				}
				if !strings.Contains(m.Content, "idle") {
					t.Errorf("system message %q does not mention idle duration", m.Content)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no system message recorded for reaped session; got %d messages", len(msgs))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// WireReaper must also give the manager a background-activity probe that keeps
// a session with no claude transcript mapping reapable (zero time).
func TestWireReaperSetsBackgroundProbe(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	mgr := managed.NewManager(managed.Config{ClaudeBin: "cat"})
	WireReaper(mgr, store)

	// Unknown session: probe must return the zero time, not panic.
	if got := mgr.BackgroundActivity("no-such-session"); !got.IsZero() {
		t.Errorf("probe for unknown session = %v, want zero time", got)
	}
}

// Issue #390: a reap must leave the session row at activity_state=idle (not a
// stale "working") and broadcast a {"type":"system","reaped":true,...} event
// so the UI can show a "closed after N idle" notice. The event carries only
// the session ID and the idle duration.
func TestReaperSetsIdleAndBroadcastsReapEvent(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	sess, err := store.CreateManagedSession(t.TempDir(), "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateActivityState(sess.ID, "working"); err != nil {
		t.Fatal(err)
	}

	mgr := managed.NewManager(managed.Config{ClaudeBin: "cat"})
	WireReaper(mgr, store)

	ch := mgr.GetBroadcaster(sess.ID).Subscribe()

	proc, err := mgr.EnsureProcess(sess.ID, managed.SpawnOpts{CWD: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	proc.LastActivity = time.Now().Add(-1 * time.Hour)

	mgr.ReapIdle(30 * time.Minute)

	select {
	case <-proc.Done:
	case <-time.After(5 * time.Second):
		t.Fatal("process was not reaped")
	}

	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ActivityState != "idle" {
		t.Errorf("activity_state after reap = %q, want %q", got.ActivityState, "idle")
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				t.Fatal("broadcaster closed before a reap event was sent")
			}
			var evt map[string]any
			if err := json.Unmarshal([]byte(msg), &evt); err != nil {
				continue
			}
			if evt["reaped"] != true {
				continue
			}
			if evt["type"] != "system" {
				t.Errorf("reap event type = %v, want system", evt["type"])
			}
			if evt["session_id"] != sess.ID {
				t.Errorf("reap event session_id = %v, want %s", evt["session_id"], sess.ID)
			}
			idle, ok := evt["idle_seconds"].(float64)
			if !ok || idle < 30*60 {
				t.Errorf("reap event idle_seconds = %v, want >= 1800", evt["idle_seconds"])
			}
			for k := range evt {
				switch k {
				case "type", "reaped", "session_id", "idle_seconds":
				default:
					t.Errorf("reap event carries unexpected field %q (only session ID and idle duration allowed)", k)
				}
			}
			return
		case <-deadline:
			t.Fatal("no reap event broadcast for reaped session")
		}
	}
}

// slowExitCLI writes a fake interactive CLI that touches marker when it reads
// /exit and then lingers, modelling the real CLI's shutdown window.
func slowExitCLI(t *testing.T, marker string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-claude.sh")
	script := fmt.Sprintf("#!/bin/bash\nwhile IFS= read -r line; do\n  case \"$line\" in *\"/exit\"*) : > %q; sleep 0.4; exit 0;; esac\ndone\n", marker)
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

// Issue #390 (review round 1): a message that arrives while an interactive
// reap is shutting the process down must not be followed by the reap's idle
// reset or "session closed" notice. The handler's prefix (mark the request,
// then set "working") waits for the reap callback, so the final state is
// "working" and the notice is already out before the message proceeds.
func TestReapDuringSlowExitDoesNotClobberNewMessage(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sess, err := store.CreateManagedSession(t.TempDir(), "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	marker := filepath.Join(t.TempDir(), "exit-seen")
	mgr := managed.NewManager(managed.Config{ClaudeBin: slowExitCLI(t, marker), Mode: "interactive"})
	WireReaper(mgr, store)
	t.Cleanup(func() { _ = mgr.ShutdownInteractive(sess.ID, time.Second) })
	if _, err := mgr.EnsureInteractive(sess.ID, managed.InteractiveOpts{CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	events := mgr.GetBroadcaster(sess.ID).Subscribe()

	time.Sleep(20 * time.Millisecond)
	reapDone := make(chan struct{})
	go func() { mgr.ReapIdle(10 * time.Millisecond); close(reapDone) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("reap never typed /exit")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Handler prefix for a message that lands mid-reap.
	mgr.MarkInteractiveRequest(sess.ID)
	sawNotice := false
drain:
	for {
		select {
		case msg := <-events:
			if strings.Contains(msg, `"reaped":true`) {
				sawNotice = true
			}
		default:
			break drain
		}
	}
	if !sawNotice {
		t.Error("reap notice had not been broadcast before the new message proceeded")
	}
	if err := store.UpdateActivityState(sess.ID, "working"); err != nil {
		t.Fatal(err)
	}
	<-reapDone

	select {
	case msg := <-events:
		if strings.Contains(msg, `"reaped":true`) {
			t.Error("reap notice broadcast after the new message")
		}
	case <-time.After(100 * time.Millisecond):
	}
	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ActivityState != "working" {
		t.Errorf("activity_state = %q, want working", got.ActivityState)
	}
}

// Review round 1 (issue #390): the persisted reap row and the live notice
// built by reap-notice.js must read the same. reap-notice.test.mjs pins the
// identical strings for the same inputs.
func TestReapNoticeTextMatchesLiveNotice(t *testing.T) {
	cases := []struct {
		id   string
		idle time.Duration
		want string
	}{
		{"s1", 1824 * time.Second, "Session closed after 30m 24s idle - your next message will resume it (session s1)"},
		{"s1", 1800 * time.Second, "Session closed after 30m idle - your next message will resume it (session s1)"},
		{"s1", 3*time.Hour + 2*time.Minute + 5*time.Second, "Session closed after 3h 2m idle - your next message will resume it (session s1)"},
		{"s1", 45 * time.Second, "Session closed after 45s idle - your next message will resume it (session s1)"},
		{"s1", 200 * time.Millisecond, "Session closed after being idle - your next message will resume it (session s1)"},
	}
	for _, c := range cases {
		if got := reapNoticeText(c.id, c.idle); got != c.want {
			t.Errorf("reapNoticeText(%q, %v) = %q, want %q", c.id, c.idle, got, c.want)
		}
	}
}

// Review round 1 (issue #390): a failing DB write in the reap callback (the
// system row or the activity_state reset) is only logged; the reap event is
// still broadcast so the UI learns the session was closed.
func TestReapBroadcastsEvenWhenStoreWritesFail(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateManagedSession(t.TempDir(), "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	mgr := managed.NewManager(managed.Config{ClaudeBin: "cat"})
	WireReaper(mgr, store)
	ch := mgr.GetBroadcaster(sess.ID).Subscribe()

	proc, err := mgr.EnsureProcess(sess.ID, managed.SpawnOpts{CWD: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	proc.LastActivity = time.Now().Add(-1 * time.Hour)

	store.Close() // every store write in the callback now fails
	mgr.ReapIdle(30 * time.Minute)

	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-ch:
			if strings.Contains(msg, `"reaped":true`) && strings.Contains(msg, sess.ID) {
				return
			}
		case <-deadline:
			t.Fatal("reap event not broadcast after store write failures")
		}
	}
}

// Issue #416: a controller-initiated shutdown other than a reap whose
// conversation survives it (kill, server shutdown) must leave a durable row
// naming the cause.
func TestShutdownCallbackInsertsSystemMessage(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	sess, err := store.CreateManagedSession(t.TempDir(), "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	mgr := managed.NewManager(managed.Config{ClaudeBin: "cat"})
	WireReaper(mgr, store)

	proc, err := mgr.EnsureProcess(sess.ID, managed.SpawnOpts{CWD: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.TeardownWithReason(sess.ID, 2*time.Second, managed.ShutdownReasonKill); err != nil {
		t.Fatal(err)
	}
	<-proc.Done

	msgs, err := store.ListMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := shutdownNoticeText(sess.ID, managed.ShutdownReasonKill, nil)
	for _, m := range msgs {
		if m.Role == "system" && m.Content == want {
			return
		}
	}
	t.Fatalf("no system row %q; got %+v", want, msgs)
}

// Review round 1 (#421): each handler that tears a session down must pass its
// own cause, so the log line and system row name the real reason.
func TestTeardownHandlersPassReason(t *testing.T) {
	cases := []struct {
		method, path, want string
	}{
		{"POST", "/kill", managed.ShutdownReasonKill},
		{"POST", "/clear", managed.ShutdownReasonClear},
		{"DELETE", "", managed.ShutdownReasonDelete},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			ts, store, mock := setupMockTestServer(t)
			sess, err := store.CreateManagedSession(t.TempDir(), "", 0, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			req, _ := http.NewRequest(tc.method, ts.URL+"/api/sessions/"+sess.ID+tc.path, nil)
			req.Header.Set("Authorization", "Bearer test-api-key")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode >= 300 {
				t.Fatalf("status=%d", resp.StatusCode)
			}
			got := mock.teardownReasons()
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("teardown reasons = %v, want [%s]", got, tc.want)
			}
		})
	}
}

// Review rounds 1-2 (#421): clear, delete and resume erase the conversation
// right after the teardown, so a system row written for them would be wiped
// (clear sets cleared_at, delete removes the session, resume deletes every
// message row). They are recorded in the server log only; every other cause
// still leaves a durable row.
func TestShutdownCallbackSkipsRowForErasingCauses(t *testing.T) {
	for _, reason := range []string{managed.ShutdownReasonClear, managed.ShutdownReasonDelete, managed.ShutdownReasonResume} {
		t.Run(reason, func(t *testing.T) {
			store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			sess, err := store.CreateManagedSession(t.TempDir(), "", 0, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			mgr := managed.NewManager(managed.Config{ClaudeBin: "cat"})
			WireReaper(mgr, store)
			proc, err := mgr.EnsureProcess(sess.ID, managed.SpawnOpts{CWD: "/tmp"})
			if err != nil {
				t.Fatal(err)
			}
			if err := mgr.TeardownWithReason(sess.ID, 2*time.Second, reason); err != nil {
				t.Fatal(err)
			}
			<-proc.Done
			msgs, err := store.ListMessages(sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range msgs {
				if m.Role == "system" && strings.Contains(m.Content, "stopped by the controller") {
					t.Fatalf("%s teardown wrote a row that is erased right after: %q", reason, m.Content)
				}
			}
		})
	}
}

// Review round 1 (#421): a failed teardown records that the stop failed
// instead of claiming the process stopped.
func TestShutdownNoticeTextReportsFailure(t *testing.T) {
	ok := shutdownNoticeText("s1", managed.ShutdownReasonKill, nil)
	if !strings.Contains(ok, "stopped by the controller") || !strings.Contains(ok, "kill") {
		t.Errorf("success text = %q", ok)
	}
	bad := shutdownNoticeText("s1", managed.ShutdownReasonKill, fmt.Errorf("signal refused"))
	if strings.Contains(bad, "stopped by the controller") {
		t.Errorf("failure text %q claims the process stopped", bad)
	}
	if !strings.Contains(bad, "failed") || !strings.Contains(bad, "signal refused") || !strings.Contains(bad, "kill") || !strings.Contains(bad, "s1") {
		t.Errorf("failure text = %q, want reason, error and session", bad)
	}
}

// Review round 2 (#421): the resume handler tears a running session down with
// the resume cause, not a copy-pasted one.
func TestResumeHandlerPassesResumeReason(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	ts, store, mock := setupMockTestServer(t)
	cwd := t.TempDir()
	sess, err := store.CreateManagedSession(cwd, "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	projDir := filepath.Join(cfg, "projects", claudeProjectDir(cwd))
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const target = "11111111-2222-3333-4444-555555555555"
	index := `{"version":1,"entries":[{"sessionId":"` + target + `","firstPrompt":"hi"}]}`
	if err := os.WriteFile(filepath.Join(projDir, "sessions-index.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	mock.SetRunning(sess.ID, true)

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/resume", strings.NewReader(`{"session_id":"`+target+`"}`))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	got := mock.teardownReasons()
	if len(got) != 1 || got[0] != managed.ShutdownReasonResume {
		t.Fatalf("teardown reasons = %v, want [%s]", got, managed.ShutdownReasonResume)
	}
}
