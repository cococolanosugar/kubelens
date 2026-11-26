package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// The rows chosen past the one current (docs/UI.md §4.2): a Ctrl-click adds a
// row, a Shift-click takes a range, and the batch actions act on all of them,
// asking first and reporting what the cluster said about each one.

func TestCtrlClickChoosesSeveralRows(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	if s.sel.Len() != 1 || s.rowIdx != 0 {
		t.Fatalf("a click chose %d rows at %d, want the first row alone", s.sel.Len(), s.rowIdx)
	}
	// One row chosen is a scan, not a batch: the bar stays away.
	if tt.HasText("chosen") {
		t.Errorf("the bar showed for one row; texts %q", tt.Texts())
	}
	if err := tt.ClickWith(ui.Ctrl, "api-7d9f2c-9xq"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.sel.Len() != 2 {
		t.Fatalf("a Ctrl-click chose %d rows, want two", s.sel.Len())
	}
	if !tt.HasText("2 chosen") {
		t.Errorf("the bar does not say how many are chosen; texts %q", tt.Texts())
	}
	// A plain click chooses one again, as every table does.
	if err := tt.Click("coredns-5c8f"); err != nil {
		t.Fatal(err)
	}
	if s.sel.Len() != 1 {
		t.Errorf("a plain click left %d chosen, want the row it clicked alone", s.sel.Len())
	}
}

func TestShiftClickChoosesTheRange(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ClickWith(ui.Shift, "coredns-5c8f"); err != nil {
		t.Fatal(err)
	}
	if s.sel.Len() != 3 {
		t.Fatalf("a Shift-click chose %d rows, want the three the table shows", s.sel.Len())
	}
}

func TestBatchDeleteNamesItsObjectsAndWantsTheWord(t *testing.T) {
	s, src := testActionState(t)
	s.chooseRowsForTest(0, 1)
	s.askDeleteChosen()
	if s.confirm != confirmDeleteMany || !s.modalOpen {
		t.Fatalf("the dialog is %v open %v, want a batch delete question", s.confirm, s.modalOpen)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Delete 2 pods?", `Type "delete" to confirm`, "api-7d9f2c-2kx", "api-7d9f2c-9xq", "cannot be undone"} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not say %q; texts %q", want, tt.Texts())
		}
	}

	// The name of one object is not the word a batch wants.
	s.typed = "api-7d9f2c-2kx"
	s.runBatchDelete()
	if s.actionErr == "" || len(src.callsDeleted()) != 0 {
		t.Errorf("a name typed as the word deleted something: error %q", s.actionErr)
	}
	if s.confirm != confirmDeleteMany {
		t.Error("the dialog closed on the wrong word")
	}

	s.typed = "delete"
	s.runBatchDelete()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	deleted := src.callsDeleted()
	if len(deleted) != 2 || deleted[0] != "default/api-7d9f2c-2kx" || deleted[1] != "default/api-7d9f2c-9xq" {
		t.Errorf("deleted %v, want the two chosen pods", deleted)
	}
	if !strings.Contains(s.status, "deleted 2 pods") {
		t.Errorf("the status says %q, want it to say what went", s.status)
	}
}

func TestABatchDeleteTheClusterRefusedSaysWhich(t *testing.T) {
	s, src := testActionState(t)
	s.chooseRowsForTest(0, 1)
	src.err = errors.New(`pods "api-7d9f2c-2kx" is forbidden: cannot delete`)
	s.askDeleteChosen()
	s.typed = "delete"
	s.runBatchDelete()
	waitActions(t, s, func() bool { return s.batchFinished })

	if s.confirm != confirmDeleteMany || !s.modalOpen {
		t.Error("the dialog closed although nothing was deleted")
	}
	if len(s.batchErrList) != 2 {
		t.Errorf("the dialog lists %d failures, want two", len(s.batchErrList))
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"2 of 2 failed", "forbidden", "Close"} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not say %q; texts %q", want, tt.Texts())
		}
	}
	// The choice is still what the person asked about: they can try again.
	if s.sel.Len() != 2 {
		t.Errorf("the choice holds %d rows after a refusal, want the two", s.sel.Len())
	}
}

