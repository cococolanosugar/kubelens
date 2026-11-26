package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSplitProbe checks what the window can rely on before the split view is
// built: a percentage split nested under a toolbar (not at the window origin),
// the divider dragged by the pointer and moved by the arrow keys, the panes
// clamped at a minimum, and the keyboard following the pane a press landed in.
func TestSplitProbe(t *testing.T) {
	pct := float32(50)
	var left, right ui.Rect
	var leftClicks, rightClicks int
	var leftBtn, rightBtn ui.Rect
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).Height(40).Children(func() { ui.Text(c, "toolbar") })
			ui.SplitPercent(c, &pct, func() {
				ui.Column(c).Fill().Children(func() {
					left = ui.Box(c).Fill().Bounds()
					leftBtn = ui.Button(c, "left").OnClick(func() { leftClicks++ }).Bounds()
				})
			}, func() {
				ui.Column(c).Fill().Children(func() {
					right = ui.Box(c).Fill().Bounds()
					rightBtn = ui.Button(c, "right").OnClick(func() { rightClicks++ }).Bounds()
				})
			}).Grow(1)
		})
	}, 1000, 600)
	tt.Frame()

	if left.W == 0 || right.W == 0 {
		t.Fatalf("panes have no room: left %v right %v", left, right)
	}
	if d := left.W - right.W; d < -2 || d > 2 {
		t.Fatalf("50%% split leaves %v and %v", left.W, right.W)
	}
	if left.Y < 40 {
		t.Fatalf("the split starts at y=%v, above the toolbar", left.Y)
	}

	// Drag the divider 120 DIPs right: the percentage follows.
	seam := left.X + left.W
	tt.Press(seam, left.Y+left.H/2)
	tt.Move(seam+120, left.Y+left.H/2)
	tt.Release(seam+120, left.Y+left.H/2)
	tt.Frame()
	if pct <= 55 {
		t.Fatalf("dragging right left the split at %v%%, want more than 55%%", pct)
	}
	if left.W <= 0 || left.W+right.W > 1002 {
		t.Fatalf("after drag: left %v right %v", left, right)
	}

	// Drag far past the left edge: the first pane stops at its minimum.
	seam = left.X + left.W
	tt.Press(seam, left.Y+left.H/2)
	tt.Move(0, left.Y+left.H/2)
	tt.Release(0, left.Y+left.H/2)
	tt.Frame()
	if pct < 0 || pct > 5 {
		t.Fatalf("dragging past the edge left the split at %v%%, want it clamped low", pct)
	}
	if left.W < 8 {
		t.Fatalf("the clamped pane is %v wide", left.W)
	}

	// The divider takes the keyboard: a press on it then Right widens the pane.
	seam = left.X + left.W
	tt.Press(seam, left.Y+left.H/2)
	tt.Release(seam, left.Y+left.H/2)
	before := pct
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if pct <= before {
		t.Fatalf("KeyRight left the split at %v%%, want more than %v%%", pct, before)
	}

	// Each pane's own widgets take the keyboard: the button a press landed on
	// runs on Enter, and the other pane's does not.
	tt.ClickAt(rightBtn.X+rightBtn.W/2, rightBtn.Y+rightBtn.H/2)
	rc := rightClicks
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if rightClicks != rc+1 || leftClicks != 0 {
		t.Fatalf("Enter after pressing the right pane ran %d left, %d right", leftClicks, rightClicks)
	}
	tt.ClickAt(leftBtn.X+leftBtn.W/2, leftBtn.Y+leftBtn.H/2)
	lc, rc := leftClicks, rightClicks
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if leftClicks != lc+1 || rightClicks != rc {
		t.Fatalf("Enter after pressing the left pane ran %d left, %d right", leftClicks, rightClicks)
	}
}
