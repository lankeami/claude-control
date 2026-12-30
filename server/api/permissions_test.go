package api

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPermissionRequestAndRespond(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()

	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)

	type result struct {
		status int
		body   string
	}
	ch := make(chan result, 1)
	go func() {
		body := `{"tool_name":"Bash","description":"Run echo hello","input":{"command":"echo hello"}}`
		req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-request", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer test-api-key")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			ch <- result{0, err.Error()}
			return
		}
		defer resp.Body.Close()
		var respBody map[string]interface{}
		json.NewDecoder(resp.Body).Decode(&respBody)
		b, _ := json.Marshal(respBody)
		ch <- result{resp.StatusCode, string(b)}
	}()

	time.Sleep(100 * time.Millisecond)

	respondBody := `{"decision":"allow"}`
	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-respond", strings.NewReader(respondBody))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("respond status=%d, want 200", resp.StatusCode)
	}

	select {
	case r := <-ch:
		if r.status != 200 {
			t.Fatalf("permission-request status=%d, want 200, body=%s", r.status, r.body)
		}
		if !strings.Contains(r.body, "allow") {
			t.Errorf("expected allow in response, got %s", r.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("permission-request did not complete after respond")
	}
}

func TestPermissionRespondNoRequest(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()

	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)

	body := `{"decision":"allow"}`
	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-respond", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, _ := http.DefaultClient.Do(req)
	defer resp.Body.Close()

	if resp.StatusCode != 404 {
		t.Errorf("status=%d, want 404 when no pending request", resp.StatusCode)
	}
}

func TestPermissionRequestBroadcastsAndLifecycle(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()

	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)

	// Verify activity state starts as idle
	s, _ := store.GetSessionByID(sess.ID)
	if s.ActivityState != "idle" {
		t.Errorf("initial activity_state=%s, want idle", s.ActivityState)
	}

	// Start permission request in background
	done := make(chan struct{})
	go func() {
		defer close(done)
		body := `{"tool_name":"Edit","description":"Edit file","input":{"file_path":"/tmp/test.go"}}`
		req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-request", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer test-api-key")
		req.Header.Set("Content-Type", "application/json")
		http.DefaultClient.Do(req)
	}()

	time.Sleep(100 * time.Millisecond)

	// Verify pending-permission endpoint shows the request
	req, _ := http.NewRequest("GET", ts.URL+"/api/sessions/"+sess.ID+"/pending-permission", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, _ := http.DefaultClient.Do(req)
	defer resp.Body.Close()

	var pending map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&pending)
	if pending["pending"] != true {
		t.Errorf("expected pending=true, got %v", pending["pending"])
	}
	if pending["tool_name"] != "Edit" {
		t.Errorf("tool_name=%v, want Edit", pending["tool_name"])
	}

	// Verify activity state changed to input_needed
	s, _ = store.GetSessionByID(sess.ID)
	if s.ActivityState != "input_needed" {
		t.Errorf("activity_state=%s, want input_needed", s.ActivityState)
	}

	// Respond
	respondBody := `{"decision":"deny"}`
	req2, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-respond", strings.NewReader(respondBody))
	req2.Header.Set("Authorization", "Bearer test-api-key")
	req2.Header.Set("Content-Type", "application/json")
	http.DefaultClient.Do(req2)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("permission-request goroutine did not finish")
	}

	// Verify pending cleared
	req3, _ := http.NewRequest("GET", ts.URL+"/api/sessions/"+sess.ID+"/pending-permission", nil)
	req3.Header.Set("Authorization", "Bearer test-api-key")
	resp3, _ := http.DefaultClient.Do(req3)
	defer resp3.Body.Close()

	var cleared map[string]interface{}
	json.NewDecoder(resp3.Body).Decode(&cleared)
	if cleared["pending"] != false {
		t.Errorf("expected pending=false after respond, got %v", cleared["pending"])
	}
}

func TestPermissionPendingEndpoint(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()

	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)

	req, _ := http.NewRequest("GET", ts.URL+"/api/sessions/"+sess.ID+"/pending-permission", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, _ := http.DefaultClient.Do(req)
	defer resp.Body.Close()

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	if result["pending"] != false {
		t.Errorf("expected pending=false, got %v", result["pending"])
	}
}

// postPermissionRequest issues a permission-request long-poll in the
// background and delivers the decoded response body.
func postPermissionRequest(t *testing.T, url, sessionID string) <-chan map[string]interface{} {
	t.Helper()
	ch := make(chan map[string]interface{}, 1)
	go func() {
		body := `{"tool_name":"Bash","description":"Run echo hello","input":{"command":"echo hello"}}`
		req, _ := http.NewRequest("POST", url+"/api/sessions/"+sessionID+"/permission-request", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer test-api-key")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			ch <- map[string]interface{}{"error": err.Error()}
			return
		}
		defer resp.Body.Close()
		var respBody map[string]interface{}
		json.NewDecoder(resp.Body).Decode(&respBody)
		ch <- respBody
	}()
	return ch
}

