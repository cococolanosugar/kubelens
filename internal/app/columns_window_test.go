package app

import (
	"slices"

	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// TestANarrowWindowDropsColumns: a window dragged narrow chooses its columns
// from the room it has, as a split pane does, rather than squeezing every one
// until its header reads "R…" and its last value runs past the edge.
func TestANarrowWindowDropsColumns(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	wide := ids(s.columns())
	if len(wide) != len(columnsByKind[kube.KindPods])+1 {
		t.Fatalf("the wide window shows %v, want every column of the kind", wide)
	}

	tt.SetSize(900, 900)
	tt.Frame()
	narrow := ids(s.columns())
	if len(narrow) >= len(wide) {
		t.Fatalf("the narrow window shows %v, the wide one %v: want fewer", narrow, wide)
	}
	// The name, and the state a person scans first, are what a narrow window
	// keeps.
	for _, keep := range []string{model.KeyName, model.KeyNamespace, model.KeyReady, model.KeyStatus} {
		if !slices.Contains(narrow, keep) {
			t.Errorf("the narrow window's columns %v lack %q", narrow, keep)
		}
	}
	// The node a pod runs on is the first of the kind's columns to wait.
	if slices.Contains(narrow, model.KeyNode) {
		t.Errorf("the narrow window's columns %v keep the node column", narrow)
	}

	tt.SetSize(1440, 900)
	tt.Frame()
	if got := ids(s.columns()); !equalStrings(got, wide) {
		t.Fatalf("the widened window shows %v, want the columns it had %v", got, wide)
	}
}

// TestTheWindowKeepsItsColumnsOffTheEdge: the columns are chosen for the window
// less the strip the table keeps before the edge, so the last column ends
// inside the window rather than against it.
func TestTheWindowKeepsItsColumnsOffTheEdge(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 900, 900)
	tt.Frame()
	width := int(s.tableWidth)
	if width <= 0 {
		t.Fatalf("the window's table has no room: %d", width)
	}
	budget := s.columnBudget()
	if budget <= 0 {
		t.Fatalf("the window's table has no budget: %d", budget)
	}
	if gap := width - budget; gap < tableColumnChrome+tableEdgeInset {
		t.Fatalf("a budget of %d DIPs leaves %d of the table's %d DIPs: want the chrome and the edge strip",
			budget, gap, width)
	}
}

// TestANarrowWindowStillHidesWhatTheMenuHid: the columns the column menu hid
// stay hidden at every width, however much room the window has.
func TestANarrowWindowStillHidesWhatTheMenuHid(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleColumn(model.KeyStatus)
	tt.Frame()
	for _, width := range []int{1440, 900, 1100} {
		tt.SetSize(width, 900)
		tt.Frame()
		if slices.Contains(ids(s.columns()), model.KeyStatus) {
			t.Fatalf("the window at %d DIPs shows the status column, which the menu hid", width)
		}
	}
}
