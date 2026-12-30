package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Issue #416: server logs go to a file under the instance dir and rotate.
func TestWriterCreatesFileAndDirs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "server.log")
	w, err := New(path, 1024, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write([]byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello\n" {
		t.Fatalf("log file = %q, want %q", data, "hello\n")
	}
}

func TestWriterRotatesAndKeepsMaxBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	w, err := New(path, 100, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	line := strings.Repeat("x", 59) + "\n" // 60 bytes: two lines exceed 100
	for i := 0; i < 10; i++ {
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > 100 {
		t.Errorf("active log size %d exceeds max 100", fi.Size())
	}
	for _, p := range []string{path + ".1", path + ".2"} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected rotated backup %s: %v", p, err)
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Errorf("backup beyond maxBackups exists (err=%v)", err)
	}
}

// Existing content counts toward the size limit after a restart.
func TestWriterAppendsAndRotatesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("y", 90)), 0644); err != nil {
		t.Fatal(err)
	}
	w, err := New(path, 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write([]byte(strings.Repeat("z", 20))); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("existing content was not rotated: %v", err)
	}
	if string(old) != strings.Repeat("y", 90) {
		t.Errorf("rotated content = %q", old)
	}
}
