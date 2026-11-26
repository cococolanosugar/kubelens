package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// logTabOf is a tab holding the lines, as a stream that ended left it: the
// lines carry the time the cluster stamped them with.
func logTabOf(lines ...string) *logTab {
	tab := &logTab{timestamps: true, selIdx: -1}
	tab.append(lines)
	return tab
}

// clickCopy builds a window with one button, clicks it, and hands back the
// tester: its clipboard is where the tab's copy wrote.
func clickCopy(t *testing.T, s *State, tab *logTab) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			if ui.Button(c, "Copy").Clicked() {
				s.copyLogLines(c, tab)
			}
		})
	}, 400, 200)
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	return tt
}

// TestCopyingChosenLogLinesKeepsTheOrderOfTheTab copies lines chosen out of
// order: the clipboard follows the log, not the clicks.
func TestCopyingChosenLogLinesKeepsTheOrderOfTheTab(t *testing.T) {
	s, _ := testState(t)
	tab := logTabOf(
		"2026-01-01T00:00:00Z one",
		"2026-01-01T00:00:01Z two",
		"2026-01-01T00:00:02Z three",
	)
	tab.sel.Add(tab.shown[2])
	tab.sel.Add(tab.shown[0])

	tt := clickCopy(t, s, tab)
	want := "2026-01-01T00:00:00Z one\n2026-01-01T00:00:02Z three"
	if got := tt.Clipboard(); got != want {
		t.Errorf("clipboard = %q, want %q", got, want)
	}
	if !strings.Contains(s.status, "copied 2 log lines") {
		t.Errorf("status %q, want the copied lines counted", s.status)
	}
}

// TestCopyingWithoutTimesLeavesTheStampsOut copies what the tab shows: with the
// times hidden, the clipboard holds the container's words alone.
func TestCopyingWithoutTimesLeavesTheStampsOut(t *testing.T) {
	s, _ := testState(t)
	tab := logTabOf("2026-01-01T00:00:00Z one", "2026-01-01T00:00:01Z two")
	tab.timestamps = false
	tab.sel.Add(tab.shown[0])
	tab.sel.Add(tab.shown[1])

	tt := clickCopy(t, s, tab)
	if got, want := tt.Clipboard(), "one\ntwo"; got != want {
		t.Errorf("clipboard = %q, want %q", got, want)
	}
}

// TestCopyingNothingSaysHowToChoose covers Copy with nothing chosen: it copies
// nothing and says how to choose, rather than writing an empty clipboard.
func TestCopyingNothingSaysHowToChoose(t *testing.T) {
	s, _ := testState(t)
	tab := logTabOf("one")

	tt := clickCopy(t, s, tab)
	if got := tt.Clipboard(); got != "" {
		t.Errorf("clipboard = %q, want it untouched", got)
	}
	if !strings.Contains(s.status, "choose the log lines") {
		t.Errorf("status %q, want it to say how to choose", s.status)
	}
}

// TestCopyingLinesTheRingDroppedSaysSo covers a choice whose lines the ring
// forgot: the tab says so and lets go of the choice.
func TestCopyingLinesTheRingDroppedSaysSo(t *testing.T) {
	s, _ := testState(t)
	tab := logTabOf("one")
	tab.sel.Add(999) // a line number the ring no longer holds

	tt := clickCopy(t, s, tab)
	if got := tt.Clipboard(); got != "" {
		t.Errorf("clipboard = %q, want it untouched", got)
	}
	if !strings.Contains(s.status, "nothing of the lines chosen") {
		t.Errorf("status %q, want it to say the lines are gone", s.status)
	}
	if tab.sel.Len() != 0 {
		t.Errorf("%d lines still chosen, want the choice let go", tab.sel.Len())
	}
}

// TestCopyingSkipsTheTabsOwnMarks covers a batch with a seam in it: the tab's
// note is not the container's output and is not copied.
func TestCopyingSkipsTheTabsOwnMarks(t *testing.T) {
	s, _ := testState(t)
	tab := logTabOf("2026-01-01T00:00:00Z one")
	tab.appendMark("the container restarted")
	tab.sel.Add(tab.shown[0])
	tab.sel.Add(tab.shown[1])

	tt := clickCopy(t, s, tab)
	if got, want := tt.Clipboard(), "2026-01-01T00:00:00Z one"; got != want {
		t.Errorf("clipboard = %q, want %q", got, want)
	}
	if !strings.Contains(s.status, "copied 1 log lines") {
		t.Errorf("status %q, want one line counted", s.status)
	}
}
