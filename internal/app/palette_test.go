package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// The command palette (docs/UI.md §6.1): Ctrl+K opens one field that finds
// where to go, typing narrows it, and Enter runs the first match.

func TestCommandPaletteGoesToAKind(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyK)
	if !s.paletteOpen {
		t.Fatal("Ctrl+K did not open the palette")
	}
	tt.Type("deploy")
	tt.Frame()
	if !tt.HasText("Go to Deployments") {
		t.Fatalf("the palette does not offer Deployments; texts %q", tt.Texts())
	}
	if len(s.paletteMatches()) == 0 || s.paletteMatches()[0].title != "Go to Deployments" {
		t.Fatalf("the first match is %v, want Deployments", s.paletteMatches())
	}
	tt.Key(0, ui.KeyEnter)
	if s.kind != kube.KindDeployments {
		t.Errorf("Enter left the kind %q, want Deployments", s.kind)
	}
	if s.paletteOpen {
		t.Error("the palette stayed open after running a command")
	}
}

func TestCommandPaletteRunsTheMatchClicked(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyK)
	tt.Type("services")
	tt.Frame()
	if err := tt.Click("Go to Services"); err != nil {
		t.Fatal(err)
	}
	if s.kind != kube.KindServices {
		t.Errorf("the click left the kind %q, want Services", s.kind)
	}
}

func TestCommandPaletteMovesTheMatchWithTheArrowKeys(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyK)
	tt.Type("go to")
	tt.Frame()
	first := s.paletteMatches()[0].title
	tt.Key(0, ui.KeyDown)
	if s.paletteIdx != 1 {
		t.Fatalf("Down left the match at %d, want the second", s.paletteIdx)
	}
	if second := s.paletteMatches()[1].title; second == first {
		t.Fatalf("the first two matches are both %q", first)
	}
	tt.Key(0, ui.KeyUp)
	if s.paletteIdx != 0 {
		t.Errorf("Up left the match at %d, want the first", s.paletteIdx)
	}
}

func TestCommandPaletteOffersTheContextsAndNamespaces(t *testing.T) {
	s, _ := testActionState(t)
	s.contexts = []kube.Context{{Name: "dev", Cluster: "dev"}, {Name: "prod", Cluster: "prod"}}
	s.active = "dev"
	s.nsOptions = []string{allNamespaces, "default", "kube-system"}
	s.nsValue = allNamespaces
	s.paletteQuery = "context"
	if len(s.paletteMatches()) != 1 {
		t.Fatalf("the palette offers %v for a context, want one", s.paletteMatches())
	}
	s.paletteQuery = "namespace"
	nsMatches := 0
	for _, cmd := range s.paletteMatches() {
		if len(cmd.id) > 3 && cmd.id[:3] == "ns:" {
			nsMatches++
		}
	}
	if nsMatches != 2 {
		t.Fatalf("the palette offers %v for a namespace, want the two not shown", s.paletteMatches())
	}
}

func TestEscapeClosesTheCommandPalette(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyK)
	tt.Key(0, ui.KeyEscape)
	if s.paletteOpen {
		t.Error("Escape left the palette open")
	}
}
