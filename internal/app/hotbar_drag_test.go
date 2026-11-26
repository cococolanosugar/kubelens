package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/store"
)

// dragPointer presses at (x0, y0), moves as a pointer does and lets go at
// (x1, y1): a drag of the hotbar and of the tab strip. The pointer walks there
// in steps, as a hand does, so the list sees each row it passes.
func dragPointer(tt *ui.Tester, x0, y0, x1, y1 float32) {
	tt.Press(x0, y0)
	for k := 1; k <= 4; k++ {
		f := float32(k) / 4
		tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
	}
	tt.Release(x1, y1)
}

// TestDraggingAPinMovesItAndKeepsTheOrder drags the second pin over the first,
// as a person arranging the hotbar does: the order it lands in is the order the
// next window opens with.
func TestDraggingAPinMovesItAndKeepsTheOrder(t *testing.T) {
	s, _ := testState(t)
	var saved []store.Config
	s.saver = func(cfg store.Config) { saved = append(saved, cfg) }

	s.nsValue = "kube-system"
	s.flush()
	s.pinCurrent()
	if len(s.currentPins()) != 2 {
		t.Fatalf("%d pins, want two", len(s.currentPins()))
	}
	tt := ui.NewTester(s.View, 1440, 900)
	lower, ok := tt.Find("kube-system")
	if !ok {
		t.Fatalf("no pinned namespace in the hotbar; texts %q", tt.Texts())
	}
	first, ok := tt.Find("all namespaces")
	if !ok {
		t.Fatalf("no first pin in the hotbar; texts %q", tt.Texts())
	}
	// From the second pin to the top of the first: before it.
	dragPointer(tt, lower.X+lower.W/2, lower.Y+lower.H/2, first.X+first.W/2, first.Y+2)

	pins := s.currentPins()
	if len(pins) != 2 || pins[0].Namespace != "kube-system" {
		t.Fatalf("hotbar after the drag = %+v, want the kube-system pin first", pins)
	}
	if !strings.Contains(s.status, "moved") {
		t.Errorf("status %q, want the move named", s.status)
	}
	if len(saved) == 0 {
		t.Fatal("the drag was not saved")
	}
	kept := saved[len(saved)-1].Pins[s.active]
	if len(kept) != 2 || kept[0].Namespace != "kube-system" {
		t.Errorf("saved pins = %+v, want the kube-system pin first", kept)
	}
}

// TestAltMovesThePinOfTheTabShown arranges the hotbar without a pointer: the pin
// of the tab shown moves one place, and the ends say so rather than wrapping.
func TestAltMovesThePinOfTheTabShown(t *testing.T) {
	s, _ := testState(t)
	s.nsValue = "kube-system"
	s.flush()
	s.pinCurrent()

	// The tab shown is pods in every namespace: its pin is the first.
	s.kind, s.ns = kube.KindPods, ""
	s.moveShownPin(1)
	pins := s.currentPins()
	if len(pins) != 2 || pins[0].Namespace != "kube-system" || pins[1].Namespace != "" {
		t.Fatalf("hotbar after the move = %+v, want the pinned namespace first", pins)
	}
	if !strings.Contains(s.status, "moved") {
		t.Errorf("status %q, want the move named", s.status)
	}
	s.moveShownPin(1)
	if !strings.Contains(s.status, "already the last pin") {
		t.Errorf("status %q, want the end named", s.status)
	}
}

// TestMovingAPinThatIsNotThereSaysSo covers the key on a tab nothing pinned: it
// says how to pin rather than moving another pin.
func TestMovingAPinThatIsNotThereSaysSo(t *testing.T) {
	s, _ := testState(t)
	s.kind, s.ns = kube.KindDeployments, "default"
	s.moveShownPin(-1)
	if !strings.Contains(s.status, "not pinned") {
		t.Errorf("status %q, want it to say the tab has no pin", s.status)
	}
	if got := s.currentPins(); len(got) != 1 || got[0].Kind != kube.KindPods {
		t.Errorf("hotbar = %+v, want the one default pin untouched", got)
	}
}
