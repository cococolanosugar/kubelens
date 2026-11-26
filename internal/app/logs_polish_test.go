package app

import (
	"strings"
	"testing"
	"time"
)

// The log round: a regular expression in a filter, the seams a log keeps where
// it starts over, and saving what a tab holds.

// waitAnswer flushes the window until done answers true: a dialog's answer comes
// from a goroutine, so it lands a frame later.
func waitAnswer(t *testing.T, s *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the answer never came")
}
func TestTheRegexFilterKeepsWhatTheExpressionMatches(t *testing.T) {
	s, _ := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return tab.ended })

	tab.filterRegex = true
	tab.filter = `handler fail.*boom`
	tab.drain()
	if len(tab.shown) != 1 {
		t.Fatalf("the expression keeps %d lines, want the one failure: %v", len(tab.shown), tab.shown)
	}
	if line, _ := tab.line(tab.shown[0]); !strings.Contains(line, "handler failed") {
		t.Errorf("the kept line is %q", line)
	}
	if tab.filterError != "" {
		t.Errorf("a good expression reports %q", tab.filterError)
	}
	// The same text without the mode is a run of characters, not an expression.
	tab.filterRegex = false
	tab.drain()
	if len(tab.shown) != 0 {
		t.Errorf("the text keeps %v without the mode, want nothing", tab.shown)
	}
}

func TestABadRegexKeepsTheLinesTheTabShowed(t *testing.T) {
	s, _ := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return tab.ended })

	tab.filterRegex = true
	tab.filter = "("
	tab.drain()
	if tab.filterError == "" {
		t.Fatal("an expression that does not compile said nothing")
	}
	if len(tab.shown) != len(tab.lines) {
		t.Errorf("the filter kept %d of %d lines after a bad expression, want them all", len(tab.shown), len(tab.lines))
	}
	// Fixing the expression clears the complaint.
	tab.filter = `\w+`
	tab.drain()
	if tab.filterError != "" {
		t.Errorf("a good expression still reports %q", tab.filterError)
	}
}

func TestThePreviousRunIsMarkedWhereItBegins(t *testing.T) {
	s, _ := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return tab.ended })

	tab.previous = true
	s.applyLogControls(tab)
	waitLogs(t, s, func() bool { return tab.ended && len(tab.lines) > 3 })

	var mark string
	at := -1
	for i, line := range tab.lines {
		if isLogMark(line) {
			mark, at = line, i
		}
	}
	if mark == "" {
		t.Fatalf("the log of another run has no mark: %q", tab.lines)
	}
	if !strings.Contains(mark, "before this one") {
		t.Errorf("the mark is %q, want it to say which run follows", mark)
	}
	// The three lines the tab read come first, then the mark, then the three of
	// the run before: the tab keeps both runs and says where one ends.
	if at != 3 || len(tab.lines) != 7 {
		t.Errorf("the mark is at %d of %d lines, want the seam after the first three: %q", at, len(tab.lines), tab.lines)
	}
}

func TestSavingALogWritesTheLinesAndWhatItRead(t *testing.T) {
	s, _ := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return tab.ended })

	var name, data string
	s.SetSaveFile(func(gotName string, got []byte) (string, error) {
		name, data = gotName, string(got)
		return `C:\logs\` + gotName, nil
	})
	s.saveLogsAs(tab)
	waitAnswer(t, s, func() bool { return strings.Contains(s.status, "log saved") })

	if name != "api-7d9f2c-2kx-app.log" {
		t.Errorf("the suggested name is %q", name)
	}
	for _, want := range []string{"# default/api-7d9f2c-2kx container=app", "handler failed: boom"} {
		if !strings.Contains(data, want) {
			t.Errorf("the saved log lacks %q:\n%s", want, data)
		}
	}
	if !strings.Contains(s.status, `C:\logs\`) {
		t.Errorf("the status is %q, want where the log went", s.status)
	}
}
