package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review round 2 (#421): the server log wiring sends log output to the
// rotating file under the config dir, so the durable log issue #416 relies
// on cannot silently disappear.
func TestSetupLogFileMirrorsLogToConfigDir(t *testing.T) {
	cfgDir := t.TempDir()
	w, closeFn, err := setupLogFile(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	prev := log.Writer()
	log.SetOutput(w)
	log.Printf("issue-416 marker line")
	log.SetOutput(prev)
	closeFn()

	data, err := os.ReadFile(filepath.Join(cfgDir, serverLogRelPath))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "issue-416 marker line") {
		t.Fatalf("server log = %q, want the marker line", data)
	}
}

func TestSetupLogFileReportsOpenFailure(t *testing.T) {
	// A regular file where the logs dir must go makes the open fail.
	cfgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfgDir, "logs"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := setupLogFile(cfgDir); err == nil {
		t.Fatal("setupLogFile returned nil error when the log file cannot be opened")
	}
}