// A timed-out permission request is denied by the claude-controller harness,
// not the user: the relay response must say so explicitly (issue #410).
func TestPermissionTimeoutHarnessDeny(t *testing.T) {
	orig := permissionTimeout
	permissionTimeout = 50 * time.Millisecond
	t.Cleanup(func() { permissionTimeout = orig })

	ts, store, mock := setupMockTestServer(t)

	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)
	b := mock.GetBroadcaster(sess.ID)
	sse := b.Subscribe()
	defer b.Unsubscribe(sse)
	ch := postPermissionRequest(t, ts.URL, sess.ID)

	select {
	case body := <-ch:
		if body["decision"] != "deny" {
			t.Errorf("decision=%v, want deny (body=%v)", body["decision"], body)
		}
		if body["source"] != "harness" {
			t.Errorf("source=%v, want harness (body=%v)", body["source"], body)
		}
		if body["reason"] != "permission_timeout" {
			t.Errorf("reason=%v, want permission_timeout (body=%v)", body["reason"], body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("permission-request did not time out")
	}

	// The web UI must learn the controller denied it: one persisted
	// harness_interrupt row and one SSE event, both with cause
	// permission_timeout (#410 review round 3).
	msgs, _ := store.ListMessages(sess.ID)
	rows := 0
	for _, m := range msgs {
		if m.Role != "harness_interrupt" {
			continue
		}
		rows++
		var content map[string]string
		if err := json.Unmarshal([]byte(m.Content), &content); err != nil || content["cause"] != "permission_timeout" {
			t.Errorf("harness_interrupt row = %q, want cause permission_timeout", m.Content)
		}
		// No ESC was sent; one tool call was denied, so the row must not
		// call it an interrupt (#410 review round 4).
		if !strings.HasPrefix(content["message"], "Denied by the claude-controller harness (permission_timeout)") {
			t.Errorf("harness_interrupt message = %q, want it to say the call was denied, not interrupted", content["message"])
		}
	}
	if rows != 1 {
		t.Errorf("harness_interrupt rows = %d, want 1", rows)
	}
	events := 0
	deadline := time.After(time.Second)
drain:
	for {
		select {
		case raw := <-sse:
			var ev map[string]interface{}
			if json.Unmarshal([]byte(raw), &ev) == nil && ev["type"] == "harness_interrupt" {
				events++
				if ev["cause"] != "permission_timeout" {
					t.Errorf("harness_interrupt event cause = %v, want permission_timeout", ev["cause"])
				}
			}
		case <-deadline:
			break drain
		}
	}
	if events != 1 {
		t.Errorf("harness_interrupt SSE events = %d, want 1", events)
	}
	// A permission timeout is answered through the hook's labeled deny: no
	// ESC is sent and no UserPromptSubmit cause is left pending.
	if n := mock.InterruptInteractiveCount(); n != 0 {
		t.Errorf("InterruptInteractive calls = %d, want 0", n)
	}
	if c := mock.InterruptCausesCopy(); len(c) != 0 {
		t.Errorf("harness interrupt causes = %v, want none", c)
	}
	if c, ok := mock.ConsumeHarnessInterrupt(sess.ID); ok {
		t.Errorf("pending harness cause %q after a permission timeout, want none", c)
	}
}

// An explicit Deny from the web UI card stays labeled as a user decision.
func TestPermissionDenyUserSource(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()

	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)
	ch := postPermissionRequest(t, ts.URL, sess.ID)

	waitPermissionPending(t, ts.URL, sess.ID)

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-respond", strings.NewReader(`{"decision":"deny"}`))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("respond status=%d, want 200", resp.StatusCode)
	}

	select {
	case body := <-ch:
		if body["decision"] != "deny" {
			t.Errorf("decision=%v, want deny (body=%v)", body["decision"], body)
		}
		if body["source"] != "user" {
			t.Errorf("source=%v, want user (body=%v)", body["source"], body)
		}
		if body["reason"] != nil {
			t.Errorf("user deny should carry no harness reason, got %v", body["reason"])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("permission-request did not complete after respond")
	}
}

