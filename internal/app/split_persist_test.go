package app

import (
	"testing"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/store"
)

// TestTheSettingsSayWhatEachPaneShows: a window left split hands the store the
// kind and namespace of both panes, left first.
func TestTheSettingsSayWhatEachPaneShows(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	if s.kind != kube.KindPods {
		t.Fatalf("the window opens on %q, want Pods", s.kind)
	}
	s.toggleSplit()
	s.switchPane(1)
	s.setKind(kube.KindServices)
	s.nsValue, s.nsApplied = "zadig", "zadig"
	s.persist()

	last := (*kept)[len(*kept)-1]
	if !last.Split {
		t.Fatal("the settings do not say the window is split")
	}
	if len(last.Panes) != 2 {
		t.Fatalf("the settings hold %d panes, want two", len(last.Panes))
	}
	if last.Panes[0] != (store.Pane{Kind: kube.KindPods}) {
		t.Errorf("the left pane is %+v, want pods in every namespace", last.Panes[0])
	}
	if last.Panes[1] != (store.Pane{Kind: kube.KindServices, Namespace: "zadig"}) {
		t.Errorf("the right pane is %+v, want services in zadig", last.Panes[1])
	}
}

// TestTheSplitReopensOnWhatEachPaneShowed: the next run opens the two panes on
// the kinds and namespaces the file names.
func TestTheSplitReopensOnWhatEachPaneShowed(t *testing.T) {
	next := settingsState(t)
	next.useSettings(store.Config{
		Version:  store.Version,
		Split:    true,
		SplitPct: 58,
		Panes: []store.Pane{
			{Kind: kube.KindPods},
			{Kind: kube.KindServices, Namespace: "zadig"},
		},
	})
	if !next.split {
		t.Fatal("the window is not split after reading the file")
	}
	if next.kind != kube.KindPods {
		t.Errorf("the left pane shows %q, want Pods", next.kind)
	}
	if got := next.nsValue; got != allNamespaces {
		t.Errorf("the left pane filters on %q, want every namespace", got)
	}
	if len(next.panes[1].views) != 1 {
		t.Fatalf("the right pane holds %d tabs, want one", len(next.panes[1].views))
	}
	right := next.panes[1].views[0]
	if right.kind != kube.KindServices || watchedNamespace(right.nsValue) != "zadig" {
		t.Errorf("the right pane shows %q in %q, want services in zadig", right.kind, right.nsValue)
	}
}

// TestASplitWithoutPaneSettingsOpensOnTheWindowsKind: a file written by a build
// that did not keep what each pane showed still reopens the split, with both
// panes on the window's kind.
func TestASplitWithoutPaneSettingsOpensOnTheWindowsKind(t *testing.T) {
	next := settingsState(t)
	next.useSettings(store.Config{Version: store.Version, Split: true, SplitPct: 50})
	if !next.split {
		t.Fatal("the window is not split after reading the file")
	}
	if len(next.panes[1].views) != 1 || next.panes[1].views[0].kind != next.kind {
		t.Fatalf("the right pane shows %v, want the window's kind", kindsOf(next.panes[1].views))
	}
}

// TestAPaneOfAKindThisBuildLacksFallsBack: a settings file that names a kind a
// later build dropped opens that pane on the window's kind instead of nothing.
func TestAPaneOfAKindThisBuildLacksFallsBack(t *testing.T) {
	next := settingsState(t)
	next.useSettings(store.Config{
		Version: store.Version,
		Split:   true,
		Panes: []store.Pane{
			{Kind: kube.KindPods},
			{Kind: "Charts of another build"},
		},
	})
	if len(next.panes[1].views) != 1 {
		t.Fatalf("the right pane holds %d tabs, want one", len(next.panes[1].views))
	}
	if got := next.panes[1].views[0].kind; got != next.kind {
		t.Errorf("the right pane shows %q, want the window's kind %q", got, next.kind)
	}
}

// TestATabOfAnotherClusterLosesItsNamespaceInEitherPane: a namespace this
// cluster does not have is dropped for both panes' tabs, not only the one the
// window acts on.
func TestATabOfAnotherClusterLosesItsNamespaceInEitherPane(t *testing.T) {
	next := settingsState(t)
	next.useSettings(store.Config{
		Version: store.Version,
		Split:   true,
		Panes: []store.Pane{
			{Kind: kube.KindPods},
			{Kind: kube.KindServices, Namespace: "team-b"},
		},
	})
	next.nsOptions = []string{allNamespaces, "default"}
	if moved := next.dropForeignNamespaces(); moved != 1 {
		t.Fatalf("%d tabs moved, want the right pane's one", moved)
	}
	if got := next.panes[1].views[0].nsValue; got != allNamespaces {
		t.Errorf("the right pane filters on %q, want every namespace", got)
	}
}
