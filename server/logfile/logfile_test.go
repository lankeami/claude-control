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

// Review round 1 (#421): the log records session IDs, paths and errors, so it
// must be private to the owning user like api.key (0700 dir, 0600 files),
// including rotated backups and a pre-existing world-readable install.
func TestWriterFilesArePrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	path := filepath.Join(dir, "server.log")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	w, err := New(path, 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write([]byte("0123456789\n")); err != nil { // forces a rotation
		t.Fatal(err)
	}
	check := func(p string, want os.FileMode) {
		t.Helper()
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s mode = %o, want %o", p, got, want)
		}
	}
	check(dir, 0700)
	check(path, 0600)
	check(path+".1", 0600)
}

func TestWriteAfterCloseFails(t *testing.T) {
	w, err := New(filepath.Join(t.TempDir(), "server.log"), 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("x")); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("Write after Close err = %v, want closed error", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("second Close err = %v, want nil", err)
	}
}

// maxBackups <= 0 truncates by removing the old file without keeping a backup.
func TestWriterZeroBackupsKeepsNoBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	w, err := New(path, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, s := range []string{"first-line\n", "second-line\n"} {
		if _, err := w.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Errorf("backup exists with maxBackups=0 (err=%v)", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "second-line\n" {
		t.Errorf("active log = %q, want only the newest write", data)
	}
}

// A single write larger than maxBytes into an empty file is written whole
// without rotating an empty file into a backup.
func TestWriterOversizeFirstWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	w, err := New(path, 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	big := strings.Repeat("b", 50)
	if n, err := w.Write([]byte(big)); err != nil || n != 50 {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Errorf("empty file was rotated into a backup (err=%v)", err)
	}
	if data, _ := os.ReadFile(path); string(data) != big {
		t.Errorf("active log = %q", data)
	}
}

// Backups are ordered newest first: .1 holds the most recent rotated file.
func TestWriterBackupOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	w, err := New(path, 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, s := range []string{"AAAAAAAA\n", "BBBBBBBB\n", "CCCCCCCC\n"} {
		if _, err := w.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	for p, want := range map[string]string{path: "CCCCCCCC\n", path + ".1": "BBBBBBBB\n", path + ".2": "AAAAAAAA\n"} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Errorf("%s = %q, want %q", p, data, want)
		}
	}
}

// A failed rotation returns an error, and the writer recovers on the next
// Write instead of staying closed until restart (review round 2, #421). The
// failure comes from a non-empty directory at the backup path, so the test
// does not depend on file permissions and also works as root.
func TestWriterRecoversAfterFailedRotate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	w, err := New(path, 10, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write([]byte("0123456789")); err != nil {
		t.Fatal(err)
	}
	blocker := path + ".1"
	if err := os.MkdirAll(filepath.Join(blocker, "keep"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("more")); err == nil {
		t.Fatal("Write succeeded although rotation could not rename the log")
	}
	if err := os.RemoveAll(blocker); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Write([]byte("again")); err != nil || n != 5 {
		t.Fatalf("Write after failed rotate = %d, %v; want recovery", n, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "again" {
		t.Errorf("active log = %q, want %q", data, "again")
	}
	if data, _ := os.ReadFile(blocker); string(data) != "0123456789" {
		t.Errorf("backup = %q, want the pre-failure content", data)
	}
}
