package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// paneDropX is where a tab let go over the other pane's strip lands: the left
// pane of a window 1440 DIPs wide starts at the sidebar and takes half of what
// is left, and its strip starts where the left one does.
func paneDropX(leftTab ui.Rect, window float32) float32 {
	room := window - sidebarWidth - 2 // the sidebar's divider and the split's
	return leftTab.X - (sidebarWidth + 1) + room/2 + room/4
}

// TestATabDraggedToTheOtherPaneMovesThere drags the Services tab out of the
// left pane's strip and lets it go on the right pane's: the tab lives in the
// right pane now, and the left keeps the tab it had.
func TestATabDraggedToTheOtherPaneMovesThere(t *testing.T) {
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	if len(s.views) != 3 {
		t.Fatalf("%d tabs, want three", len(s.views))
	}
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	// The right pane starts on the same kind as the left: give it another one.
	s.switchPane(1)
	s.setKind(kube.KindDeployments)
	tt.Frame()
	s.switchPane(0)
	tt.Frame()
	before := len(s.panes[1].views)

	services, ok := tt.Find("Services · all namespaces")
	if !ok {
		t.Fatalf("no services tab; texts %q", tt.Texts())
	}
	dragPointer(tt, services.X+services.W/2, services.Y+services.H/2,
		paneDropX(services, 1440), services.Y+services.H/2)
	tt.Frame()

	if !s.split {
		t.Fatal("the window is not split")
	}
	if len(s.views) != 2 || s.views[0].kind != kube.KindPods || s.views[1].kind != kube.KindDeployments {
		t.Fatalf("the left pane holds %v, want Pods and Deployments", kindsOf(s.views))
	}
	if got := len(s.panes[1].views); got != before+1 {
		t.Fatalf("the right pane holds %d tabs, want %d", got, before+1)
	}
	found := false
	for _, v := range s.panes[1].views {
		if v.kind == kube.KindServices {
			found = true
		}
	}
	if !found {
		t.Fatalf("the services tab is not in the right pane: %v", kindsOf(s.panes[1].views))
	}
	if !strings.Contains(s.status, "moved") {
		t.Errorf("status %q, want the move named", s.status)
	}
}

// TestATabDraggedWhereItIsAlreadyShownMergesIntoIt: a tab dragged to a pane
// that already shows the same resource merges into that tab rather than leaving
// two tabs of one resource side by side.
func TestATabDraggedWhereItIsAlreadyShownMergesIntoIt(t *testing.T) {
	s, d := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	pods, ok := tt.Find("Pods · all namespaces")
	if !ok {
		t.Fatalf("no pods tab: %q", tt.Texts())
	}
	dragPointer(tt, pods.X+pods.W/2, pods.Y+pods.H/2,
		paneDropX(pods, 1440), pods.Y+pods.H/2)
	tt.Frame()

	if s.split {
		t.Fatal("the window is still split with an empty pane")
	}
	if len(s.views) != 1 || s.views[0].kind != kube.KindPods {
		t.Fatalf("the window holds %v, want the one pods tab", kindsOf(s.views))
	}
	if !strings.Contains(s.status, "already shows") {
		t.Errorf("status %q, want it to say the pane already shows it", s.status)
	}
	if src := d.last(); src == nil || src.kind != kube.KindPods || src.ns != "" {
		t.Fatalf("the window watches %q in %q, want pods in every namespace", src.kind, src.ns)
	}
}

// TestMovingTheLastTabOfAPaneUnspillsTheWindow: a pane with no tab left has
// nothing to show, so the window stops splitting and keeps the tabs, the moved
// one among them.
func TestMovingTheLastTabOfAPaneUnspillsTheWindow(t *testing.T) {
	s := openKinds(t, kube.KindDeployments)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	s.switchPane(1)
	s.setKind(kube.KindDeployments)
	tt.Frame()
	s.switchPane(0)
	// The left pane keeps the pods alone, so moving them empties it.
	s.closeView(1)
	tt.Frame()
	if len(s.views) != 1 || s.views[0].kind != kube.KindPods {
		t.Fatalf("the left pane holds %v, want pods alone", kindsOf(s.views))
	}
	pods, ok := tt.Find("Pods · all namespaces")
	if !ok {
		t.Fatalf("no pods tab: %q", tt.Texts())
	}
	dragPointer(tt, pods.X+pods.W/2, pods.Y+pods.H/2,
		paneDropX(pods, 1440), pods.Y+pods.H/2)
	tt.Frame()

	if s.split {
		t.Fatal("the window is still split with an empty pane")
	}
	if len(s.views) != 2 {
		t.Fatalf("the window holds %d tabs, want the deployments and the moved pods", len(s.views))
	}
	kinds := kindsOf(s.views)
	if !strings.Contains(kinds, kube.KindPods) || !strings.Contains(kinds, kube.KindDeployments) {
		t.Fatalf("the tabs are %v, want pods and deployments", kinds)
	}
}

// kindsOf names the kinds of a strip, for a message.
func kindsOf(views []*viewState) string {
	names := make([]string, 0, len(views))
	for _, v := range views {
		names = append(names, v.kind)
	}
	return strings.Join(names, ", ")
}
