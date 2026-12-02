package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// filebrowserEntry mirrors the JSON shape returned by /api/filebrowser for a
// single file or directory entry.
type filebrowserEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size"`
}

// filebrowserListResponse mirrors the JSON envelope from /api/filebrowser.
type filebrowserListResponse struct {
	Current string             `json:"current"`
	Entries []filebrowserEntry `json:"entries"`
}

// filebrowserContentResponse mirrors the JSON from /api/filebrowser/content.
type filebrowserContentResponse struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Exists    bool   `json:"exists"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
}

// helper: set up a managed session whose CWD is dir.
func setupFilebrowserSession(t *testing.T, dir string) (tsURL string, sessID string, cleanup func()) {
	t.Helper()
	ts, store := setupTestServer(t)

	sess, err := store.CreateManagedSession(dir, "", 0, 0, 0)
	if err != nil {
		t.Fatalf("CreateManagedSession: %v", err)
	}
	return ts.URL, sess.ID, func() {
		ts.Close()
		store.Close()
	}
}

func doFilebrowserRequest(t *testing.T, method, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer test-api-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	return resp
}

// --- Directory listing tests ---

func TestFilebrowserListReturnsFilesAndDirs(t *testing.T) {
	dir := t.TempDir()
	// Create a subdirectory and a file
	os.MkdirAll(filepath.Join(dir, "subdir"), 0755)
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello"), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?session_id="+sessID+"&path="+dir)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	if body.Current != dir {
		t.Errorf("current=%q, want %q", body.Current, dir)
	}

	nameMap := map[string]filebrowserEntry{}
	for _, e := range body.Entries {
		nameMap[e.Name] = e
	}

	if sub, ok := nameMap["subdir"]; !ok {
		t.Error("missing subdirectory 'subdir'")
	} else if !sub.IsDir {
		t.Error("subdir should have is_dir=true")
	}

	if file, ok := nameMap["hello.txt"]; !ok {
		t.Error("missing file 'hello.txt'")
	} else if file.IsDir {
		t.Error("hello.txt should have is_dir=false")
	}
}

func TestFilebrowserNavigateSubdirectory(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "child")
	os.MkdirAll(sub, 0755)
	os.WriteFile(filepath.Join(sub, "nested.txt"), []byte("data"), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?session_id="+sessID+"&path="+sub)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	if body.Current != sub {
		t.Errorf("current=%q, want %q", body.Current, sub)
	}

	found := false
	for _, e := range body.Entries {
		if e.Name == "nested.txt" {
			found = true
		}
	}
	if !found {
		t.Error("expected nested.txt in subdirectory listing")
	}
}

func TestFilebrowserHiddenFilesExcludedByDefault(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".hidden"), []byte("secret"), 0644)
	os.WriteFile(filepath.Join(dir, "visible.txt"), []byte("hi"), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?session_id="+sessID+"&path="+dir)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	for _, e := range body.Entries {
		if e.Name == ".hidden" {
			t.Error("hidden file should be excluded by default")
		}
	}
}

func TestFilebrowserHiddenFilesIncludedWithParam(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".hidden"), []byte("secret"), 0644)
	os.WriteFile(filepath.Join(dir, "visible.txt"), []byte("hi"), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?session_id="+sessID+"&path="+dir+"&hidden=true")
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	found := false
	for _, e := range body.Entries {
		if e.Name == ".hidden" {
			found = true
		}
	}
	if !found {
		t.Error("hidden file should be included when hidden=true")
	}
}

func TestFilebrowserNonExistentPathReturns404(t *testing.T) {
	dir := t.TempDir()
	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?session_id="+sessID+"&path="+filepath.Join(dir, "does-not-exist"))
	defer resp.Body.Close()

	if resp.StatusCode != 404 {
		t.Fatalf("status=%d, want 404", resp.StatusCode)
	}
}

func TestFilebrowserPathTraversalReturns403(t *testing.T) {
	dir := t.TempDir()
	// Create a directory outside the session CWD
	outsideDir := t.TempDir()
	os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("nope"), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	// Attempt path traversal with ..
	traversalPath := filepath.Join(dir, "..", filepath.Base(outsideDir))
	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?session_id="+sessID+"&path="+traversalPath)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 for path traversal", resp.StatusCode)
	}
}

func TestFilebrowserSymlinkEscapeReturns403(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("nope"), 0644)

	// Create a symlink inside the session CWD that points outside
	symlink := filepath.Join(dir, "escape-link")
	if err := os.Symlink(outsideDir, symlink); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?session_id="+sessID+"&path="+symlink)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 for symlink escape", resp.StatusCode)
	}
}

func TestFilebrowserNonGitDirectoryWorks(t *testing.T) {
	// A plain directory (no .git) should still work
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "readme.md"), []byte("# hi"), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?session_id="+sessID+"&path="+dir)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200 for non-git directory", resp.StatusCode)
	}

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	if len(body.Entries) == 0 {
		t.Error("expected at least one entry in non-git directory")
	}
}

// --- Content endpoint tests ---

func TestFilebrowserContentTextFile(t *testing.T) {
	dir := t.TempDir()
	content := "Hello, world!\nSecond line."
	os.WriteFile(filepath.Join(dir, "test.txt"), []byte(content), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "test.txt")
	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser/content?session_id="+sessID+"&path="+filePath)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserContentResponse
	json.NewDecoder(resp.Body).Decode(&body)

	if !body.Exists {
		t.Error("exists should be true")
	}
	if body.Binary {
		t.Error("text file should not be marked binary")
	}
	if body.Truncated {
		t.Error("small file should not be truncated")
	}
	if body.Content != content {
		t.Errorf("content=%q, want %q", body.Content, content)
	}
}

func TestFilebrowserContentBinaryDetection(t *testing.T) {
	dir := t.TempDir()
	// Create a binary file (contains null bytes)
	binaryData := []byte{0x00, 0x01, 0x02, 0xFF, 0x00, 0x50, 0x4E, 0x47}
	os.WriteFile(filepath.Join(dir, "binary.bin"), binaryData, 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "binary.bin")
	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser/content?session_id="+sessID+"&path="+filePath)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserContentResponse
	json.NewDecoder(resp.Body).Decode(&body)

	if !body.Exists {
		t.Error("exists should be true")
	}
	if !body.Binary {
		t.Error("file with null bytes should be detected as binary")
	}
}

func TestFilebrowserContentTruncation(t *testing.T) {
	dir := t.TempDir()
	// Create a file larger than 1MB
	bigData := strings.Repeat("x", 1<<20+100)
	os.WriteFile(filepath.Join(dir, "big.txt"), []byte(bigData), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "big.txt")
	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser/content?session_id="+sessID+"&path="+filePath)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserContentResponse
	json.NewDecoder(resp.Body).Decode(&body)

	if !body.Truncated {
		t.Error("file over 1MB should be truncated")
	}
	if len(body.Content) > 1<<20 {
		t.Errorf("content length=%d, should be <= 1MB", len(body.Content))
	}
}

func TestFilebrowserContentNonExistentReturns404(t *testing.T) {
	dir := t.TempDir()
	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "no-such-file.txt")
	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser/content?session_id="+sessID+"&path="+filePath)
	defer resp.Body.Close()

	if resp.StatusCode != 404 {
		t.Fatalf("status=%d, want 404 for non-existent file", resp.StatusCode)
	}
}

func TestFilebrowserContentPathTraversalReturns403(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("nope"), 0644)

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	// Try to read a file outside CWD via path traversal
	filePath := filepath.Join(dir, "..", filepath.Base(outsideDir), "secret.txt")
	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser/content?session_id="+sessID+"&path="+filePath)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 for path traversal", resp.StatusCode)
	}
}

func TestFilebrowserContentSymlinkEscapeReturns403(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	secretFile := filepath.Join(outsideDir, "secret.txt")
	os.WriteFile(secretFile, []byte("nope"), 0644)

	// Create a symlink inside CWD pointing to file outside
	symlink := filepath.Join(dir, "escape-link.txt")
	if err := os.Symlink(secretFile, symlink); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	tsURL, sessID, cleanup := setupFilebrowserSession(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser/content?session_id="+sessID+"&path="+symlink)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 for symlink escape on content", resp.StatusCode)
	}
}
