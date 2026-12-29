package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestExtractAskUserQuestion_ValidQuestion(t *testing.T) {
	line := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_123","name":"AskUserQuestion","input":{"questions":[{"question":"Which approach?","header":"Approach","options":[{"label":"Option A","description":"First option"},{"label":"Option B","description":"Second option"}],"multiSelect":false}]}}]}}`
	pq := extractAskUserQuestion(line)
	if pq == nil {
		t.Fatal("expected non-nil PendingQuestion")
	}
	if pq.ToolUseID != "toolu_123" {
		t.Errorf("ToolUseID = %q, want %q", pq.ToolUseID, "toolu_123")
	}
	if len(pq.Questions) != 1 {
		t.Fatalf("len(Questions) = %d, want 1", len(pq.Questions))
	}
	if pq.Questions[0].Question != "Which approach?" {
		t.Errorf("Question = %q, want %q", pq.Questions[0].Question, "Which approach?")
	}
	if len(pq.Questions[0].Options) != 2 {
		t.Errorf("len(Options) = %d, want 2", len(pq.Questions[0].Options))
	}
}

func TestExtractAskUserQuestion_NoQuestions(t *testing.T) {
	line := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_456","name":"AskUserQuestion","input":{"questions":[]}}]}}`
	pq := extractAskUserQuestion(line)
	if pq != nil {
		t.Error("expected nil for empty questions array")
	}
}

func TestExtractAskUserQuestion_MissingInput(t *testing.T) {
	line := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_789","name":"AskUserQuestion","input":{}}]}}`
	pq := extractAskUserQuestion(line)
	if pq != nil {
		t.Error("expected nil for missing questions field")
	}
}

func TestExtractAskUserQuestion_NotAskUserQuestion(t *testing.T) {
	line := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_abc","name":"Read","input":{"file_path":"/tmp/test.txt"}}]}}`
	pq := extractAskUserQuestion(line)
	if pq != nil {
		t.Error("expected nil for non-AskUserQuestion tool")
	}
}

func TestExtractAskUserQuestion_MalformedJSON(t *testing.T) {
	pq := extractAskUserQuestion(`not json`)
	if pq != nil {
		t.Error("expected nil for malformed JSON")
	}
}

func TestExtractAskUserQuestion_TextOnlyAssistant(t *testing.T) {
	line := `{"type":"assistant","message":{"content":[{"type":"text","text":"Hello!"}]}}`
	pq := extractAskUserQuestion(line)
	if pq != nil {
		t.Error("expected nil for text-only assistant message")
	}
}

func TestPendingQuestionManager(t *testing.T) {
	mgr := NewPendingQuestionManager()

	if mgr.Get("sess1") != nil {
		t.Error("expected nil for unknown session")
	}

	pq := &PendingQuestion{ToolUseID: "toolu_1", Questions: []PendingQuestionItem{{Question: "test?"}}}
	mgr.Set("sess1", pq)

	got := mgr.Get("sess1")
	if got == nil || got.ToolUseID != "toolu_1" {
		t.Error("expected stored question")
	}

	mgr.Delete("sess1")
	if mgr.Get("sess1") != nil {
		t.Error("expected nil after delete")
	}
}

func TestPendingQuestionWaitForClear(t *testing.T) {
	mgr := NewPendingQuestionManager()
	pq := &PendingQuestion{ToolUseID: "toolu_w1", Questions: []PendingQuestionItem{{Question: "test?"}}}
	mgr.Set("sess1", pq)

	ch := mgr.WaitForClear("sess1")

	// Channel should not be ready yet
	select {
	case <-ch:
		t.Fatal("WaitForClear fired before Delete")
	default:
	}

	// Delete should signal the channel
	mgr.Delete("sess1")

	select {
	case <-ch:
		// expected
	default:
		t.Fatal("WaitForClear did not fire after Delete")
	}
}

func TestPendingQuestionWaitForClearWithoutSet(t *testing.T) {
	mgr := NewPendingQuestionManager()
	ch := mgr.WaitForClear("sess2")

	// Delete on a non-existent session should still signal the waiter
	mgr.Delete("sess2")

	select {
	case <-ch:
		// expected
	default:
		t.Fatal("WaitForClear did not fire for Delete on empty session")
	}
}

func TestHandlePendingQuestion_NoPending(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()

	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)

	req, _ := http.NewRequest("GET", ts.URL+"/api/sessions/"+sess.ID+"/pending-question", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	if result["pending"] != false {
		t.Errorf("pending=%v, want false", result["pending"])
	}
}

func TestHandleDismissQuestion(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()

	sess, _ := store.CreateManagedSession("/tmp/test", `["Read"]`, 50, 5.0, 0)

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/question-dismiss", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
}

