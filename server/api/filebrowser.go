package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type fileBrowserEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	IsDir    bool   `json:"is_dir"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

// fileBrowserRoot returns the root boundary for the file browser.
// Uses FILEBROWSER_ROOT if set, otherwise defaults to $HOME.
func fileBrowserRoot() string {
	if r := os.Getenv("FILEBROWSER_ROOT"); r != "" {
		return r
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return ""
}

// pathWithinRoot checks whether resolved is inside the root boundary.
// Fails closed: if root is empty, no paths are allowed.
func pathWithinRoot(resolved, root string) bool {
	if root == "" {
		return false
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		resolvedRoot = root
	}
	if resolved == resolvedRoot {
		return true
	}
	rel, err := filepath.Rel(resolvedRoot, resolved)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// handleFileBrowser lists files and directories at the given path. No session
// scoping — the browser can access any directory on the host (subject to the
// optional FILEBROWSER_ROOT boundary). Defaults to $HOME when no path is given.
// Hidden files (names starting with ".") are excluded unless ?hidden=true.
func (s *Server) handleFileBrowser(w http.ResponseWriter, r *http.Request) {
	dirPath := r.URL.Query().Get("path")
	showHidden := r.URL.Query().Get("hidden") == "true"

	if dirPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			http.Error(w, `{"error":"cannot determine home directory"}`, http.StatusInternalServerError)
			return
		}
		dirPath = home
	}

	// Resolve to absolute and clean
	dirPath, err := filepath.Abs(dirPath)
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

	// Security: if a root boundary is configured, path must be within it
	root := fileBrowserRoot()
	if !pathWithinRoot(resolved, root) {
		http.Error(w, `{"error":"path is outside allowed root"}`, http.StatusForbidden)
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
		fi, err := e.Info()
		if err != nil {
			continue
		}
		entries = append(entries, fileBrowserEntry{
			Name:     name,
			Path:     filepath.Join(dirPath, name),
			IsDir:    e.IsDir(),
			Size:     fi.Size(),
			Modified: fi.ModTime().UTC().Format(time.RFC3339),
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

	parent := filepath.Dir(dirPath)
	if parent == dirPath {
		// At filesystem root — no parent
		parent = ""
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"current": dirPath,
		"parent":  parent,
		"entries": entries,
	})
}

const fileBrowserMaxSize = 1 << 20 // 1MB

// handleFileBrowserContent returns the content of a single file, with binary
// detection and 1MB truncation. No session scoping — subject to the optional
// FILEBROWSER_ROOT boundary.
func (s *Server) handleFileBrowserContent(w http.ResponseWriter, r *http.Request) {
	filePath := r.URL.Query().Get("path")

	if filePath == "" {
		http.Error(w, `{"error":"path is required"}`, http.StatusBadRequest)
		return
	}

	// Resolve to absolute
	filePath, err := filepath.Abs(filePath)
	if err != nil {
		http.Error(w, `{"error":"invalid path"}`, http.StatusBadRequest)
		return
	}

	// Resolve symlinks for security check
	resolved, err := filepath.EvalSymlinks(filePath)
	if err != nil {
		http.Error(w, `{"error":"file not found"}`, http.StatusNotFound)
		return
	}

	// Security: if a root boundary is configured, path must be within it
	root := fileBrowserRoot()
	if !pathWithinRoot(resolved, root) {
		http.Error(w, `{"error":"file is outside allowed root"}`, http.StatusForbidden)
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
		"size":      info.Size(),
		"modified":  info.ModTime().UTC().Format(time.RFC3339),
	})
}
