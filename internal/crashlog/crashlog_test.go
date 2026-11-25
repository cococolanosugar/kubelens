package crashlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tempDir points the log of one test at a directory of its own.
func tempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(EnvDir, dir)
	return dir
}

// TestRecoverWritesTheReport checks the one thing a crash report has to be: the
// panic the window recovered from, with the stack that led to it.
func TestRecoverWritesTheReport(t *testing.T) {
	dir := tempDir(t)
	Version = "9.9.9-test"
	t.Cleanup(func() { Version = "dev" })

	func() {
		defer Recover("drawing the window")
		panic("boom")
	}()

	files, err := filepath.Glob(filepath.Join(dir, crashPrefix+"*.log"))
	if err != nil {
		t.Fatalf("listing the reports: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("%d crash reports, want one", len(files))
	}
	body, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("reading the report: %v", err)
	}
	for _, want := range []string{"9.9.9-test", "drawing the window", "panic: boom", "goroutine "} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the report lacks %q:\n%s", want, body)
		}
	}
}

// TestNotifyHearsTheCrash checks that the shell, which says what happened to the
// person in front of the window, is told where the report went.
func TestNotifyHearsTheCrash(t *testing.T) {
	tempDir(t)
	var told string
	SetNotify(func(path string) { told = path })
	t.Cleanup(func() { SetNotify(nil) })

	path := Crash("a test", "boom")
	if path == "" {
		t.Fatal("Crash wrote no report")
	}
	if told != path {
		t.Errorf("notified of %q, want %q", told, path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the report is not there: %v", err)
	}
}

// TestErrorsRotate checks that a window left running for weeks keeps a bounded
// log: the file rotates at maxBytes and only keep old files stay.
func TestErrorsRotate(t *testing.T) {
	dir := tempDir(t)
	filler := strings.Repeat("x", 4096)
	// A little over two files' worth: one rotation happens, and the log being
	// written fills up again.
	for range 600 {
		Errorf("%s", filler)
	}
	files, err := filepath.Glob(filepath.Join(dir, logName+"*"))
	if err != nil {
		t.Fatalf("listing the log: %v", err)
	}
	if len(files) < 2 {
		t.Fatalf("%d log files, want the log and its rotation", len(files))
	}
	if len(files) > keep+1 {
		t.Errorf("%d log files, want at most %d", len(files), keep+1)
	}
	if _, err := os.Stat(filepath.Join(dir, logName+".1")); err != nil {
		t.Errorf("the rotated log is not there: %v", err)
	}
	// The newest line is in the log being written, not the one rotated away.
	body, err := os.ReadFile(filepath.Join(dir, logName))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	if !strings.Contains(string(body), "error: "+filler) {
		t.Error("the log being written lacks the last line")
	}
}

// TestNoDirectoryDoesNotPanic checks the promise the whole package makes: a log
// that cannot be written says so on stderr and leaves the window running.
func TestNoDirectoryDoesNotPanic(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("writing the blocker: %v", err)
	}
	t.Setenv(EnvDir, blocker)
	Errorf("this goes nowhere: %v", os.ErrPermission)
	if path := Crash("a test", "boom"); path != "" {
		t.Errorf("Crash wrote %q under a path that is a file", path)
	}
}
