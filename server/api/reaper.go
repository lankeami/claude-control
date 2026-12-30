package api

import (
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/db"
	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// WireReaper connects the idle reaper to the database layer (issue #314):
//
//   - a background-activity probe that maps a controller session to its
//     Claude per-session directory and reports the newest workflow/subagent
//     transcript or task-output mtime, so sessions with in-flight background
//     work are not reaped; and
//   - a reap callback that records every reap as a durable `system` message
//     row in that session's history, naming the session and idle duration,
//     resets activity_state to idle (issue #390), and broadcasts a
//     {"type":"system","reaped":true,"session_id":...,"idle_seconds":...}
//     event so the UI can tell the user the session was closed.
//
// The managed package stays free of DB imports; main.go calls this before
// Manager.StartReaper.
func WireReaper(mgr *managed.Manager, store *db.Store) {
	mgr.SetBackgroundActivityFn(func(sessionID string) time.Time {
		sess, err := store.GetSession(sessionID)
		if err != nil || sess == nil || sess.ClaudeSessionID == "" {
			return time.Time{}
		}
		projDir, err := claudeProjectsDir(sess.CWD)
		if err != nil {
			return time.Time{}
		}
		return managed.LatestBackgroundActivity(filepath.Join(projDir, sess.ClaudeSessionID))
	})

	mgr.SetReapCallback(func(sessionID string, idleFor time.Duration) {
		content := reapNoticeText(sessionID, idleFor)
		if _, err := store.CreateMessage(sessionID, "system", content, 0); err != nil {
			log.Printf("failed to record reap for session %s: %v", sessionID, err)
		}
		if err := store.UpdateActivityState(sessionID, "idle"); err != nil {
			log.Printf("failed to reset activity_state for reaped session %s: %v", sessionID, err)
		}
		evt, err := json.Marshal(struct {
			Type        string `json:"type"`
			Reaped      bool   `json:"reaped"`
			SessionID   string `json:"session_id"`
			IdleSeconds int64  `json:"idle_seconds"`
		}{"system", true, sessionID, int64(idleFor.Round(time.Second) / time.Second)})
		if err != nil {
			log.Printf("failed to encode reap event for session %s: %v", sessionID, err)
			return
		}
		mgr.GetBroadcaster(sessionID).Send(string(evt))
	})

	// Every other controller-initiated shutdown is logged by the Manager
	// with its cause (issue #416). Kill and server shutdown also leave a
	// durable row. Clear, delete and resume do not: the handler erases the
	// conversation right after the teardown (clear sets cleared_at, delete
	// removes the session, resume deletes every message row), so those
	// causes survive only in the server log.
	mgr.SetShutdownCallback(func(sessionID, reason string, shutdownErr error) {
		switch reason {
		case managed.ShutdownReasonClear, managed.ShutdownReasonDelete, managed.ShutdownReasonResume:
			return
		}
		if _, err := store.CreateMessage(sessionID, "system", shutdownNoticeText(sessionID, reason, shutdownErr), 0); err != nil {
			log.Printf("failed to record shutdown (%s) for session %s: %v", reason, sessionID, err)
		}
	})
}

// shutdownNoticeText is the system row recorded for a non-reap shutdown. A
// failed shutdown says so instead of claiming the process stopped.
func shutdownNoticeText(sessionID, reason string, shutdownErr error) string {
	if shutdownErr != nil {
		return fmt.Sprintf("Controller attempted to stop the session process but it failed (reason: %s): %v (session %s)", reason, shutdownErr, sessionID)
	}
	return fmt.Sprintf("Session process stopped by the controller (reason: %s) (session %s)", reason, sessionID)
}

// reapNoticeText is the user-facing reap message, persisted as the session's
// system row. reap-notice.js builds the identical string for the live SSE
// notice from the event's session_id and idle_seconds, so a reload shows the
// same text the user saw live.
func reapNoticeText(sessionID string, idleFor time.Duration) string {
	idle := "being idle"
	if secs := int64(idleFor.Round(time.Second) / time.Second); secs > 0 {
		idle = formatIdleDuration(secs) + " idle"
	}
	return fmt.Sprintf("Session closed after %s - your next message will resume it (session %s)", idle, sessionID)
}

// formatIdleDuration mirrors formatIdleDuration in reap-notice.js:
// "3h 2m", "3h", "30m 24s", "30m", "45s".
func formatIdleDuration(secs int64) string {
	h, m, s := secs/3600, (secs%3600)/60, secs%60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	case m > 0 && s > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	case m > 0:
		return fmt.Sprintf("%dm", m)
	default:
		return fmt.Sprintf("%ds", s)
	}
}
