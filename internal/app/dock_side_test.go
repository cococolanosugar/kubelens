package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// fakeDock is a dock tab with a label and a side, for the tests of the dock's
// row itself: reading logs would need a cluster, and the row does not.
type fakeDock struct {
	label string
	side  string
}

func (f *fakeDock) tabLabel() string         { return f.label }
func (f *fakeDock) draw(*ui.Context, *State) {}
func (f *fakeDock) stop()                    {}
func (f *fakeDock) paneSide() string         { return f.side }

// TestClickingADockTabTakesThePaneItCameFrom: a log or terminal belongs to the
// pane its object was chosen in, so clicking its tab brings that pane forward.
func TestClickingADockTabTakesThePaneItCameFrom(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	s.tabs = []dockTab{&fakeDock{label: "Logs of api", side: paneName(0)}}
	s.tab, s.dockOpen = 0, true
	s.switchPane(1)
	tt.Frame()
	if s.paneActive != 1 {
		t.Fatalf("the window acts on pane %d, want the right one", s.paneActive)
	}
	row, ok := tt.Find("Logs of api")
	if !ok {
		t.Fatalf("the dock tab is not drawn: %q", tt.Texts())
	}
	tt.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	if s.paneActive != 0 {
		t.Fatalf("the window acts on pane %d, want the left one the tab came from", s.paneActive)
	}
}

// TestADockTabWithoutASideLeavesThePanesAlone: a tab opened before the window
// was split belongs to no pane, and clicking it moves nothing.
func TestADockTabWithoutASideLeavesThePanesAlone(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	s.tabs = []dockTab{&fakeDock{label: "Logs of api"}}
	s.tab, s.dockOpen = 0, true
	s.switchPane(1)
	tt.Frame()
	row, ok := tt.Find("Logs of api")
	if !ok {
		t.Fatalf("the dock tab is not drawn: %q", tt.Texts())
	}
	tt.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	if s.paneActive != 1 {
		t.Fatalf("the window acts on pane %d, want the right one still", s.paneActive)
	}
}

// TestPaneOfSide reads the two sides back to their panes, and says what an
// unsided tab is.
func TestPaneOfSide(t *testing.T) {
	if got := paneOfSide(paneName(0)); got != 0 {
		t.Errorf("paneOfSide(%q) = %d, want 0", paneName(0), got)
	}
	if got := paneOfSide(paneName(1)); got != 1 {
		t.Errorf("paneOfSide(%q) = %d, want 1", paneName(1), got)
	}
	if got := paneOfSide(""); got != -1 {
		t.Errorf("paneOfSide(\"\") = %d, want -1", got)
	}
}
