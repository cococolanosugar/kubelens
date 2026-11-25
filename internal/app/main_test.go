package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain points the settings of every window a test builds at a directory of
// its own: a test run must not change what the person at this machine uses, and
// the real cluster tests open the window the way the app does.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kubelens-test-")
	if err != nil {
		panic("no directory for the test's settings: " + err.Error())
	}
	if err := os.Setenv("KUBELENS_CONFIG", filepath.Join(dir, "config.json")); err != nil {
		panic("cannot point the settings at the test's directory: " + err.Error())
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
