package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/jaychinthrajah/claude-controller/server/db"
)

func newTestServer(t *testing.T) (*httptest.Server, *db.Store) {
	t.Helper()
	store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	// Fake trigger mirrors production shape: creates the run record without executing.
	trigger := func(task db.ScheduledTask) (*db.TaskRun, error) { return store.CreateTaskRun(task.ID) }
	router := NewRouter(store, "test-key", nil, filepath.Join(t.TempDir(), ".env"), nil, "test-server-id", trigger, "default")
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, store
}

func authReq(method, url string, body interface{}) *http.Request {
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestRegisterSession(t *testing.T) {
	ts, _ := newTestServer(t)

	body := map[string]string{"computer_name": "mac1", "project_path": "/proj"}
	req := authReq("POST", ts.URL+"/api/sessions/register", body)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}

	var session map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&session)
	if session["computer_name"] != "mac1" {
		t.Errorf("unexpected: %v", session)
	}
}

func TestRegisterSessionInstanceValidation(t *testing.T) {
	ts, _ := newTestServer(t) // server runs as instance "default"

	cases := []struct {
		name     string
		instance string
		want     int
	}{
		{"matching instance", "default", http.StatusOK},
		{"empty instance (legacy hooks)", "", http.StatusOK},
		{"mismatched instance", "work", http.StatusConflict},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]string{"computer_name": "mac1", "project_path": "/proj", "instance": tc.instance}
			req := authReq("POST", ts.URL+"/api/sessions/register", body)

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tc.want {
				t.Errorf("instance %q: expected %d, got %d", tc.instance, tc.want, resp.StatusCode)
			}
		})
	}
}

func TestUpdateSkillEnforcementMode(t *testing.T) {
	ts, store := newTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/enforce-api", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	// Default should be structural
	got, _ := store.GetSkillEnforcementMode(sess.ID)
	if got != "structural" {
		t.Fatalf("default enforcement mode=%q, want structural", got)
	}

	// PUT to change to 'prompt'
	req := authReq("PUT", ts.URL+"/api/sessions/"+sess.ID+"/skill-enforcement-mode", map[string]string{"mode": "prompt"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var result db.Session
	json.NewDecoder(resp.Body).Decode(&result)
	if result.SkillEnforcementMode != "prompt" {
		t.Errorf("response enforcement mode=%q, want prompt", result.SkillEnforcementMode)
	}

	// Verify DB was updated
	got, _ = store.GetSkillEnforcementMode(sess.ID)
	if got != "prompt" {
		t.Errorf("DB enforcement mode=%q, want prompt", got)
	}
}

func TestUpdateSkillEnforcementMode_InvalidMode(t *testing.T) {
	ts, store := newTestServer(t)
	sess, err := store.CreateManagedSession("/tmp/enforce-invalid", `["Bash"]`, 50, 5.0, 0)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	req := authReq("PUT", ts.URL+"/api/sessions/"+sess.ID+"/skill-enforcement-mode", map[string]string{"mode": "bogus"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid mode, got %d", resp.StatusCode)
	}
}

func TestListSessions(t *testing.T) {
	ts, store := newTestServer(t)
	store.UpsertSession("mac1", "/proj/a", "")
	store.UpsertSession("mac1", "/proj/b", "")

	req := authReq("GET", ts.URL+"/api/sessions", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	var sessions []map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&sessions)
	if len(sessions) != 2 {
		t.Errorf("expected 2 sessions, got %d", len(sessions))
	}
}

// TestListSessionsIncludesModel verifies GET /api/sessions returns the stored
// model for managed sessions, so the UI can display it without querying Claude.
func TestListSessionsIncludesModel(t *testing.T) {
	ts, store := newTestServer(t)
	sess, err := store.CreateManagedSession("/proj/managed", "", 0, 0, 0)
	if err != nil {
		t.Fatalf("CreateManagedSession: %v", err)
	}
	if err := store.UpdateSessionModel(sess.ID, "claude-opus-4-5"); err != nil {
		t.Fatalf("UpdateSessionModel: %v", err)
	}

	req := authReq("GET", ts.URL+"/api/sessions", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	var sessions []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&sessions); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	if got := sessions[0]["model"]; got != "claude-opus-4-5" {
		t.Errorf("expected model claude-opus-4-5 in list response, got %v", got)
	}
}
