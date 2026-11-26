package app

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// TestSplitDragShot renders the window after a tab was dragged into the other
// pane, with a dock tab of each side so the marks show: the report of a release
// has a picture of what v1.7 changed. It writes only what KUBELENS_SHOT names.
//
//	KUBELENS_SHOT=build/split-drag.png go test ./internal/app -run TestSplitDragShot
func TestSplitDragShot(t *testing.T) {
	out := os.Getenv("KUBELENS_SHOT")
	if out == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to render the split window after a drag")
	}
	s := openKinds(t, kube.KindDeployments, kube.KindServices)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	s.switchPane(1)
	s.setKind(kube.KindDeployments)
	tt.Frame()
	s.switchPane(0)
	tt.Frame()

	services, ok := tt.Find("Services · all namespaces")
	if !ok {
		t.Fatalf("no services tab: %q", tt.Texts())
	}
	dragPointer(tt, services.X+services.W/2, services.Y+services.H/2,
		paneDropX(services, 1440), services.Y+services.H/2)
	tt.Frame()

	// One dock tab of each side, so the marks say which pane they came from.
	s.tabs = []dockTab{
		&fakeDock{label: "Logs of api-7d9f2c-2kx/app", side: paneName(0)},
		&fakeDock{label: "Logs of web/config", side: paneName(1)},
	}
	s.tab, s.dockOpen = 0, true
	tt.Frame()
	shot(t, out, s)
}
