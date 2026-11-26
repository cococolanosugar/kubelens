package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTheInactivePaneShowsTheClusterPage: the cluster's own metrics page reads
// the whole cluster, so the same numbers serve both panes and the pane the
// window does not act on draws it rather than a hint.
func TestTheInactivePaneShowsTheClusterPage(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	s.switchPane(1)
	s.openView(kindClusterMetrics, allNamespaces)
	if got := s.kind; got != kindClusterMetrics {
		t.Fatalf("the right pane shows %q, want the cluster page", got)
	}
	s.switchPane(0)
	tt.Frame()
	if got := s.panes[1].activeKind(); got != kindClusterMetrics {
		t.Fatalf("the right pane holds %q, want the cluster page", got)
	}
	if s.paneReadsElsewhere(1) {
		t.Fatal("the cluster page is the whole cluster's, so the other pane can show it")
	}
	if _, ok := tt.Find("Take this pane"); ok {
		t.Fatalf("the pane hints at taking the window over a page it can draw: %q", tt.Texts())
	}
}

// TestHelmOfAnotherNamespaceSaysWhyItWaits: a Helm table is the releases of one
// namespace, read for the pane the window acts on. The other pane says so and
// says how to read them rather than showing an empty table.
func TestHelmOfAnotherNamespaceSaysWhyItWaits(t *testing.T) {
	s, _ := helmState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.openView(kindHelm, allNamespaces)
	waitHelmListed(t, s)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	s.switchPane(1)
	s.nsValue, s.nsApplied = "zadig", "zadig"
	s.switchPane(0)
	tt.Frame()
	if !s.paneReadsElsewhere(1) {
		t.Fatal("the right pane watches another namespace than the releases read")
	}
	if !tt.HasText("Helm releases are read for the pane the window acts on, and this one watches another namespace.") {
		t.Fatalf("the pane does not say why the table is empty: %q", tt.Texts())
	}
}

// activeKind is the kind the pane's tab shows, for the tests that ask which
// page a pane holds.
func (p paneState) activeKind() string {
	if len(p.views) == 0 || p.tabIdx < 0 || p.tabIdx >= len(p.views) {
		return ""
	}
	return p.views[p.tabIdx].kind
}
