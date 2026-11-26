package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// openKinds opens one tab per kind, as the catalog does, and returns the state.
func openKinds(t *testing.T, kinds ...string) *State {
	t.Helper()
	s, _ := testState(t)
	for _, kind := range kinds {
		s.openView(kind, allNamespaces)
	}
	return s
}

func TestCatalogClickOpensOneTabPerKind(t *testing.T) {
	s, d := testState(t)
	expandCatalog(s)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.Click("Deployments"); err != nil {
		t.Fatal(err)
	}
	if len(s.views) != 2 {
		t.Fatalf("%d tabs after clicking Deployments, want the pods tab and a new one", len(s.views))
	}
	if s.kind != kube.KindDeployments || s.tabIdx != 1 {
		t.Fatalf("showing %q in tab %d, want Deployments in the new tab", s.kind, s.tabIdx)
	}
	if src := d.last(); src == nil || src.kind != kube.KindDeployments {
		t.Fatalf("source watches %v, want deployments", src)
	}

	// The pods tab is still there, under its own name.
	if !tt.HasText("Pods · all namespaces") {
		t.Errorf("the tab strip has no pods tab; texts %q", tt.Texts())
	}
	// Clicking its kind again comes back to it instead of opening a third.
	if err := tt.Click("Pods"); err != nil {
		t.Fatal(err)
	}
	if len(s.views) != 2 || s.tabIdx != 0 || s.kind != kube.KindPods {
		t.Fatalf("%d tabs, tab %d showing %q after clicking pods, want tab 0 showing Pods",
			len(s.views), s.tabIdx, s.kind)
	}
	if src := d.last(); src == nil || src.kind != kube.KindPods {
		t.Fatalf("source watches %v, want pods again", src)
	}
}

func TestTheSameKindInTwoNamespacesIsTwoTabs(t *testing.T) {
	s, d := testState(t)
	s.openView(kube.KindPods, "default")
	if len(s.views) != 2 {
		t.Fatalf("%d tabs, want two pods tabs", len(s.views))
	}
	if src := d.last(); src == nil || src.ns != "default" {
		t.Fatalf("the second tab watches %v, want the default namespace", src)
	}

	// Opening the same kind and namespace again finds the tab that has it.
	s.openView(kube.KindPods, "default")
	if len(s.views) != 2 {
		t.Errorf("%d tabs after opening default again, want still two", len(s.views))
	}
}

func TestClosingATabKeepsTheOthers(t *testing.T) {
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	if len(s.views) != 3 {
		t.Fatalf("%d tabs, want three", len(s.views))
	}
	s.selectView(0)
	if s.tabIdx != 0 {
		t.Fatalf("showing tab %d, want the pods tab", s.tabIdx)
	}

	// Closing a tab before the shown one keeps the same tab shown, at its new
	// index.
	s.closeView(0)
	if len(s.views) != 2 || s.tabIdx != 0 || s.kind != kube.KindDeployments {
		t.Fatalf("%d tabs, tab %d showing %q after closing the first, want Deployments at 0",
			len(s.views), s.tabIdx, s.kind)
	}
}

func TestClosingTheShownTabShowsItsNeighbour(t *testing.T) {
	s := openKinds(t, kube.KindDeployments)
	// Three tabs: Pods, Deployments, Services; show the middle one.
	s.openView(kube.KindServices, allNamespaces)
	s.selectView(1)
	s.closeView(1)

	if len(s.views) != 2 {
		t.Fatalf("%d tabs after closing one, want two", len(s.views))
	}
	if s.tabIdx != 1 || s.kind != kube.KindServices {
		t.Errorf("tab %d showing %q after closing the shown one, want the tab that took its place",
			s.tabIdx, s.kind)
	}
}

func TestTheWindowKeepsOneTab(t *testing.T) {
	s, _ := testState(t)
	s.closeView(0)

	if len(s.views) != 1 {
		t.Fatalf("%d tabs after closing the only one, want it kept", len(s.views))
	}
	if s.status != "the window keeps one tab" {
		t.Errorf("status %q after closing the only tab", s.status)
	}
}

func TestTabsKeepTheirOwnFilterAndSort(t *testing.T) {
	s, _ := testState(t)
	s.query = "coredns"
	s.sortOrder = ui.SortOrder{Column: model.KeyName, Descending: true}
	s.flush()

	s.openView(kube.KindDeployments, allNamespaces)
	if s.query != "" || s.sortOrder.Column != model.KeyName || s.sortOrder.Descending {
		t.Errorf("the new tab starts with query %q and sort %+v, want none", s.query, s.sortOrder)
	}

	s.selectView(0)
	if s.query != "coredns" || !s.sortOrder.Descending {
		t.Errorf("the pods tab came back with query %q and sort %+v, want its own", s.query, s.sortOrder)
	}
	if len(s.shown) != 1 || s.shown[0].Name != "coredns-5c8f" {
		t.Errorf("the pods tab shows %v, want what its filter left", s.shown)
	}
}

func TestDetailsBelongToTheirTab(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	openFirstDetail(t, s, tt)
	name := s.detail.Name

	s.openView(kube.KindDeployments, allNamespaces)
	if s.detailOpen || s.detail != nil {
		t.Errorf("the new tab opened with %q in its panel, want none", name)
	}

	s.selectView(0)
	if !s.detailOpen || s.detail == nil || s.detail.Name != name {
		t.Errorf("the pods tab came back with its panel closed, want %q", name)
	}
}

func TestATabWaitsForAChangeItStarted(t *testing.T) {
	s := openKinds(t, kube.KindDeployments)
	s.selectView(0)
	s.creating = true
	s.selectView(1)

	if s.tabIdx != 0 || s.kind != kube.KindPods {
		t.Errorf("switched to tab %d showing %q while a change was open, want to stay",
			s.tabIdx, s.kind)
	}
	if s.status != "finish the change this tab shows first" {
		t.Errorf("status %q while a change was open", s.status)
	}
}
