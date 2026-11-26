package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// TestCtrlShiftArrowMovesTheTabToTheOtherPane: the keyboard move is the move a
// drag over the other pane's strip makes.
func TestCtrlShiftArrowMovesTheTabToTheOtherPane(t *testing.T) {
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	// Give the right pane a tab of its own, so the move is a move rather than a
	// merge into a tab that already shows the resource.
	s.switchPane(1)
	s.setKind(kube.KindDeployments)
	tt.Frame()
	s.switchPane(0)
	tt.Frame()
	shown := s.kind
	if shown == kube.KindDeployments {
		t.Fatalf("the left pane shows %q, want another kind", shown)
	}
	before := len(s.panes[1].views)

	tt.Key(ui.Ctrl|ui.Shift, ui.KeyRight)
	tt.Frame()

	if !s.split {
		t.Fatal("the window is no longer split")
	}
	if got := len(s.panes[1].views); got != before+1 {
		t.Fatalf("the right pane holds %d tabs, want %d", got, before+1)
	}
	found := false
	for _, v := range s.panes[1].views {
		if v.kind == shown {
			found = true
		}
	}
	if !found {
		t.Fatalf("the right pane is %v, want the %q of the left", kindsOf(s.panes[1].views), shown)
	}
	for _, v := range s.views {
		if v.kind == shown {
			t.Fatalf("the left pane still holds %q: %v", shown, kindsOf(s.views))
		}
	}
	if !strings.Contains(s.status, "moved") {
		t.Errorf("status %q, want the move named", s.status)
	}
}

// TestTheMoveKeySaysItNeedsASplit: with one pane there is nowhere to move the
// tab to, and the key says so rather than doing nothing.
func TestTheMoveKeySaysItNeedsASplit(t *testing.T) {
	s := openKinds(t, kube.KindDeployments)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	before := len(s.views)

	tt.Key(ui.Ctrl|ui.Shift, ui.KeyRight)
	tt.Frame()

	if s.split {
		t.Fatal("the window split")
	}
	if len(s.views) != before {
		t.Fatalf("the window holds %d tabs, want %d", len(s.views), before)
	}
	if !strings.Contains(s.status, "one pane") {
		t.Errorf("status %q, want it to say the window is one pane", s.status)
	}
}

// TestThePaletteMovesTheTabOnlyWhenThereIsAnotherPane: the palette offers the
// move where it means something, and its command moves the tab the key does.
func TestThePaletteMovesTheTabOnlyWhenThereIsAnotherPane(t *testing.T) {
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()

	if _, ok := findPaletteCommand(s, "action:movetab"); ok {
		t.Fatal("one pane, and the palette offers to move a tab to another")
	}

	s.toggleSplit()
	tt.Frame()
	s.switchPane(1)
	s.setKind(kube.KindDeployments)
	tt.Frame()
	s.switchPane(0)
	tt.Frame()
	shown := s.kind
	cmd, ok := findPaletteCommand(s, "action:movetab")
	if !ok {
		t.Fatalf("the split window's palette has no move: %v", paletteIDs(s.paletteCommands()))
	}
	cmd.run()
	tt.Frame()

	found := false
	for _, v := range s.panes[1].views {
		if v.kind == shown {
			found = true
		}
	}
	if !found {
		t.Fatalf("the right pane is %v, want the %q the command moved", kindsOf(s.panes[1].views), shown)
	}
}

// TestAColumnTheKindCallsOptionalWaitsBehindTheRest: a kind the cluster defines
// declares the wide columns it prints only with -o wide wherever it likes; a
// narrow pane keeps its own columns first whichever order they were declared.
func TestAColumnTheKindCallsOptionalWaitsBehindTheRest(t *testing.T) {
	s, _ := testState(t)
	s.kinds = append(s.kinds, kube.Kind{
		Name:    "Gadgets",
		Group:   "example.com",
		Dynamic: true,
		Columns: []kube.Column{
			// Declared first, and optional: declaration order alone would keep
			// it and drop the phase, which a person reads first.
			{Name: "Detail", Type: kube.ColumnString, JSONPath: ".spec.detail", Priority: 1},
			{Name: "Phase", Type: kube.ColumnString, JSONPath: ".status.phase"},
		},
	})
	s.kind = "Gadgets"
	defs := s.dynamicColumns()
	priorities := map[string]int{}
	for _, def := range defs {
		priorities[def.Title] = def.Priority
	}
	if priorities["Phase"] >= priorities["Detail"] {
		t.Fatalf("the phase waits at %d and the optional detail at %d: want the optional column last",
			priorities["Phase"], priorities["Detail"])
	}

	columns := fitColumns(defs, nil, false, 250)
	titles := make([]string, 0, len(columns))
	for _, column := range columns {
		titles = append(titles, column.Title)
	}
	if !slices.Contains(titles, "Phase") {
		t.Errorf("the narrow table's columns are %v, want the phase", titles)
	}
	if slices.Contains(titles, "Detail") {
		t.Errorf("the narrow table's columns are %v, want the optional detail to wait", titles)
	}
}

// paletteCommand finds one of the palette's commands by id.
func findPaletteCommand(s *State, id string) (paletteCommand, bool) {
	for _, cmd := range s.paletteCommands() {
		if cmd.id == id {
			return cmd, true
		}
	}
	return paletteCommand{}, false
}

// paletteIDs lists the palette's commands by id, for a failure that says what it
// offered instead.
func paletteIDs(cmds []paletteCommand) []string {
	out := make([]string, 0, len(cmds))
	for _, cmd := range cmds {
		out = append(out, cmd.id)
	}
	return out
}
