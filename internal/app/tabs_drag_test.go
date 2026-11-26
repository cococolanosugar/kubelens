package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// TestDraggingATabMovesItInTheStrip drags the last tab over the first: the strip
// keeps the order the drop asked for, and the tab shown stays shown.
func TestDraggingATabMovesItInTheStrip(t *testing.T) {
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	if len(s.views) != 3 {
		t.Fatalf("%d tabs, want three", len(s.views))
	}
	tt := ui.NewTester(s.View, 1440, 900)
	services, ok := tt.Find("Services · all namespaces")
	if !ok {
		t.Fatalf("no services tab; texts %q", tt.Texts())
	}
	pods, ok := tt.Find("Pods · all namespaces")
	if !ok {
		t.Fatalf("no pods tab; texts %q", tt.Texts())
	}
	dragPointer(tt, services.X+services.W/2, services.Y+services.H/2, pods.X+2, pods.Y+pods.H/2)

	if len(s.views) != 3 {
		t.Fatalf("%d tabs after the drag, want still three", len(s.views))
	}
	if s.views[0].kind != kube.KindServices {
		t.Fatalf("first tab %q, want Services moved there", s.views[0].kind)
	}
	// The tab that was shown is the one the drag moved: it stays shown, at its
	// new index, so the table keeps showing what it showed.
	if s.views[s.tabIdx] != s.viewState || s.kind != kube.KindServices {
		t.Fatalf("showing tab %d %q, want the services tab it was", s.tabIdx, s.kind)
	}
	if !strings.Contains(s.status, "moved") {
		t.Errorf("status %q, want the move named", s.status)
	}
}

// TestCtrlDigitsFollowTheStripOrder proves the shortcuts read the strip's order:
// after a move, Ctrl+1 goes to the tab that is first now.
func TestCtrlDigitsFollowTheStripOrder(t *testing.T) {
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	s.moveTab(2, 0)
	if got := []string{s.views[0].kind, s.views[1].kind, s.views[2].kind}; got[0] != kube.KindServices || got[1] != kube.KindPods || got[2] != kube.KindDeployments {
		t.Fatalf("strip %q after the move", got)
	}
	s.selectView(0)
	if s.kind != kube.KindServices {
		t.Errorf("the first tab shows %q, want Services", s.kind)
	}
	s.selectView(1)
	if s.kind != kube.KindPods {
		t.Errorf("the second tab shows %q, want Pods", s.kind)
	}
}

// TestMiddleClickClosesATab closes a tab the way a browser's strip does.
func TestMiddleClickClosesATab(t *testing.T) {
	s := openKinds(t, kube.KindDeployments)
	if len(s.views) != 2 {
		t.Fatalf("%d tabs, want two", len(s.views))
	}
	tt := ui.NewTester(s.View, 1440, 900)
	pods, ok := tt.Find("Pods · all namespaces")
	if !ok {
		t.Fatalf("no pods tab; texts %q", tt.Texts())
	}
	x, y := pods.X+pods.W/2, pods.Y+pods.H/2
	tt.PressButton(2, x, y)
	tt.Frame()
	tt.ReleaseButton(2, x, y)
	if len(s.views) != 1 {
		t.Fatalf("%d tabs after the middle click, want one", len(s.views))
	}
	if s.kind != kube.KindDeployments {
		t.Errorf("the tab left shows %q, want Deployments", s.kind)
	}
}

// TestMiddleClickKeepsTheLastTab says why a window with one tab keeps it.
func TestMiddleClickKeepsTheLastTab(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	pods, ok := tt.Find("Pods · all namespaces")
	if !ok {
		t.Fatalf("no pods tab; texts %q", tt.Texts())
	}
	x, y := pods.X+pods.W/2, pods.Y+pods.H/2
	tt.PressButton(2, x, y)
	tt.Frame()
	tt.ReleaseButton(2, x, y)
	if len(s.views) != 1 {
		t.Fatalf("%d tabs, want the one tab kept", len(s.views))
	}
	if !strings.Contains(s.status, "keeps one tab") {
		t.Errorf("status %q, want it to say the window keeps one tab", s.status)
	}
}
