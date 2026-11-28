package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/store"
)

// dragPointer presses at (x0, y0), moves as a pointer does and lets go at
// (x1, y1): a drag of the hotbar and of the tab strip. The pointer walks there
// in steps, as a hand does, so the rail sees each tile it passes.
func dragPointer(tt *ui.Tester, x0, y0, x1, y1 float32) {
	tt.Press(x0, y0)
	for k := 1; k <= 4; k++ {
		f := float32(k) / 4
		tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
	}
	tt.Release(x1, y1)
}

// TestDraggingAClusterMovesItAndKeepsTheOrder drags the second pinned cluster
// tile over the first in the left Cluster Hotbar rail: the order it lands in is
// the order the next window opens with.
func TestDraggingAClusterMovesItAndKeepsTheOrder(t *testing.T) {
	s, _ := testState(t)
	var saved []store.Config
	s.saver = func(cfg store.Config) { saved = append(saved, cfg) }

	if !slices.Equal(s.hotbar, []string{"prod", "dev"}) {
		t.Fatalf("hotbar = %v, want [prod dev]", s.hotbar)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	second, ok := tt.Find("DE")
	if !ok {
		t.Fatalf("no second cluster tile in hotbar; texts %q", tt.Texts())
	}
	first, ok := tt.Find("PR")
	if !ok {
		t.Fatalf("no first cluster tile in hotbar; texts %q", tt.Texts())
	}
	// Drag from the second cluster tile to the top of the first: before it.
	dragPointer(tt, second.X+second.W/2, second.Y+second.H/2, first.X+first.W/2, first.Y)

	if !slices.Equal(s.hotbar, []string{"dev", "prod"}) {
		t.Fatalf("hotbar after the drag = %v, want [dev prod]", s.hotbar)
	}
	if !strings.Contains(s.status, "moved") {
		t.Errorf("status %q, want the move named", s.status)
	}
	if len(saved) == 0 {
		t.Fatal("the drag was not saved")
	}
	if kept := saved[len(saved)-1].HotbarClusters; !slices.Equal(kept, []string{"dev", "prod"}) {
		t.Errorf("saved hotbarClusters = %v, want [dev prod]", kept)
	}
}

// TestAltMovesTheActiveClusterInHotbar arranges the hotbar without a pointer:
// the active cluster moves one slot, and the ends say so rather than wrapping.
func TestAltMovesTheActiveClusterInHotbar(t *testing.T) {
	s, _ := testState(t)
	if !slices.Equal(s.hotbar, []string{"prod", "dev"}) {
		t.Fatalf("hotbar = %v, want [prod dev]", s.hotbar)
	}

	s.moveActiveCluster(1)
	if !slices.Equal(s.hotbar, []string{"dev", "prod"}) {
		t.Fatalf("hotbar after the move = %v, want [dev prod]", s.hotbar)
	}
	if !strings.Contains(s.status, "moved") {
		t.Errorf("status %q, want the move named", s.status)
	}
	s.moveActiveCluster(1)
	if !strings.Contains(s.status, "already the last cluster in hotbar") {
		t.Errorf("status %q, want the end named", s.status)
	}
}

// TestMovingAnUnpinnedClusterSaysSo covers Alt+Up/Down when the active cluster
// is not pinned in the hotbar.
func TestMovingAnUnpinnedClusterSaysSo(t *testing.T) {
	s, _ := testState(t)
	s.unpinCluster("prod")
	s.moveActiveCluster(-1)
	if !strings.Contains(s.status, "not pinned") {
		t.Errorf("status %q, want it to say the cluster is not pinned", s.status)
	}
	if !slices.Equal(s.hotbar, []string{"dev"}) {
		t.Errorf("hotbar = %v, want [dev] untouched", s.hotbar)
	}
}
