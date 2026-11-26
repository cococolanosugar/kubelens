package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// TestSplitOpensASecondPaneAndKeepsThemSeparate splits the window, shows both
// panes, and keeps the filter of one out of the other.
func TestSplitOpensASecondPaneAndKeepsThemSeparate(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()

	s.toggleSplit()
	tt.Frame()
	if !s.split {
		t.Fatal("the window is not split")
	}
	if len(s.panes[1].views) != 1 {
		t.Fatalf("the second pane holds %d tabs, want 1", len(s.panes[1].views))
	}
	if got := s.panes[1].views[0].kind; got != s.kind {
		t.Fatalf("the second pane shows %q, want the kind the window shows %q", got, s.kind)
	}
	// Both tab strips are drawn, so a tab's label is on the screen twice.
	if n := countText(tt.Texts(), s.tabLabel(s.viewState)); n < 2 {
		t.Fatalf("the tab label is drawn %d times, want both panes: %q", n, tt.Texts())
	}
	// The left pane keeps its filter; the right one's filter is its own.
	s.query = "coredns"
	s.switchPane(1)
	s.query = "api-7d9f2c"
	tt.Frame()
	if left := s.panes[0].views[0].query; left != "coredns" {
		t.Fatalf("the left tab filters on %q, want coredns", left)
	}
	if right := s.panes[1].views[0].query; right != "api-7d9f2c" {
		t.Fatalf("the right tab filters on %q, want api-7d9f2c", right)
	}
}

// TestClosingTheSplitKeepsEveryTab puts both panes back into one without
// losing a tab, and without keeping the second pane's copy of a tab the first
// one already shows.
func TestClosingTheSplitKeepsEveryTab(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.openView("Services", allNamespaces)
	s.toggleSplit()
	tt.Frame()
	// The right pane opens a kind the left one does not show.
	s.switchPane(1)
	s.openView("Deployments", allNamespaces)
	tt.Frame()
	if len(s.views) != 2 {
		t.Fatalf("the right pane holds %d tabs, want 2", len(s.views))
	}
	s.closeSplit()
	tt.Frame()
	if s.split {
		t.Fatal("the window is still split")
	}
	if len(s.views) != 3 {
		t.Fatalf("after the split closes the window holds %d tabs, want 3", len(s.views))
	}
	kinds := map[string]int{}
	for _, v := range s.views {
		kinds[v.kind]++
	}
	if kinds["Pods"] != 1 || kinds["Services"] != 1 || kinds["Deployments"] != 1 {
		t.Fatalf("the tabs are %v, want one each of Pods, Services and Deployments", kinds)
	}
	if s.settings().SplitPct <= 0 {
		t.Fatal("the split's share was not kept in the settings")
	}
}

// TestShortcutsActOnTheActivePane closes a tab of the pane the window acts on,
// and leaves the other pane's tabs alone.
func TestShortcutsActOnTheActivePane(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.openView("Services", allNamespaces)
	s.toggleSplit()
	tt.Frame()
	// The right pane takes a second tab, so there is one to close.
	s.switchPane(1)
	s.openView("Deployments", allNamespaces)
	tt.Frame()
	if len(s.views) != 2 {
		t.Fatalf("the right pane holds %d tabs", len(s.views))
	}
	tt.Key(ui.Ctrl, ui.KeyW)
	tt.Frame()
	if len(s.views) != 1 {
		t.Fatalf("Ctrl+W left the right pane with %d tabs, want 1", len(s.views))
	}
	s.switchPane(0)
	if len(s.panes[0].views) != 2 {
		t.Fatalf("the left pane holds %d tabs, want 2", len(s.panes[0].views))
	}
}

// TestThePaneTakesTheKeyboardWhenItsTableIsPressed presses a row of the pane
// the window does not act on, and checks the next frame acts on that pane.
func TestThePaneTakesTheKeyboardWhenItsTableIsPressed(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	// Both panes draw the same rows: the row found is the left pane's, and the
	// right pane's is the same row one pane over.
	row, ok := tt.Find("api-7d9f2c-2kx")
	if !ok {
		t.Fatalf("the row is not on the screen: %q", tt.Texts())
	}
	tt.ClickAt(row.X+row.W/2+600, row.Y+row.H/2)
	tt.Frame()
	tt.Frame()
	if s.paneActive != 1 {
		t.Fatalf("the window acts on pane %d, want the right one", s.paneActive)
	}
	if got := s.panes[1].views[0].rowIdx; got != 0 {
		t.Fatalf("the right pane chose row %d, want 0", got)
	}
	if got := s.panes[0].views[0].rowIdx; got != -1 {
		t.Fatalf("the left pane chose row %d, want none", got)
	}
}

// TestSplitIsKeptBetweenRuns checks the settings carry whether the window was
// split and where the divider was left.
func TestSplitIsKeptBetweenRuns(t *testing.T) {
	s, _ := testState(t)
	s.toggleSplit()
	s.splitPct = 62
	s.saveSplit()
	cfg := s.settings()
	if !cfg.Split || cfg.SplitPct != 62 {
		t.Fatalf("the settings say split %v at %v%%, want true at 62%%", cfg.Split, cfg.SplitPct)
	}
}

// TestSplitPanesReadTheirOwnKind gives the two panes different kinds: each one
// reads its own watch, and neither empties the other.
func TestSplitPanesReadTheirOwnKind(t *testing.T) {
	s, d := testState(t)
	src := d.last()
	src.byKind = map[string][]model.Row{
		"Deployments": {
			model.NewRow(kube.DeploymentsSchema, "default", "web", "Available", time.Now(),
				"1h", "2/2", "2", "2", "nginx:1.27"),
		},
	}
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	s.switchPane(1)
	s.setKind("Deployments")
	src.sent = false
	tt.Frame()
	tt.Frame()

	right := s.panes[1].views[0]
	if right.kind != "Deployments" {
		t.Fatalf("the right pane shows %q, want Deployments", right.kind)
	}
	if len(right.rows) != 1 {
		t.Fatalf("the right pane holds %d deployments, want 1", len(right.rows))
	}
	left := s.panes[0].views[0]
	if len(left.rows) != 3 {
		t.Fatalf("the left pane holds %d pods, want the 3 it had", len(left.rows))
	}
	// The window asked the pool to keep the pane it does not act on watched: the
	// left pane's pods stay live while the right one shows deployments.
	found := false
	for _, warm := range src.warmed {
		if strings.HasPrefix(warm, "Pods/") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the pool was never asked to warm the left pane's kind: %v", src.warmed)
	}
	if !tt.HasText("web") || !tt.HasText("api-7d9f2c-2kx") {
		t.Fatalf("both panes' rows are on the screen: %q", tt.Texts())
	}
}

// countText counts the times want is one of texts.
func countText(texts []string, want string) int {
	n := 0
	for _, text := range texts {
		if text == want {
			n++
		}
	}
	return n
}
