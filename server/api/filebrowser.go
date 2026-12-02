package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type fileBrowserEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size"`
}

// handleFileBrowser lists files and directories at the given path, scoped to
// the managed session's CWD. Hidden files (names starting with ".") are
// excluded by default unless ?hidden=true is set.
func (s *Server) handleFileBrowser(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	dirPath := r.URL.Query().Get("path")
	showHidden := r.URL.Query().Get("hidden") == "true"

	if sessionID == "" {
		http.Error(w, `{"error":"session_id is required"}`, http.StatusBadRequest)
		return
	}

	sess, err := s.store.GetSessionByID(sessionID)
	if err != nil {
		http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
		return
	}

	if dirPath == "" {
		dirPath = sess.EffectiveCWD()
	}

	// Resolve to absolute and clean
	dirPath, err = filepath.Abs(dirPath)
	if err != nil {
		http.Error(w, `{"error":"invalid path"}`, http.StatusBadRequest)
		return
	}

	// Resolve symlinks for security check
	resolved, err := filepath.EvalSymlinks(dirPath)
	if err != nil {
		http.Error(w, `{"error":"path not found"}`, http.StatusNotFound)
		return
	}

	// Security: path must be within session CWD (no temp dir allowance for browsing)
	cwd := sess.EffectiveCWD()
	if !pathWithinCWD(resolved, cwd) {
		http.Error(w, `{"error":"path is outside session working directory"}`, http.StatusForbidden)
		return
	}

	info, err := os.Stat(resolved)
	if err != nil {
		http.Error(w, `{"error":"path not found"}`, http.StatusNotFound)
		return
	}
	if !info.IsDir() {
		http.Error(w, `{"error":"path is not a directory"}`, http.StatusBadRequest)
		return
	}

	dirEntries, err := os.ReadDir(resolved)
	if err != nil {
		http.Error(w, `{"error":"cannot read directory"}`, http.StatusInternalServerError)
		return
	}

	var entries []fileBrowserEntry
	for _, e := range dirEntries {
		name := e.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		entries = append(entries, fileBrowserEntry{
			Name:  name,
			Path:  filepath.Join(dirPath, name),
			IsDir: e.IsDir(),
			Size:  info.Size(),
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		// Directories first, then alphabetical
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	if entries == nil {
		entries = []fileBrowserEntry{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"current": dirPath,
		"entries": entries,
	})
}

const fileBrowserMaxSize = 1 << 20 // 1MB

// handleFileBrowserContent returns the content of a single file, with binary
// detection and 1MB truncation.
func (s *Server) handleFileBrowserContent(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	filePath := r.URL.Query().Get("path")

	if sessionID == "" || filePath == "" {
		http.Error(w, `{"error":"session_id and path are required"}`, http.StatusBadRequest)
		return
	}

	sess, err := s.store.GetSessionByID(sessionID)
	if err != nil {
		http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
		return
	}

	// Resolve symlinks
	resolved, err := filepath.EvalSymlinks(filePath)
	if err != nil {
		http.Error(w, `{"error":"file not found"}`, http.StatusNotFound)
		return
	}

	// Security: must be within session CWD
	cwd := sess.EffectiveCWD()
	if !pathWithinCWD(resolved, cwd) {
		http.Error(w, `{"error":"file is outside session working directory"}`, http.StatusForbidden)
		return
	}

	info, err := os.Stat(resolved)
	if err != nil {
		http.Error(w, `{"error":"file not found"}`, http.StatusNotFound)
		return
	}
	if info.IsDir() {
		http.Error(w, `{"error":"path is a directory, not a file"}`, http.StatusBadRequest)
		return
	}

	f, err := os.Open(resolved)
	if err != nil {
		http.Error(w, `{"error":"file not found"}`, http.StatusNotFound)
		return
	}
	defer f.Close()

	buf := make([]byte, fileBrowserMaxSize+1)
	n, _ := f.Read(buf)
	buf = buf[:n]

	truncated := n > fileBrowserMaxSize
	if truncated {
		buf = buf[:fileBrowserMaxSize]
	}

	// Binary detection: check first 512 bytes for null bytes
	checkLen := n
	if checkLen > 512 {
		checkLen = 512
	}
	binary := bytes.IndexByte(buf[:checkLen], 0) >= 0

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"path":      filePath,
		"content":   string(buf),
		"exists":    true,
		"truncated": truncated,
		"binary":    binary,
	})
}

// pathWithinCWD checks if the resolved path is within the session CWD only
// (no temp dir fallback, unlike pathWithinAllowedRoots). Used for the file
// browser which should strictly scope to the project directory.
func pathWithinCWD(resolved, cwd string) bool {
	if cwd == "" {
		return false
	}
	resolvedCWD, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		resolvedCWD = cwd
	}
	rel, err := filepath.Rel(resolvedCWD, resolved)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
