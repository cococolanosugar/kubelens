package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// ids lists the columns of a table by their keys, in the order they draw.
func ids(columns []ui.TableColumn) []string {
	out := make([]string, 0, len(columns))
	for _, column := range columns {
		out = append(out, column.ID)
	}
	return out
}

// TestFitColumnsKeepsEveryColumnWhenThereIsRoom: a whole window shows the table
// it always showed.
func TestFitColumnsKeepsEveryColumnWhenThereIsRoom(t *testing.T) {
	columns := fitColumns(columnsByKind[kube.KindPods], nil, true, 0)
	want := []string{
		model.KeyNamespace, model.KeyName, model.KeyReady, model.KeyStatus,
		model.KeyRestarts, model.KeyAge, model.KeyNode,
	}
	if got := ids(columns); !equalStrings(got, want) {
		t.Fatalf("the columns are %v, want %v", got, want)
	}
}

// TestFitColumnsDropsTheColumnsThatWait: a pane with room for four columns keeps
// the state a person scans first and lets the detail wait.
func TestFitColumnsDropsTheColumnsThatWait(t *testing.T) {
	columns := fitColumns(columnsByKind[kube.KindPods], nil, true, 500)
	want := []string{model.KeyNamespace, model.KeyName, model.KeyReady, model.KeyStatus}
	if got := ids(columns); !equalStrings(got, want) {
		t.Fatalf("the columns are %v, want %v", got, want)
	}
	// Room for one more takes the restarts, which are worth more than the age.
	columns = fitColumns(columnsByKind[kube.KindPods], nil, true, 560)
	want = append(want, model.KeyRestarts)
	if got := ids(columns); !equalStrings(got, want) {
		t.Fatalf("the columns at 560 DIPs are %v, want %v", got, want)
	}
}

// TestFitColumnsKeepsTheNameWhateverElse: a table without its name says
// nothing about what its rows are, so the name is kept even in a room no wider
// than it.
func TestFitColumnsKeepsTheNameWhateverElse(t *testing.T) {
	columns := fitColumns(columnsByKind[kube.KindPods], nil, true, 10)
	if got := ids(columns); !equalStrings(got, []string{model.KeyName}) {
		t.Fatalf("the columns are %v, want the name alone", got)
	}
}

// TestFitColumnsNeverShowsWhatWasHidden: what the column menu hid stays hidden,
// however much room the pane has.
func TestFitColumnsNeverShowsWhatWasHidden(t *testing.T) {
	hidden := map[string]bool{model.KeyReady: true, model.KeyAge: true}
	for _, budget := range []int{0, 400, 800, 2000} {
		for _, key := range ids(fitColumns(columnsByKind[kube.KindPods], hidden, true, budget)) {
			if key == model.KeyReady || key == model.KeyAge {
				t.Fatalf("the columns at %d DIPs hold %q, which the menu hid", budget, key)
			}
		}
	}
}

// TestSplitPaneChoosesFewerColumns: half a window is not room for a table sized
// for a whole one, so the split pane drops columns rather than squeezing them.
func TestSplitPaneChoosesFewerColumns(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	wide := s.columns()
	s.toggleSplit()
	tt.Frame()
	narrow := s.columns()
	if len(narrow) >= len(wide) {
		t.Fatalf("the split pane shows %d columns and the window %d, want fewer",
			len(narrow), len(wide))
	}
	if len(narrow) == 0 || narrow[0].ID != model.KeyNamespace || narrow[1].ID != model.KeyName {
		t.Fatalf("the split pane's columns are %v, want the namespace then the name", ids(narrow))
	}
}

// TestTheSplitColumnsFitTheirPane: the columns a pane shows take no more room
// than the pane has, so the last one is not cut by the window's edge.
func TestTheSplitColumnsFitTheirPane(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	budget := s.columnBudget()
	if budget <= 0 {
		t.Fatalf("the split table has no budget: %d", budget)
	}
	used := 0
	for _, column := range s.columns() {
		width := column.Width
		if width <= 0 {
			width = column.MinWidth
		}
		used += int(width)
	}
	if used > budget {
		t.Fatalf("the columns take %d DIPs of a %d DIP budget: %v", used, budget, ids(s.columns()))
	}
}

// TestNarrowingTheDividerDropsMoreColumns: the columns follow the divider, both
// ways, because the pane's room is measured every frame.
func TestNarrowingTheDividerDropsMoreColumns(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	half := len(s.columns())

	s.splitPct = 28
	tt.Frame()
	narrow := len(s.columns())
	if narrow >= half {
		t.Fatalf("the narrow pane shows %d columns, the half pane %d: want fewer", narrow, half)
	}

	s.splitPct = 62
	tt.Frame()
	wide := len(s.columns())
	if wide <= narrow {
		t.Fatalf("the widened pane shows %d columns, the narrow one %d: want more", wide, narrow)
	}
	if wide > len(columnsByKind[kube.KindPods])+1 {
		t.Fatalf("the widened pane shows %d columns, more than the kind has", wide)
	}
}

// equalStrings reports whether two lists of strings are the same, in order.
func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
