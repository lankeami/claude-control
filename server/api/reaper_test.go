package api

import (
	"encoding/json"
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
