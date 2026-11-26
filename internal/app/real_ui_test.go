package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterNewWindows shoots the windows this milestone added over the
// real cluster's table: several rows chosen with the bar that acts on them, the
// command palette, and the settings page with a kubeconfig list.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/v12.png mise exec -- go test ./internal/app -run TestRealClusterNewWindows -v

func TestRealClusterNewWindows(t *testing.T) {
	realClusterSkip(t)

	base := repoPath(os.Getenv("KUBELENS_SHOT"))
	if base == "" {
		t.Skip("set KUBELENS_SHOT=build/v12.png to shoot these windows")
	}

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.setKind(kube.KindPods)
	s.flush()
	waitAnyRows(t, s, 60*time.Second)
	name := strings.TrimSuffix(base, ".png")

	// Several rows chosen: the filter bar turns into the batch actions.
	if len(s.shown) >= 3 {
		for _, row := range s.shown[:3] {
			s.sel.Add(row.ID())
		}
	}
	shot(t, name+"-chosen.png", s)

	s.askDeleteChosen()
	shot(t, name+"-batch-delete.png", s)
	s.closeDialog()

	// The palette offers what acts on the row shown, so the window chooses one
	// first: the log entry is what this shot is about.
	if len(s.shown) > 0 {
		s.rowIdx = 0
		s.selectRow()
	}
	s.openPalette()
	s.paletteQuery = "log"
	shot(t, name+"-palette.png", s)
	s.closePalette()

	s.kubeconfigs = []string{`C:\Users\you\.kube\config`, `D:\work\kube\work-config`}
	s.kubeProblems = kube.KubeconfigProblems(s.kubeconfigs)
	s.openSettings()
	shot(t, name+"-settings.png", s)
	s.closeSettingsPage()

	t.Logf("shot the chosen rows, the palette and the settings page")
}
