package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// filebrowserEntry mirrors the JSON shape returned by /api/filebrowser for a
// single file or directory entry.
type filebrowserEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	IsDir    bool   `json:"is_dir"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

// filebrowserListResponse mirrors the JSON envelope from /api/filebrowser.
type filebrowserListResponse struct {
	Current string             `json:"current"`
	Parent  string             `json:"parent"`
	Entries []filebrowserEntry `json:"entries"`
}

// filebrowserContentResponse mirrors the JSON from /api/filebrowser/content.
type filebrowserContentResponse struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Exists    bool   `json:"exists"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
	Size      int64  `json:"size"`
	Modified  string `json:"modified"`
}

// helper: set up a test server with an optional root boundary.
func setupFilebrowserServer(t *testing.T, rootBoundary string) (tsURL string, cleanup func()) {
	t.Helper()
	ts, store := setupTestServer(t)
	// Set the file browser root boundary on the server if provided.
	// We access the server through the handler chain; for tests we set it
	// directly via the store's reference or by injecting it. Since
	// setupTestServer returns the httptest.Server whose Handler is the
	// RecoveryMiddleware wrapping the root mux, we need a different approach.
	// We'll use an env var that the handler reads.
	if rootBoundary != "" {
		os.Setenv("FILEBROWSER_ROOT", rootBoundary)
		return ts.URL, func() {
			os.Unsetenv("FILEBROWSER_ROOT")
			ts.Close()
			store.Close()
		}
	}
	return ts.URL, func() {
		os.Unsetenv("FILEBROWSER_ROOT")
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
	os.MkdirAll(filepath.Join(dir, "subdir"), 0755)
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello"), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+dir)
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
	} else {
		if file.IsDir {
			t.Error("hello.txt should have is_dir=false")
		}
		if file.Size != 5 {
			t.Errorf("hello.txt size=%d, want 5", file.Size)
		}
	}
}

func TestFilebrowserListIncludesModifiedTimestamp(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "test.txt"), []byte("data"), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+dir)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	if len(body.Entries) == 0 {
		t.Fatal("expected at least one entry")
	}

	for _, e := range body.Entries {
		if e.Modified == "" {
			t.Errorf("entry %q has empty modified timestamp", e.Name)
		}
		// Verify it parses as RFC3339
		if _, err := time.Parse(time.RFC3339, e.Modified); err != nil {
			t.Errorf("entry %q modified=%q is not valid RFC3339: %v", e.Name, e.Modified, err)
		}
	}
}

func TestFilebrowserListIncludesParent(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "child")
	os.MkdirAll(sub, 0755)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+sub)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	// Parent should be the directory containing "child"
	// On macOS, TempDir may resolve through /private/var -> /private/tmp
	resolvedDir, _ := filepath.EvalSymlinks(dir)
	if body.Parent != dir && body.Parent != resolvedDir {
		t.Errorf("parent=%q, want %q (or resolved %q)", body.Parent, dir, resolvedDir)
	}
}

func TestFilebrowserDefaultsToHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home dir")
	}

	// Set root to home so the default path is allowed
	tsURL, cleanup := setupFilebrowserServer(t, home)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser")
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	resolvedHome, _ := filepath.EvalSymlinks(home)
	if body.Current != home && body.Current != resolvedHome {
		t.Errorf("current=%q, want %q (home dir)", body.Current, home)
	}
}

func TestFilebrowserNoSessionRequired(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "file.txt"), []byte("hi"), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	// No session_id parameter — should still work
	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+dir)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200 (no session required)", resp.StatusCode)
	}
}

func TestFilebrowserNavigateSubdirectory(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "child")
	os.MkdirAll(sub, 0755)
	os.WriteFile(filepath.Join(sub, "nested.txt"), []byte("data"), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+sub)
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

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+dir)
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

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+dir+"&hidden=true")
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

func TestFilebrowserDirectoriesFirstSorting(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "aaa.txt"), []byte("a"), 0644)
	os.MkdirAll(filepath.Join(dir, "zzz-dir"), 0755)
	os.WriteFile(filepath.Join(dir, "bbb.txt"), []byte("b"), 0644)
	os.MkdirAll(filepath.Join(dir, "aaa-dir"), 0755)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+dir)
	defer resp.Body.Close()

	var body filebrowserListResponse
	json.NewDecoder(resp.Body).Decode(&body)

	if len(body.Entries) != 4 {
		t.Fatalf("expected 4 entries, got %d", len(body.Entries))
	}

	// First two should be directories (sorted alphabetically)
	if !body.Entries[0].IsDir || body.Entries[0].Name != "aaa-dir" {
		t.Errorf("entries[0] should be dir 'aaa-dir', got %+v", body.Entries[0])
	}
	if !body.Entries[1].IsDir || body.Entries[1].Name != "zzz-dir" {
		t.Errorf("entries[1] should be dir 'zzz-dir', got %+v", body.Entries[1])
	}
	// Last two should be files (sorted alphabetically)
	if body.Entries[2].IsDir || body.Entries[2].Name != "aaa.txt" {
		t.Errorf("entries[2] should be file 'aaa.txt', got %+v", body.Entries[2])
	}
	if body.Entries[3].IsDir || body.Entries[3].Name != "bbb.txt" {
		t.Errorf("entries[3] should be file 'bbb.txt', got %+v", body.Entries[3])
	}
}

