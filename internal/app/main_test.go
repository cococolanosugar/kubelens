package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain points the settings of every window a test builds at a directory of
// its own: a test run must not change what the person at this machine uses, and
// the real cluster tests open the window the way the app does.
//
// The file starts marked as onboarded: a window that ran before opens on its
// table, and a test is not a person meeting the app for the first time. The
// welcome page has tests of its own, which write their own unmarked file.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kubelens-test-")
	if err != nil {
		panic("no directory for the test's settings: " + err.Error())
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{\"version\":1,\"onboarded\":true}\n"), 0o600); err != nil {
		panic("cannot write the test's settings: " + err.Error())
	}
	if err := os.Setenv("KUBELENS_CONFIG", path); err != nil {
		panic("cannot point the settings at the test's directory: " + err.Error())
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
