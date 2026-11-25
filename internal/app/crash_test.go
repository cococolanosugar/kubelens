package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// logDir points the window's log at a directory of the test's own.
func logDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("KUBELENS_LOGS", dir)
	return dir
}

// TestFailedFrameWritesAReport checks the promise of a frame that panics: the
// window recovers, the report is on disk with the step it failed in, and the
// frame counter says how many have.
func TestFailedFrameWritesAReport(t *testing.T) {
	dir := logDir(t)
	s, _ := testState(t)

	func() {
		defer s.recoverFrame()
		panic("a frame that cannot be drawn")
	}()

	if !s.crashShown {
		t.Error("the window did not move to the crash page")
	}
	if s.crashFrames != 1 {
		t.Errorf("%d failed frames, want 1", s.crashFrames)
	}
	if s.crashReport == "" {
		t.Fatal("no report was written")
	}
	if !strings.HasPrefix(s.crashReport, dir) {
		t.Errorf("the report went to %q, want a file under %q", s.crashReport, dir)
	}
	body, err := os.ReadFile(s.crashReport)
	if err != nil {
		t.Fatalf("reading the report: %v", err)
	}
	for _, want := range []string{"drawing the window", "a frame that cannot be drawn", "goroutine "} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the report lacks %q:\n%s", want, body)
		}
	}
}

// TestCrashPageSaysWhereTheReportIs checks the page a person actually sees: the
// path of the report, and the way back to the window.
func TestCrashPageSaysWhereTheReportIs(t *testing.T) {
	logDir(t)
	s, _ := testState(t)
	report := filepath.Join(os.Getenv("KUBELENS_LOGS"), "crash-20260101-000000.log")
	s.crashShown, s.crashFrames, s.crashReport = true, 1, report

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	for _, want := range []string{"The window could not draw itself", report, "Draw again", "Open the log folder"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
	// The window's table is gone while the page is up: this is the window.
	if tt.HasText("Pods") {
		t.Errorf("the crash page still draws the table; texts %q", tt.Texts())
	}

	if err := tt.Click("Draw again"); err != nil {
		t.Fatalf("clicking Draw again: %v", err)
	}
	tt.Frame()
	if s.crashShown {
		t.Error("Draw again did not put the window back")
	}
}

// TestCrashPageStopsOfferingAfterTooManyFailures checks the limit: a view that
// panics every frame is a report to send, not a frame to retry forever.
func TestCrashPageStopsOfferingAfterTooManyFailures(t *testing.T) {
	logDir(t)
	s, _ := testState(t)
	s.crashShown, s.crashFrames = true, crashLimit

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	if tt.HasText("Draw again") {
		t.Error("the page still offers to draw again after the limit")
	}
	if !tt.HasText("this build cannot draw the window") {
		t.Errorf("the page does not say it gave up; texts %q", tt.Texts())
	}
}

// TestOpeningTheLogFolderUsesTheShell checks the button's two paths: the shell
// is told the directory, and a window nothing wired says where the log is.
func TestOpeningTheLogFolderUsesTheShell(t *testing.T) {
	dir := logDir(t)
	s, _ := testState(t)

	var opened string
	s.SetOpenFolder(func(path string) { opened = path })
	s.openLogFolder()
	if opened != dir {
		t.Errorf("the shell was asked for %q, want %q", opened, dir)
	}

	unwired, _ := testState(t)
	unwired.SetOpenFolder(nil)
	unwired.openLogFolder()
	if !strings.Contains(unwired.status, dir) {
		t.Errorf("a window without a shell says %q, want the directory %q", unwired.status, dir)
	}
}

// TestSettingsPageNamesTheLog checks that the folder a report goes to is one
// click from the page, not a path a person has to know.
func TestSettingsPageNamesTheLog(t *testing.T) {
	dir := logDir(t)
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	if !s.settingsOpen {
		t.Fatalf("Ctrl+, did not open the page; status %q", s.status)
	}
	for _, want := range []string{"LOGS", "Open the log folder", dir} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
}

// TestCrashPageShot renders the page a failed frame shows, for the report that
// goes with a release: it writes only what KUBELENS_SHOT names.
//
//	KUBELENS_SHOT=build/crash.png go test ./internal/app -run TestCrashPageShot
func TestCrashPageShot(t *testing.T) {
	out := os.Getenv("KUBELENS_SHOT")
	if out == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to render the crash page")
	}
	logDir(t)
	s, _ := testState(t)
	report := filepath.Join(os.Getenv("KUBELENS_LOGS"), "crash-20261126-030000.log")
	s.crashShown, s.crashFrames, s.crashReport = true, 1, report
	shot(t, out, s)
}
