package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

func TestCtrlTabWalksTheTabs(t *testing.T) {
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	tt := ui.NewTester(s.View, 1440, 900)
	if s.tabIdx != 2 {
		t.Fatalf("showing tab %d after opening three, want the last", s.tabIdx)
	}

	tt.Key(ui.Ctrl, ui.KeyTab)
	if s.tabIdx != 0 {
		t.Errorf("Ctrl+Tab from the last tab shows %d, want the first", s.tabIdx)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	if s.tabIdx != 2 {
		t.Errorf("Ctrl+Shift+Tab from the first tab shows %d, want the last", s.tabIdx)
	}
}

func TestCtrlDigitJumpsToATab(t *testing.T) {
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.Key2)
	if s.tabIdx != 1 {
		t.Errorf("Ctrl+2 shows tab %d, want the second", s.tabIdx)
	}
	tt.Key(ui.Ctrl, ui.Key9)
	if s.tabIdx != 1 {
		t.Errorf("Ctrl+9, with three tabs open, shows tab %d, want to stay", s.tabIdx)
	}
}

func TestCtrlWClosesTheTabShown(t *testing.T) {
	s := openKinds(t, kube.KindDeployments)
	tt := ui.NewTester(s.View, 1440, 900)
	s.selectView(0)

	tt.Key(ui.Ctrl, ui.KeyW)
	if len(s.views) != 1 {
		t.Fatalf("%d tabs after Ctrl+W, want one", len(s.views))
	}
	if s.kind != kube.KindDeployments {
		t.Errorf("showing %q after closing the pods tab, want the one that took its place", s.kind)
	}
}

func TestCtrlTSendsTheKeyboardToTheCatalog(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyT)
	if s.status != "choose a resource kind for a new tab" {
		t.Errorf("status %q after Ctrl+T", s.status)
	}
	// The catalog has the keyboard: the arrow keys move it, and the kind it
	// lands on opens in a tab.
	tt.Key(0, ui.KeyDown)
	if len(s.views) != 2 || s.kind != kube.KindDeployments {
		t.Errorf("%d tabs showing %q after choosing down the catalog, want deployments in a new one",
			len(s.views), s.kind)
	}
}

func TestCtrlFPutsTheKeyboardInTheFilter(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Type("coredns")
	if s.query != "coredns" {
		t.Errorf("filter holds %q after Ctrl+F and typing, want coredns", s.query)
	}
	if len(s.shown) != 1 || s.shown[0].Name != "coredns-5c8f" {
		t.Errorf("filtered rows %v, want only coredns", s.shown)
	}
}

func TestCtrlLReadsTheChosenPodsLogs(t *testing.T) {
	s, _ := testLogsState(t)
	s.rowIdx = 0
	s.selectRow()
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyL)
	if s.currentLogTab() == nil {
		t.Fatalf("Ctrl+L opened no log tab; status %q, texts %q", s.status, tt.Texts())
	}
	if !s.dockOpen {
		t.Error("the dock stayed hidden with the logs open")
	}
}