// waitPermissionPending polls GET /pending-permission until the long-poll
// request is registered, instead of assuming a fixed sleep is long enough.
func waitPermissionPending(t *testing.T, baseURL, sessionID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequest("GET", baseURL+"/api/sessions/"+sessionID+"/pending-permission", nil)
		req.Header.Set("Authorization", "Bearer test-api-key")
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			var body map[string]interface{}
			json.NewDecoder(resp.Body).Decode(&body)
			resp.Body.Close()
			if body["pending"] == true {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("permission request never became pending")
}

// DeleteIf is compare-and-delete: it only clears the request it was given.
func TestPermissionManagerDeleteIf(t *testing.T) {
	pm := NewPermissionManager()
	p := &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1)}

	if pm.DeleteIf("s1", p) {
		t.Error("DeleteIf with nothing pending returned true")
	}
	pm.Set("s1", p)
	if pm.DeleteIf("s1", nil) {
		t.Error("DeleteIf(nil) returned true")
	}
	newer := &PendingPermission{ToolName: "Edit", ResponseCh: make(chan PermissionReply, 1)}
	pm.Set("s1", newer)
	if pm.DeleteIf("s1", p) {
		t.Error("DeleteIf with a superseded request returned true")
	}
	if pm.Get("s1") != newer {
		t.Fatal("DeleteIf with a superseded request removed the newer one")
	}
	if !pm.DeleteIf("s1", newer) {
		t.Error("DeleteIf with the matching request returned false")
	}
	if pm.Get("s1") != nil {
		t.Error("matching request still pending after DeleteIf")
	}
}

// Dismiss is compare-and-delete plus exactly one harness value on the
// request's channel, sent before it returns.
func TestPermissionManagerDismiss(t *testing.T) {
	p := &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1)}
	other := &PendingPermission{ToolName: "Edit", ResponseCh: make(chan PermissionReply, 1)}
	cases := []struct {
		name     string
		pending  *PendingPermission // what Set stores (nil: nothing pending)
		dismiss  *PendingPermission
		want     bool
		wantKept *PendingPermission
	}{
		{"matching request", p, p, true, nil},
		{"superseded by a newer request", other, p, false, other},
		{"nil request", p, nil, false, p},
		{"nothing pending", nil, p, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pm := NewPermissionManager()
			for _, r := range []*PendingPermission{p, other} {
				select {
				case <-r.ResponseCh:
				default:
				}
			}
			if tc.pending != nil {
				pm.Set("s1", tc.pending)
			}
			if got := pm.Dismiss("s1", tc.dismiss); got != tc.want {
				t.Fatalf("Dismiss = %v, want %v", got, tc.want)
			}
			if got := pm.Get("s1"); got != tc.wantKept {
				t.Errorf("pending after Dismiss = %v, want %v", got, tc.wantKept)
			}
			select {
			case v := <-p.ResponseCh:
				if !tc.want || v != (PermissionReply{Dismissed: true}) {
					t.Errorf("ResponseCh got %+v (dismissed=%v)", v, tc.want)
				}
			default:
				if tc.want {
					t.Error("dismissed request received nothing on ResponseCh")
				}
			}
			select {
			case v := <-other.ResponseCh:
				t.Errorf("other request received %+v", v)
			default:
			}
		})
	}
}

// Respond sends the decision and clears the request inside the lock, so a
// long-poll whose DeleteIf then fails can read the decision without
// blocking (the timeout-branch race).
func TestPermissionManagerRespond(t *testing.T) {
	pm := NewPermissionManager()
	if pm.Respond("s1", "allow") {
		t.Error("Respond with nothing pending returned true")
	}
	p := &PendingPermission{ToolName: "Bash", ResponseCh: make(chan PermissionReply, 1)}
	pm.Set("s1", p)
	if !pm.Respond("s1", "deny") {
		t.Fatal("Respond with a pending request returned false")
	}
	if pm.DeleteIf("s1", p) {
		t.Error("DeleteIf after Respond returned true; the request should already be gone")
	}
	select {
	case v := <-p.ResponseCh:
		if v != (PermissionReply{Decision: "deny"}) {
			t.Errorf("ResponseCh = %+v, want deny", v)
		}
	default:
		t.Fatal("decision not buffered on ResponseCh after Respond")
	}
	if pm.Respond("s1", "allow") {
		t.Error("second Respond returned true; nothing should be pending")
	}
}

// permission-respond accepts only the decisions the hook relay maps.
func TestPermissionRespondRejectsUnknownDecision(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()
	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)

	for _, d := range []string{"", "yes", "ALLOW", "allow "} {
		body, _ := json.Marshal(map[string]string{"decision": d})
		req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/permission-respond", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer test-api-key")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("decision %q: status = %d, want 400", d, resp.StatusCode)
		}
	}
}

// TestPermissionManagerHasNoSilentRemover: every exported way to remove a
// pending permission (Respond, Dismiss) sends exactly one value on its
// ResponseCh, which the interactive long-poll's timeout branch relies on.
// A remover that sends nothing would leave that long-poll hanging until
// permissionTimeout and then replying with an empty body (#420 review).
// DeleteIf is the long-poll's own compare-and-delete and is allowed.
func TestPermissionManagerHasNoSilentRemover(t *testing.T) {
	typ := reflect.TypeOf(&PermissionManager{})
	allowed := map[string]bool{"Set": true, "Get": true, "DeleteIf": true, "Dismiss": true, "Respond": true}
	for i := 0; i < typ.NumMethod(); i++ {
		if name := typ.Method(i).Name; !allowed[name] {
			t.Errorf("PermissionManager.%s is not a known remover-sends method; removers must send on ResponseCh", name)
		}
	}
}
