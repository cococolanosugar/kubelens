package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestRealClusterMenus opens a real pod's menu on a cluster that is really
// there: the menu is built from the row the pointer is on, its items act on that
// row, and what they do reaches the cluster or the clipboard.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterMenus -v
func TestRealClusterMenus(t *testing.T) {
	realClusterSkip(t)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	if len(s.shown) == 0 {
		t.Skip("the cluster lists no pods to open a menu on")
	}

	tt := ui.NewTester(s.View, 1440, 900)

	// The row the pointer goes to: the first one the table draws, whose name
	// the window can find on screen.
	var row string
	for i := 0; i < len(s.shown) && i < 8 && row == ""; i++ {
		if _, ok := tt.Find(s.shown[i].Name); ok {
			row = s.shown[i].Name
		}
	}
	if row == "" {
		t.Fatalf("no row of %d is on screen", len(s.shown))
	}

	if err := tt.RightClick(row); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, want := range []string{"Open", "Edit YAML…", "Logs", "Terminal", "Port forward…", "Copy", "Delete…"} {
		if !slices.Contains(menu, want) {
			t.Errorf("the pod's menu has no %q: %v", want, menu)
		}
	}

	// The menu acts on the row it was opened on.
	if s.rowIdx < 0 || s.shown[s.rowIdx].Name != row {
		t.Errorf("the menu acts on %q, want %q", s.shown[s.rowIdx].Name, row)
	}

	// Copy reaches the clipboard with the real name.
	if err := tt.ChooseMenuItem("Copy", "Name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != row {
		t.Errorf("clipboard %q, want %q", got, row)
	}

	// Delete asks about that object before anything happens to the cluster.
	if err := tt.RightClick(row); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Delete…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.confirm != confirmDelete || !s.modalOpen {
		t.Fatalf("dialog %v open %v, want a delete question", s.confirm, s.modalOpen)
	}
	if s.target.Name != row {
		t.Errorf("the dialog names %q, want %q", s.target.Name, row)
	}
	if s.target.Namespace != s.shown[s.rowIdx].Namespace {
		t.Errorf("the dialog names namespace %q, want %q", s.target.Namespace, s.shown[s.rowIdx].Namespace)
	}
	// Nothing is deleted until the name is typed.
	if !tt.HasText(row) {
		t.Errorf("the dialog does not name the object; texts %q", tt.Texts())
	}
	s.closeDialog()
	// A frame after the dialog is gone: until one drew, the last layout still
	// has the modal taking the keys.
	tt.Frame()

	// The settings page names the real cluster, and asks it nothing.
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	if !s.settingsOpen {
		t.Fatal("Ctrl+, did not open the settings on the real window")
	}
	if !tt.HasText(s.active) {
		t.Errorf("the settings page does not name the context %q; texts %q", s.active, tt.Texts())
	}
	s.closeSettingsPage()
}