func TestBatchCordonAsksOnceForEveryChosenNode(t *testing.T) {
	s, src := testActionState(t)
	s.kind = kube.KindNodes
	s.rows = []model.Row{
		model.NewRowOf("", "worker-1", "Ready", time.Now(), map[string]string{}),
		model.NewRowOf("", "worker-2", "Ready", time.Now(), map[string]string{}),
	}
	s.shown, s.rowsDirty = s.rows, false
	s.chooseRowsForTest(0, 1)

	s.askCordonChosen()
	if s.confirm != confirmCordonMany {
		t.Fatalf("the dialog is %v, want a batch cordon question", s.confirm)
	}
	if !s.target.Unschedulable {
		t.Error("nodes that take pods ask to cordon them")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Cordon 2 nodes?", "reversible", "worker-1", "worker-2"} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not say %q; texts %q", want, tt.Texts())
		}
	}

	s.runBatchCordon()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	calls := src.callsCordoned()
	if len(calls) != 2 || !calls[0].unschedulable || !calls[1].unschedulable {
		t.Errorf("asked %+v, want both nodes cordoned", calls)
	}
}

func TestBatchCordonOfCordonedNodesLetsPodsOnAgain(t *testing.T) {
	s, _ := testActionState(t)
	s.kind = kube.KindNodes
	s.rows = []model.Row{
		model.NewRowOf("", "worker-1", "Ready,SchedulingDisabled", time.Now(), map[string]string{}),
		model.NewRowOf("", "worker-2", "Ready,SchedulingDisabled", time.Now(), map[string]string{}),
	}
	s.shown, s.rowsDirty = s.rows, false
	s.chooseRowsForTest(0, 1)

	s.askCordonChosen()
	if s.target.Unschedulable {
		t.Error("cordoned nodes ask to uncordon them")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("Uncordon 2 nodes?") {
		t.Errorf("the dialog does not offer the way back; texts %q", tt.Texts())
	}
}

func TestAFilteredAwayRowLeavesTheChoice(t *testing.T) {
	s, _ := testActionState(t)
	s.chooseRowsForTest(0, 1)
	if s.sel.Len() != 2 {
		t.Fatalf("the choice holds %d rows", s.sel.Len())
	}
	// The filter takes one of them away: it is not something a batch could act
	// on any more.
	s.query = "api-7d9f2c-2kx"
	s.refresh()
	if s.sel.Len() != 1 {
		t.Errorf("the choice holds %d rows after the filter, want the one shown", s.sel.Len())
	}
}

func TestABatchThatFailsAfterItsDialogClosedSaysSo(t *testing.T) {
	s, src := testActionState(t)
	s.chooseRowsForTest(0, 1)
	src.err = errors.New("forbidden")
	s.askDeleteChosen()
	s.typed = "delete"
	s.runBatchDelete()
	// The dialog is closed while the run goes on: the status line is the only
	// place left to say what the cluster refused.
	s.closeDialog()
	waitActions(t, s, func() bool { return s.batchFinished })
	if s.confirm != confirmNone {
		t.Error("closing the dialog reopened it")
	}
	if !strings.Contains(s.status, "0 of 2 pods") || !strings.Contains(s.status, "2 failed") {
		t.Errorf("the status says %q, want it to count what the run did", s.status)
	}
}

// chooseRowsForTest chooses the rows at the given places of the table, as a
// person with Ctrl would.
func (s *State) chooseRowsForTest(rows ...int) {
	for _, row := range rows {
		if row >= 0 && row < len(s.shown) {
			s.sel.Add(s.shown[row].ID())
		}
	}
}