func TestFilebrowserNonExistentPathReturns404(t *testing.T) {
	dir := t.TempDir()
	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET",
		tsURL+"/api/filebrowser?path="+filepath.Join(dir, "does-not-exist"))
	defer resp.Body.Close()

	if resp.StatusCode != 404 {
		t.Fatalf("status=%d, want 404", resp.StatusCode)
	}
}

func TestFilebrowserRootBoundaryBlocks(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("nope"), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+outsideDir)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 for path outside root boundary", resp.StatusCode)
	}
}

func TestFilebrowserSymlinkResolvedBeforeBoundaryCheck(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("nope"), 0644)

	symlink := filepath.Join(dir, "escape-link")
	if err := os.Symlink(outsideDir, symlink); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+symlink)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 for symlink escape", resp.StatusCode)
	}
}

func TestFilebrowserNoRootBoundaryDeniesAccess(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "file.txt"), []byte("data"), 0644)

	// No root boundary — should fail closed
	tsURL, cleanup := setupFilebrowserServer(t, "")
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+dir)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 when no root boundary set (fail-closed)", resp.StatusCode)
	}
}

func TestFilebrowserNonGitDirectoryWorks(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "readme.md"), []byte("# hi"), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser?path="+dir)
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

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "test.txt")
	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content?path="+filePath)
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
	if body.Size != int64(len(content)) {
		t.Errorf("size=%d, want %d", body.Size, len(content))
	}
	if body.Modified == "" {
		t.Error("modified should not be empty")
	}
	if _, err := time.Parse(time.RFC3339, body.Modified); err != nil {
		t.Errorf("modified=%q is not valid RFC3339: %v", body.Modified, err)
	}
}

func TestFilebrowserContentNoSessionRequired(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "test.txt"), []byte("hi"), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "test.txt")
	// No session_id — should still work
	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content?path="+filePath)
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("status=%d, want 200 (no session required)", resp.StatusCode)
	}
}

func TestFilebrowserContentBinaryDetection(t *testing.T) {
	dir := t.TempDir()
	binaryData := []byte{0x00, 0x01, 0x02, 0xFF, 0x00, 0x50, 0x4E, 0x47}
	os.WriteFile(filepath.Join(dir, "binary.bin"), binaryData, 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "binary.bin")
	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content?path="+filePath)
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
	bigData := strings.Repeat("x", 1<<20+100)
	os.WriteFile(filepath.Join(dir, "big.txt"), []byte(bigData), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "big.txt")
	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content?path="+filePath)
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
	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	filePath := filepath.Join(dir, "no-such-file.txt")
	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content?path="+filePath)
	defer resp.Body.Close()

	if resp.StatusCode != 404 {
		t.Fatalf("status=%d, want 404 for non-existent file", resp.StatusCode)
	}
}

func TestFilebrowserContentRootBoundaryBlocks(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("nope"), 0644)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	filePath := filepath.Join(outsideDir, "secret.txt")
	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content?path="+filePath)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 for file outside root boundary", resp.StatusCode)
	}
}

func TestFilebrowserContentSymlinkEscapeReturns403(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	secretFile := filepath.Join(outsideDir, "secret.txt")
	os.WriteFile(secretFile, []byte("nope"), 0644)

	symlink := filepath.Join(dir, "escape-link.txt")
	if err := os.Symlink(secretFile, symlink); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content?path="+symlink)
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status=%d, want 403 for symlink escape on content", resp.StatusCode)
	}
}

func TestFilebrowserContentDirectoryReturns400(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "subdir")
	os.MkdirAll(sub, 0755)

	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content?path="+sub)
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Fatalf("status=%d, want 400 for directory path on content endpoint", resp.StatusCode)
	}
}

func TestFilebrowserContentMissingPathReturns400(t *testing.T) {
	dir := t.TempDir()
	tsURL, cleanup := setupFilebrowserServer(t, dir)
	defer cleanup()

	resp := doFilebrowserRequest(t, "GET", tsURL+"/api/filebrowser/content")
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Fatalf("status=%d, want 400 for missing path parameter", resp.StatusCode)
	}
}
