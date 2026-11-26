package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// TestArrangedWindowShot renders the window with its hotbar and its tabs in the
// order a drag left them, to look at without a display. It writes only what
// KUBELENS_SHOT names, so a normal test run skips it:
//
//	KUBELENS_SHOT=build/v15-arranged.png go test ./internal/app -run TestArrangedWindowShot
func TestArrangedWindowShot(t *testing.T) {
	out := os.Getenv("KUBELENS_SHOT")
	if out == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to render the arranged window to a file")
	}
	// A fake API server rather than the fake dialer: opening tabs re-lists, and
	// the table of a tab come back to fills again as a cluster's would.
	server := fakeAPIServer(t, testClusterPods(), []string{"default", "kube-system"})
	writeKubeconfig(t, server.URL)
	s := New()
	defer s.Close()
	s.Start()
	waitForPods(t, s, 5)

	// Three pins, then the order a person dragged them into: the one pinned
	// first goes last, the last one first.
	s.nsValue = "kube-system"
	s.flush()
	s.pinCurrent()
	s.nsValue = "default"
	s.flush()
	s.pinCurrent()
	s.dragPinTo(2, 0)
	// The tabs: services opened last, then dragged to the front, and the pods
	// tab comes forward so the rows show under the arranged strip.
	s.nsValue = allNamespaces
	s.flush()
	s.openView(kube.KindDeployments, allNamespaces)
	s.openView(kube.KindServices, allNamespaces)
	s.moveTab(2, 0)
	s.selectView(1)
	waitForPods(t, s, 5)
	s.status = "moved the pins and the tabs by dragging them"

	frame := ui.Render(s.View, 1440, 900, 1)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, frame); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", out)
}
