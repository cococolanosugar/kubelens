package app

import (
	"context"
	"slices"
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
	s.expanded["Custom Resources"] = true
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

func TestAFoldedGroupKeepsOnlyItsHeading(t *testing.T) {
	s, _ := testActionState(t)
	s.openView(kube.KindDeployments, "")
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("WORKLOADS") {
		t.Fatalf("folded heading WORKLOADS missing; texts %q", tt.Texts())
	}
	if tt.HasText("WORKLOADS · " + kube.KindDeployments) {
		t.Errorf("folded heading still appends child kind; texts %q", tt.Texts())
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

// The catalog heads every group once. Helm's releases and the cluster's own
// page are entries the app appends after the cluster's kinds, and a heading of
// their own would fold as a second group of a name the sidebar already shows:
// two CLUSTER headings, whose kinds a person can tell apart only by opening
// both.
func TestTheCatalogHeadsEveryGroupOnce(t *testing.T) {
	s, _ := testActionState(t)
	heads := map[string]int{}
	var directKinds []string
	for _, group := range s.groups {
		if group.direct {
			for _, k := range group.kinds {
				directKinds = append(directKinds, k.Name)
			}
			continue
		}
		heads[group.name]++
	}
	for name, n := range heads {
		if n > 1 {
			t.Errorf("the catalog heads %q %d times, want once", name, n)
		}
	}
	for _, want := range []string{kindClusterOverview, kindApplications, kindClusterMetrics, kube.KindNodes, kube.KindNamespaces, kube.KindEvents} {
		if !slices.Contains(directKinds, want) {
			t.Errorf("direct top-level items %v missing %q", directKinds, want)
		}
	}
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

func TestCatalogMatchesLensOrderAndNames(t *testing.T) {
	s, _ := testActionState(t)
	type wantEntry struct {
		name   string
		direct bool
		kinds  []string
	}
	wantOrder := []wantEntry{
		{
			name:   kube.GroupCluster,
			direct: true,
			kinds:  []string{kindClusterOverview, kindApplications, kindClusterMetrics, kube.KindNodes},
		},
		{
			name: kube.GroupWorkloads,
			kinds: []string{
				kindWorkloadsOverview, kube.KindPods, kube.KindDeployments, "Daemon Sets",
				"Stateful Sets", "Replica Sets", kube.KindJobs, "Cron Jobs",
			},
		},
		{
			name: kube.GroupConfig,
			kinds: []string{
				kube.KindConfigMaps, kube.KindSecrets, "Resource Quotas",
				"Limit Ranges", "Horizontal Pod Autoscalers", "Pod Disruption Budgets",
				kube.KindPriorityClasses, kube.KindRuntimeClasses, kube.KindLeases,
				kube.KindMutatingWebhooks, kube.KindValidatingWebhooks,
			},
		},
		{
			name: kube.GroupNetwork,
			kinds: []string{
				kube.KindServices, kube.KindEndpoints, "Endpoint Slices",
				kube.KindIngresses, kube.KindIngressClasses, "Network Policies", kindPortForwards,
			},
		},
		{
			name: kube.GroupStorage,
			kinds: []string{
				"Persistent Volume Claims", "Persistent Volumes", "Storage Classes", kube.KindVolumeAttachments,
			},
		},
		{
			name:   kube.GroupCluster,
			direct: true,
			kinds:  []string{kube.KindNamespaces, kube.KindEvents},
		},
		{
			name:  "Helm",
			kinds: []string{kindHelmCharts, kindHelm},
		},
		{
			name: kube.GroupAccess,
			kinds: []string{
				"Service Accounts", "Cluster Roles", kube.KindRoles,
				"Cluster Role Bindings", "Role Bindings",
			},
		},
	}
	if len(s.groups) != len(wantOrder) {
		t.Fatalf("groups count = %d, want %d: %+v", len(s.groups), len(wantOrder), s.groups)
	}
	for i, w := range wantOrder {
		g := s.groups[i]
		if g.name != w.name || g.direct != w.direct {
			t.Errorf("group[%d] = (name=%q direct=%v), want (name=%q direct=%v)", i, g.name, g.direct, w.name, w.direct)
		}
		got := make([]string, 0, len(g.kinds))
		for _, k := range g.kinds {
			got = append(got, k.Name)
		}
		if !slices.Equal(got, w.kinds) {
			t.Errorf("group[%d] %q kinds = %v, want %v", i, g.name, got, w.kinds)
		}
	}
}

func TestCatalogSearchFiltersKindsAndClears(t *testing.T) {
	s, _ := testActionState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.Click("Search resources"); err != nil {
		t.Fatal(err)
	}
	if !s.catalogSearchOpen {
		t.Fatal("clicking search icon did not open catalog search")
	}
	s.catalogQuery = "deploy"
	tt.Frame()
	if !tt.HasText("Deployments") {
		t.Fatalf("filtered catalog missing Deployments; texts %q", tt.Texts())
	}
	if tt.HasText("ConfigMaps") || tt.HasText("Persistent Volumes") {
		t.Errorf("filtered catalog leaked unmatched items; texts %q", tt.Texts())
	}

	if err := tt.Click("Deployments"); err != nil {
		t.Fatal(err)
	}
	if s.kind != kube.KindDeployments {
		t.Errorf("clicking filtered Deployments opened %q, want Deployments", s.kind)
	}

	// Clicking toggle again collapses search and clears query.
	if err := tt.Click("Search resources"); err != nil {
		t.Fatal(err)
	}
	if s.catalogSearchOpen || s.catalogQuery != "" {
		t.Errorf("second click did not clear search: open=%v query=%q", s.catalogSearchOpen, s.catalogQuery)
	}
}

// Discovery that does not ride with the dial is applied by flush, and only for
// the connection the window is still on.
func TestFlushCatalogInstallsCurrentDiscoveryOnly(t *testing.T) {
	s := newState(func() ([]kube.Context, string, error) {
		return nil, "", nil
	}, func(context.Context, string) (Source, error) {
		return nil, nil
	})
	kind := kube.Kind{Name: "Widgets", Group: "example.com", Dynamic: true}
	s.discovered <- discoveredKinds{gen: s.gen, kinds: []kube.Kind{kind}}
	s.flush()
	if _, ok := s.kindInfo("Widgets"); !ok {
		t.Fatal("flush did not install the discovered kind")
	}
	s.discovered <- discoveredKinds{gen: s.gen + 1, kinds: []kube.Kind{{Name: "StaleWidgets", Group: "example.com", Dynamic: true}}}
	s.flush()
	if _, ok := s.kindInfo("StaleWidgets"); ok {
		t.Fatal("a stale discovery joined the catalog")
	}
}
