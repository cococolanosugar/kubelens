package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// The context menus, as a person opens them: a right click on a row, the menu
// key on the chosen row, a right click on a tab, a kind and the table itself.
// Each test walks the menu the way the window shows it, then checks that what
// the item said it would do happened between frames.

// TestRightClickAsksTheRowsMenu checks that a pod's row offers what a pod can
// do, and that the object is the row clicked, not whatever was chosen before.
func TestRightClickAsksTheRowsMenu(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.RightClick("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, want := range []string{"Open", "Edit YAML…", "Logs", "Terminal", "Port forward…", "Copy", "Delete…"} {
		if !slices.Contains(menu, want) {
			t.Errorf("the pod's menu has no %q: %v", want, menu)
		}
	}
	if slices.Contains(menu, "Scale…") || slices.Contains(menu, "Restart…") {
		t.Errorf("a pod's menu offers a workload's changes: %v", menu)
	}
	// Right-clicking a row that was not chosen must not act on the old choice.
	if got := s.actingRow(t); got != "api-7d9f2c-2kx" {
		t.Errorf("the menu acts on %q, want the row clicked", got)
	}
}

// TestRowMenuCopiesTheName checks the Copy submenu writes the row's name to the
// clipboard, without reading the object again.
func TestRowMenuCopiesTheName(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.RightClick("coredns-5c8f"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Copy", "Name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "coredns-5c8f" {
		t.Errorf("clipboard %q, want the row's name", got)
	}
	if !slices.Contains([]string{s.status}, "copied coredns-5c8f") {
		t.Errorf("status %q, want it to say what was copied", s.status)
	}
}

// TestRowMenuDeletesTheRowClicked walks Delete from the menu of a row that was
// not chosen before: the dialog must name that row.
func TestRowMenuDeletesTheRowClicked(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.RightClick("api-7d9f2c-9xq"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Delete…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.confirm != confirmDelete || !s.modalOpen {
		t.Fatalf("dialog %v open %v, want a delete question", s.confirm, s.modalOpen)
	}
	if s.target.Name != "api-7d9f2c-9xq" {
		t.Errorf("the dialog names %q, want the row the menu opened on", s.target.Name)
	}
	named := false
	for _, text := range tt.Texts() {
		if strings.Contains(text, "Delete") && strings.Contains(text, "api-7d9f2c-9xq?") {
			named = true
		}
	}
	if !named {
		t.Errorf("the dialog does not name the pod; texts %q", tt.Texts())
	}
}

// TestWorkloadRowMenuOffersScaleAndRestart checks the menu follows the kind: a
// deployment scales and rolls, and has no logs.
func TestWorkloadRowMenuOffersScaleAndRestart(t *testing.T) {
	s, d := testState(t)
	s.setKind(kube.KindDeployments)
	// The fake cluster answers a deployment's rows, which the kind's columns
	// read: a workload has no logs and no terminal, and does scale and roll.
	src := d.last()
	src.rows = []model.Row{{
		Namespace: "default", Name: "web",
		Status:  "Available",
		Created: time.Now().Add(-48 * time.Hour),
		Values: map[string]string{
			model.KeyName: "web", model.KeyNamespace: "default", model.KeyStatus: "Available",
			model.KeyReadyReplicas: "1/1", model.KeyAge: "2d",
		},
	}}
	src.sent = false
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.RightClick("web"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, want := range []string{"Open", "Edit YAML…", "Scale…", "Restart…", "Delete…"} {
		if !slices.Contains(menu, want) {
			t.Errorf("the deployment's menu has no %q: %v", want, menu)
		}
	}
	for _, unwanted := range []string{"Logs", "Terminal", "Port forward…"} {
		if slices.Contains(menu, unwanted) {
			t.Errorf("a deployment's menu offers %q: %v", unwanted, menu)
		}
	}
}

// TestMenuKeyAsksTheChosenRowsMenu is the keyboard path: the menu key on the
// focused table opens the menu of the row it chose.
func TestMenuKeyAsksTheChosenRowsMenu(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.Click("api-7d9f2c-9xq"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	chosen := s.rowIdx
	if chosen < 0 {
		t.Fatal("the click chose no row")
	}
	tt.Key(0, ui.KeyContextMenu)
	menu := tt.Menu()
	if len(menu) == 0 {
		t.Fatalf("the menu key opened nothing; status %q", s.status)
	}
	if !slices.Contains(menu, "Delete…") {
		t.Errorf("the menu key opened %v, want the chosen row's menu", menu)
	}
	if s.rowIdx != chosen {
		t.Errorf("the menu key moved the choice from %d to %d", chosen, s.rowIdx)
	}
}

// TestTabMenuClosesTheOtherTabs checks a tab's menu: closing the others keeps
// the one it was opened on, and the window never loses its last tab.
func TestTabMenuClosesTheOtherTabs(t *testing.T) {
	s, _ := testState(t)
	s.openView(kube.KindDeployments, allNamespaces)
	s.openView(kube.KindServices, allNamespaces)
	tt := ui.NewTester(s.View, 1440, 900)
	if len(s.views) < 3 {
		t.Fatalf("%d tabs, want three", len(s.views))
	}

	if err := tt.RightClick(tabLabelOf(s, 1)); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	if !slices.Contains(menu, "Close") || !slices.Contains(menu, "Close the others") {
		t.Fatalf("the tab's menu is %v", menu)
	}
	if err := tt.ChooseMenuItem("Close the others"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(s.views) != 1 {
		t.Fatalf("%d tabs left, want one", len(s.views))
	}
	if s.views[0].kind != kube.KindDeployments {
		t.Errorf("the tab left shows %q, want the one the menu was opened on", s.views[0].kind)
	}
}

// TestCatalogMenuPinsAKind checks the sidebar's menu: a kind can be opened and
// pinned to the hotbar from the catalog.
func TestCatalogMenuPinsAKind(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.RightClick("Deployments"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Pin to the hotbar"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pins := s.currentPins()
	if !slices.Contains(pins, Pin{Kind: kube.KindDeployments}) {
		t.Errorf("hotbar %v, want a pinned Deployments", pins)
	}
}

// TestTableMenuOffersSettings checks the table's own menu: the area past its
// rows is where the window's settings are reached from the table.
func TestTableMenuOffersSettings(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	last, ok := tt.Find("coredns-5c8f")
	if !ok {
		t.Fatalf("no row to measure the table from; texts %q", tt.Texts())
	}
	// Some rows below the last one, which is the table's own area.
	tt.RightClickAt(last.X+30, last.Y+last.H*9)
	menu := tt.Menu()
	if len(menu) == 0 {
		t.Fatalf("the table's own area opened nothing; status %q", s.status)
	}
	for _, want := range []string{"Refresh", "Create…", "Columns", "Namespace", "Settings…"} {
		if !slices.Contains(menu, want) {
			t.Errorf("the table's menu has no %q: %v", want, menu)
		}
	}
	if err := tt.ChooseMenuItem("Settings…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.settingsOpen {
		t.Error("Settings… did not open the settings page")
	}
}

// tabLabelOf names a tab as the strip shows it.
func tabLabelOf(s *State, i int) string { return s.tabLabel(s.views[i]) }

// actingRow names the row the window would act on, for a menu that must act on
// the row clicked rather than the one already chosen.
func (s *State) actingRow(t *testing.T) string {
	t.Helper()
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		t.Fatalf("no row acts: %d of %d", s.rowIdx, len(s.shown))
	}
	return s.shown[s.rowIdx].Name
}