func TestHandleDismissQuestion_NotManaged(t *testing.T) {
	ts, store := setupTestServer(t)
	defer ts.Close()
	defer store.Close()

	sess, _ := store.UpsertSession("computer1", "/tmp/proj", "")

	req, _ := http.NewRequest("POST", ts.URL+"/api/sessions/"+sess.ID+"/question-dismiss", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer test-api-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Errorf("status=%d, want 400 for non-managed session", resp.StatusCode)
	}
}

func TestPendingQuestionManagerDedup(t *testing.T) {
	m := NewPendingQuestionManager()
	q := &PendingQuestion{ToolUseID: "toolu_1", Questions: []PendingQuestionItem{{Question: "q?"}}}

	if !m.Set("s1", q) {
		t.Fatal("first Set must succeed")
	}
	if m.Set("s1", q) {
		t.Error("Set of already-pending tool_use_id must be a no-op")
	}
	m.Delete("s1")
	if m.Set("s1", q) {
		t.Error("Set of a resolved tool_use_id must be a no-op")
	}
	q2 := &PendingQuestion{ToolUseID: "toolu_2", Questions: q.Questions}
	if !m.Set("s1", q2) {
		t.Error("Set of a new tool_use_id must succeed")
	}
	// No cross-session bleed.
	if !m.Set("s2", q) {
		t.Error("resolved IDs must be tracked per session")
	}
}

func TestHasToolResultFor(t *testing.T) {
	content := []byte(`[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]`)
	if !hasToolResultFor(content, "toolu_1") {
		t.Error("matching tool_result not detected")
	}
	if hasToolResultFor(content, "toolu_other") {
		t.Error("non-matching tool_use_id matched")
	}
	if hasToolResultFor(content, "") {
		t.Error("empty tool_use_id must never match")
	}
	if hasToolResultFor([]byte(`"plain text"`), "toolu_1") {
		t.Error("string content must not match")
	}
}

func TestPendingQuestionManagerClaim(t *testing.T) {
	m := NewPendingQuestionManager()
	if err := m.Claim("s1", "toolu_1"); !errors.Is(err, errQuestionNotPending) {
		t.Errorf("nothing pending: err = %v, want errQuestionNotPending", err)
	}
	m.Set("s1", &PendingQuestion{ToolUseID: "toolu_1"})
	if err := m.Claim("s1", ""); !errors.Is(err, errQuestionNotPending) {
		t.Errorf("empty id: err = %v, want errQuestionNotPending", err)
	}
	if err := m.Claim("s1", "toolu_other"); !errors.Is(err, errQuestionNotPending) {
		t.Errorf("mismatched id: err = %v, want errQuestionNotPending", err)
	}
	if err := m.Claim("s1", "toolu_1"); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if err := m.Claim("s1", "toolu_1"); !errors.Is(err, errQuestionClaimed) {
		t.Errorf("second claim: err = %v, want errQuestionClaimed", err)
	}
	m.Unclaim("s1", "toolu_other") // wrong id: no effect
	if err := m.Claim("s1", "toolu_1"); !errors.Is(err, errQuestionClaimed) {
		t.Errorf("unclaim with wrong id must not release: err = %v", err)
	}
	m.Unclaim("s1", "toolu_1")
	if err := m.Claim("s1", "toolu_1"); err != nil {
		t.Errorf("claim after unclaim: %v", err)
	}
}

func TestPendingQuestionManagerIsPending(t *testing.T) {
	m := NewPendingQuestionManager()
	if m.IsPending("s1", "toolu_1") {
		t.Error("nothing pending")
	}
	m.Set("s1", &PendingQuestion{ToolUseID: "toolu_1"})
	if !m.IsPending("s1", "toolu_1") {
		t.Error("toolu_1 should be pending")
	}
	if m.IsPending("s1", "") || m.IsPending("s1", "toolu_2") || m.IsPending("s2", "toolu_1") {
		t.Error("empty, mismatched or cross-session ids must not be pending")
	}
}

func TestPendingQuestionManagerDeleteIf(t *testing.T) {
	m := NewPendingQuestionManager()
	if m.DeleteIf("s1", "toolu_1") {
		t.Error("DeleteIf with nothing pending must report false")
	}
	m.Set("s1", &PendingQuestion{ToolUseID: "toolu_2"})
	if m.DeleteIf("s1", "toolu_1") {
		t.Error("DeleteIf must not delete a newer question")
	}
	if m.Get("s1") == nil {
		t.Fatal("newer question was wiped")
	}
	ch := m.WaitForClear("s1")
	if !m.DeleteIf("s1", "toolu_2") {
		t.Fatal("DeleteIf of the pending id must report true")
	}
	if m.Get("s1") != nil {
		t.Error("question should be gone")
	}
	select {
	case <-ch:
	default:
		t.Error("DeleteIf must signal WaitForClear")
	}
	if m.Set("s1", &PendingQuestion{ToolUseID: "toolu_2"}) {
		t.Error("DeleteIf must record the id as resolved")
	}
}
