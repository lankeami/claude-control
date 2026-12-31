package api

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// waitActivityState polls the session's persisted activity state.
func waitActivityState(t *testing.T, srv *Server, sessionID, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		if sess, err := srv.store.GetSession(sessionID); err == nil && sess != nil {
			got = sess.ActivityState
			if got == want {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("activity_state = %q, want %q", got, want)
}

// A permission request relayed from a CLI-internal turn (a ScheduleWakeup
// wake, a task notification) has no controller turn loop to settle the
// state afterwards. Resolving it must not leave the session "working"
// forever, which blocks every web message with 409 and makes the Stop
// button a no-op.
func TestPermissionTimeoutWithoutTurnLoopLeavesSessionWaiting(t *testing.T) {
	orig := permissionTimeout
	permissionTimeout = 50 * time.Millisecond
	t.Cleanup(func() { permissionTimeout = orig })

	ts, store, mock, srv := setupMockTestServerS(t)
	sess, _ := store.CreateManagedSession("/tmp/orphan-perm-timeout", `["Read"]`, 50, 5.0, 0)
	mock.SetInteractiveRunning(sess.ID, true)
	_ = store.UpdateActivityState(sess.ID, "waiting")

	select {
	case <-postPermissionRequest(t, ts.URL, sess.ID):
	case <-time.After(5 * time.Second):
		t.Fatal("permission-request did not time out")
	}
	waitActivityState(t, srv, sess.ID, "waiting")
}

func TestPermissionRespondWithoutTurnLoopLeavesSessionWaiting(t *testing.T) {
	ts, store, mock, srv := setupMockTestServerS(t)
	sess, _ := store.CreateManagedSession("/tmp/orphan-perm-respond", `["Read"]`, 50, 5.0, 0)
	mock.SetInteractiveRunning(sess.ID, true)
	_ = store.UpdateActivityState(sess.ID, "waiting")

	ch := postPermissionRequest(t, ts.URL, sess.ID)
	waitPermissionPending(t, ts.URL, sess.ID)
	respondPermission(t, ts.URL, sess.ID, "allow")
	<-ch
	waitActivityState(t, srv, sess.ID, "waiting")
}

// With a controller turn loop running, the loop owns the state: resolving
// the permission resumes "working" and the loop settles it at turn end.
func TestPermissionRespondWithTurnLoopResumesWorking(t *testing.T) {
	ts, store, mock, srv := setupMockTestServerS(t)
	sess, _ := store.CreateManagedSession("/tmp/loop-perm-respond", `["Read"]`, 50, 5.0, 0)
	mock.SetInteractiveRunning(sess.ID, true)
	_ = store.UpdateActivityState(sess.ID, "working")
	srv.interactiveTurns.Store(sess.ID, newInteractiveTurnState())

	ch := postPermissionRequest(t, ts.URL, sess.ID)
	waitPermissionPending(t, ts.URL, sess.ID)
	respondPermission(t, ts.URL, sess.ID, "allow")
	<-ch
	waitActivityState(t, srv, sess.ID, "working")
}

// A Stop hook nobody's turn loop consumes settles an orphaned "working"
// state, so a wedged session recovers at the next CLI turn boundary.
func TestHookEventStopSettlesOrphanedWorkingState(t *testing.T) {
	ts, store, mock, srv := setupMockTestServerS(t)
	sess, _ := store.CreateManagedSession("/tmp/orphan-stop-hook", `["Bash"]`, 50, 5.0, 0)
	mock.SetInteractiveRunning(sess.ID, true)
	_ = store.UpdateActivityState(sess.ID, "working")
	finished := newInteractiveTurnState()
	finished.close()
	srv.interactiveTurns.Store(sess.ID, finished)

	resp, err := postHookEvent(ts, sess.ID, `{"event":"stop"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitActivityState(t, srv, sess.ID, "waiting")
}

// While a controller turn loop is running, a Stop hook is the loop's to
// handle: the hook handler must not touch the state itself.
func TestHookEventStopLeavesLoopOwnedState(t *testing.T) {
	ts, store, mock, srv := setupMockTestServerS(t)
	sess, _ := store.CreateManagedSession("/tmp/loop-stop-hook", `["Bash"]`, 50, 5.0, 0)
	mock.SetInteractiveRunning(sess.ID, true)
	_ = store.UpdateActivityState(sess.ID, "working")
	srv.interactiveTurns.Store(sess.ID, newInteractiveTurnState())

	resp, err := postHookEvent(ts, sess.ID, `{"event":"stop"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	time.Sleep(50 * time.Millisecond)
	if got, _ := store.GetSession(sess.ID); got.ActivityState != "working" {
		t.Fatalf("activity_state = %q, want working (loop owns it)", got.ActivityState)
	}
}

// The Stop button on a session wedged in "working" with no turn loop (the
// CLI is idle at its prompt, so ESC does nothing and no Stop hook follows)
// must still return the session to "waiting".
func TestStopButtonSettlesOrphanedWorkingState(t *testing.T) {
	old := escStopFallback
	escStopFallback = 20 * time.Millisecond
	defer func() { escStopFallback = old }()

	ts, store, mock, srv := setupMockTestServerS(t)
	sess, _ := store.CreateManagedSession("/tmp/orphan-stop-button", `["Bash"]`, 50, 5.0, 0)
	mock.SetInteractiveRunning(sess.ID, true)
	_ = store.UpdateActivityState(sess.ID, "working")

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/interrupt", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("interrupt status = %d", resp.StatusCode)
	}
	waitActivityState(t, srv, sess.ID, "waiting")
}

func respondPermission(t *testing.T, baseURL, sessionID, decision string) {
	t.Helper()
	req, _ := http.NewRequest("POST", baseURL+"/api/sessions/"+sessionID+"/permission-respond",
		strings.NewReader(`{"decision":"`+decision+`"}`))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("permission-respond status = %d", resp.StatusCode)
	}
}
