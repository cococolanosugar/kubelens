package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/store"
)

// The catalog's headings fold (docs/UI.md §4.1): the window opens with every
// group folded, a heading someone opened stays open, and a folded group still
// says which of its kinds the window shows.

// expandCatalog opens every heading, for the tests about something else than
// the folding itself.
func expandCatalog(s *State) {
	if s.expanded == nil {
		s.expanded = map[string]bool{}
	}
	for i := range s.groups {
		s.expanded[s.groups[i].name] = true
	}
}

func TestCatalogStartsFolded(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("WORKLOADS") {
		t.Fatalf("the catalog shows no heading; texts %q", tt.Texts())
	}
	if tt.HasText("Deployments") {
		t.Errorf("a folded group lists its kinds")
	}
	// The clusters stay open whatever the groups do: folding the way into a
	// cluster would hide the window's own door.
	if !tt.HasText("dev") {
		t.Errorf("the context list is not shown; texts %q", tt.Texts())
	}
}

func TestClickingAHeadingOpensAndFoldsIt(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("WORKLOADS"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Deployments") {
		t.Fatalf("the heading did not open its kinds; texts %q", tt.Texts())
	}
	if err := tt.Click("WORKLOADS"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Deployments") {
		t.Errorf("the heading did not fold its kinds again")
	}
}

func TestCatalogHeadingsSurviveARestart(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	if s.groupOpen("Workloads") {
		t.Fatalf("a group starts open without a settings file")
	}
	s.toggleGroup("Workloads")
	last := (*kept)[len(*kept)-1]
	if len(last.ExpandedGroups) != 1 || last.ExpandedGroups[0] != "Workloads" {
		t.Fatalf("the settings keep %v, want the group opened", last.ExpandedGroups)
	}

	again := settingsState(t)
	again.useSettings(last)
	if !again.groupOpen("Workloads") {
		t.Errorf("a window opened on those settings folded the group again")
	}
	if again.groupOpen("Network") {
		t.Errorf("a group the settings do not name started open")
	}
}

func TestAFoldedGroupNamesTheKindItShows(t *testing.T) {
	s, _ := testActionState(t)
	// A way to a kind from the hotbar, the palette or a tab: the group stays
	// folded as the person left it, and its heading says where the window is.
	s.openView(kube.KindDeployments, "")
	tt := ui.NewTester(s.View, 1440, 900)
	want := "WORKLOADS · " + kube.KindDeployments
	if !tt.HasText(want) {
		t.Fatalf("the folded heading does not name its kind; texts %q", tt.Texts())
	}
	if s.groupOpen("Workloads") {
		t.Errorf("showing a kind unfolded its group")
	}
}

func TestCtrlTOpensTheGroupsForTheWalk(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.TypeKey(ui.Ctrl, ui.KeyT, "")
	tt.Frame()
	if !tt.HasText("Deployments") {
		t.Fatalf("the keyboard walk does not reach the kinds; texts %q", tt.Texts())
	}
	// The walk unfolds for itself: what the settings keep is unchanged.
	for i := range s.groups {
		if s.groupOpen(s.groups[i].name) {
			t.Errorf("the walk changed what the settings keep: %q is open", s.groups[i].name)
		}
	}
	_ = store.Config{}
}

// The chosen kind inside an opened group is still the one the window shows.
func TestAnOpenedGroupKeepsTheChosenKind(t *testing.T) {
	s, _ := testActionState(t)
	s.openView(kube.KindDeployments, "")
	expandCatalog(s)
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("Deployments") {
		t.Fatalf("the opened group does not list its kinds; texts %q", tt.Texts())
	}
	if got := s.kind; got != kube.KindDeployments {
		t.Errorf("the window shows %q, want %q", got, kube.KindDeployments)
	}
}
