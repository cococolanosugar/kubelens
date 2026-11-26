package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/model"
)

// TestAWideWindowFillsItsTable: the columns of a wide window reach its edge
// rather than leaving a band of empty rows after the last one, and the name
// column does not take all of the room the fixed columns leave: a name of twenty
// characters in a column of six hundred reads as a hole between the columns.
func TestAWideWindowFillsItsTable(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	budget := s.columnBudget()
	columns := s.columns()
	if budget <= 0 || len(columns) < 3 {
		t.Fatalf("the window shows %d columns in a budget of %d", len(columns), budget)
	}
	var total float32
	for _, column := range columns {
		t.Logf("%-12s %6.1f", column.ID, column.Width)
		total += column.Width
		if column.ID == model.KeyName && column.Width > 420 {
			t.Errorf("the name column is %.0f DIPs wide: want the other columns to take the room too", column.Width)
		}
	}
	if left := float32(budget) - total; left > 8 {
		t.Errorf("the columns take %.0f of the %d DIPs the table has: %.0f left empty", total, budget, left)
	}
	if left := float32(budget) - total; left < -8 {
		t.Errorf("the columns take %.0f DIPs, more than the %d the table has", total, budget)
	}
}

// TestASpreadTableKeepsItsOrderAndReason: spreading widths for the room a window
// has never reorders the columns, and a split pane still drops the ones that do
// not fit rather than narrowing every one.
func TestASpreadTableKeepsItsOrderAndReason(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	wide := ids(s.columns())
	if len(wide) == 0 || wide[0] != model.KeyNamespace {
		t.Fatalf("the wide window shows %v: want the namespace column first", wide)
	}
	for i, id := range wide {
		if id != model.KeyName {
			continue
		}
		if i != 1 {
			t.Errorf("the name column is at %d, not after the namespace: %v", i, wide)
		}
	}

	tt.SetSize(900, 900)
	tt.Frame()
	narrow := ids(s.columns())
	if len(narrow) >= len(wide) {
		t.Fatalf("a narrow window shows %v, the wide one %v: want fewer", narrow, wide)
	}
}
