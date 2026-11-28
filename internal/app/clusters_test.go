package app

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

func TestClusterMonogramAndShortServer(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"docker-desktop", "DD"},
		{"prod-us-east", "PE"},
		{"staging", "ST"},
		{"a", "A"},
		{"", "?"},
	}
	for _, tc := range cases {
		if got := clusterMonogram(tc.name); got != tc.want {
			t.Errorf("clusterMonogram(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := shortServer("https://127.0.0.1:52327/"); got != "127.0.0.1:52327" {
		t.Errorf("shortServer = %q, want 127.0.0.1:52327", got)
	}
}

func TestManyClustersBoundTheSidebarSoCatalogAndHotbarStayVisible(t *testing.T) {
	contexts := make([]kube.Context, 0, 25)
	for i := 0; i < 25; i++ {
		contexts = append(contexts, kube.Context{
			Name:    fmt.Sprintf("cluster-%02d", i),
			Cluster: fmt.Sprintf("cluster-%02d", i),
			Server:  fmt.Sprintf("https://api-%02d.example.com:6443", i),
			Current: i == 0,
		})
	}
	s := newState(
		func() ([]kube.Context, string, error) { return contexts, "cluster-00", nil },
		func(context.Context, string) (Source, error) { return &fakeSource{}, nil },
	)
	s.Start()
	waitLive(t, s)
	expandCatalog(s)

	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("cluster-00") || !tt.HasText("WORKLOADS") || !tt.HasText("Deployments") || !tt.HasText("+") {
		t.Fatalf("many contexts pushed catalog/hotbar off screen; texts %q", tt.Texts())
	}
	if len(s.hotbar) != hotbarDefaultCap {
		t.Fatalf("hotbar seeded %d clusters, want %d", len(s.hotbar), hotbarDefaultCap)
	}
	// Searching all 25 clusters happens inside the Clusters & Kubeconfigs modal.
	s.openClusters()
	s.clustersQuery = "cluster-19"
	tt.Frame()
	if !tt.HasText("cluster-19") {
		t.Fatalf("filtered cluster-19 not shown; texts %q", tt.Texts())
	}
	if tt.HasText("cluster-01") {
		t.Errorf("filtered out cluster-01 is still shown")
	}
}

func TestActiveClusterHeaderAndSwitchMenu(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("prod") || !tt.HasText("prod.example.com") {
		t.Fatalf("active cluster header missing; texts %q", tt.Texts())
	}
	sw, ok := tt.Find("Switch cluster")
	if !ok {
		t.Fatalf("switch cluster button missing; texts %q", tt.Texts())
	}
	sub, ok := tt.Find("prod.example.com")
	if !ok {
		t.Fatalf("active cluster subline missing; texts %q", tt.Texts())
	}
	if sw.Y >= sub.Y {
		t.Fatalf("Switch cluster (y=%.1f) should appear above active cluster info (y=%.1f)", sw.Y, sub.Y)
	}
	if err := tt.Click("Switch cluster"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("dev"); err != nil {
		t.Fatal(err)
	}
	waitLive(t, s)
	if s.active != "dev" {
		t.Errorf("active = %q after switching via header menu, want dev", s.active)
	}
}

func TestClusterContextMenuDisconnectAndReconnect(t *testing.T) {
	s, d := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.RightClick("prod.example.com"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, want := range []string{"Reconnect", "Disconnect", "Copy context name", "Copy server URL", "Manage clusters & kubeconfigs…"} {
		if !slices.Contains(menu, want) {
			t.Fatalf("cluster menu missing %q: %v", want, menu)
		}
	}
	if err := tt.ChooseMenuItem("Disconnect"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.disconnected || s.src != nil {
		t.Fatalf("expected disconnected state, got disconnected=%v src=%v", s.disconnected, s.src)
	}
	if !tt.HasText("Disconnected from prod") {
		t.Errorf("body did not show disconnected message; texts %q", tt.Texts())
	}
	if err := tt.Click("Reconnect"); err != nil {
		t.Fatal(err)
	}
	waitLive(t, s)
	if s.disconnected || len(d.called()) != 2 {
		t.Errorf("reconnect did not restore live state: disconnected=%v calls=%v", s.disconnected, d.called())
	}
}

func TestSwitchingClusterWithActiveTerminalAsksFirst(t *testing.T) {
	s, _ := testState(t)
	s.tabs = []dockTab{&termTab{namespace: "default", pod: "api", opening: true}}
	s.dockOpen = true
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.Click("DE"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.confirm != confirmSwitchCluster || !s.modalOpen {
		t.Fatalf("expected switch confirmation dialog, got confirm=%v modalOpen=%v", s.confirm, s.modalOpen)
	}
	if s.active != "prod" {
		t.Fatalf("active context changed before confirmation: %q", s.active)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.active != "prod" || s.modalOpen {
		t.Fatalf("cancel did not preserve prod: active=%q modal=%v", s.active, s.modalOpen)
	}
	// Try again and confirm.
	if err := tt.Click("DE"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Switch cluster"); err != nil {
		t.Fatal(err)
	}
	waitLive(t, s)
	if s.active != "dev" {
		t.Errorf("active = %q after confirm, want dev", s.active)
	}
}

func TestClustersManagerModalFiltersAndConnects(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	s.openClusters()
	tt.Frame()
	if !s.clustersOpen || !tt.HasText("Clusters") {
		t.Fatalf("clusters modal did not open; texts %q", tt.Texts())
	}
	s.clustersQuery = "dev"
	tt.Frame()
	if !tt.HasText("dev") || tt.HasText("Reconnect") {
		t.Errorf("clusters modal filter did not narrow to dev; texts %q", tt.Texts())
	}
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	waitLive(t, s)
	if s.active != "dev" || s.clustersOpen {
		t.Errorf("Connect left active=%q open=%v, want dev and closed", s.active, s.clustersOpen)
	}
}

func TestClusterErrorStateOffersActionableButtons(t *testing.T) {
	s := newState(
		func() ([]kube.Context, string, error) { return nil, "", fmt.Errorf("no kubeconfig found") },
		func(context.Context, string) (Source, error) { return nil, nil },
	)
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"no kubeconfig found", "Add…", "Reload", "Settings"} {
		if !tt.HasText(want) {
			t.Errorf("cluster error state missing %q; texts %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.settingsOpen {
		t.Error("Settings button in sidebar error state did not open Settings")
	}
}

func TestReloadContextsPreservesActiveContext(t *testing.T) {
	list := []kube.Context{
		{Name: "dev", Cluster: "dev", Server: "https://dev.example.com"},
		{Name: "prod", Cluster: "prod", Server: "https://prod.example.com", Current: true},
	}
	s := newState(
		func() ([]kube.Context, string, error) { return list, "prod", nil },
		func(context.Context, string) (Source, error) { return &fakeSource{}, nil },
	)
	s.Start()
	waitLive(t, s)
	s.activate(0)
	waitLive(t, s)

	list = append(list, kube.Context{Name: "stage", Cluster: "stage", Server: "https://stage.example.com"})
	s.reloadContexts()
	if s.active != "dev" {
		t.Fatalf("active = %q after reload, want preserved dev", s.active)
	}
	if len(s.contexts) != 3 {
		t.Fatalf("contexts = %d after reload, want 3", len(s.contexts))
	}
}

func TestClusterSidebarVisualShot(t *testing.T) {
	base := os.Getenv("KUBELENS_SHOT")
	if base == "" {
		t.Skip("set KUBELENS_SHOT=<prefix> to render cluster sidebar screenshots")
	}
	contexts := []kube.Context{
		{Name: "docker-desktop", Cluster: "docker-desktop", Server: "https://127.0.0.1:52327", Current: true},
		{Name: "staging-eks-ap-southeast", Cluster: "staging", Server: "https://staging.example.com:6443"},
		{Name: "prod-us-east", Cluster: "prod", Server: "https://prod.example.com:6443"},
		{Name: "edge-cn-north", Cluster: "edge", Server: "https://edge.example.com:6443"},
		{Name: "sandbox-local", Cluster: "sandbox", Server: "https://127.0.0.1:6443"},
	}
	s := newState(
		func() ([]kube.Context, string, error) { return contexts, "docker-desktop", nil },
		func(context.Context, string) (Source, error) { return &fakeSource{}, nil },
	)
	s.Start()
	waitLive(t, s)
	s.clusterStatus["prod-us-east"] = clusterHealth{phase: phaseError, err: "dial tcp: i/o timeout"}
	s.followSystem = false
	s.themeChoice = themePaper
	shot(t, base+"-sidebar-paper.png", s)
	s.themeChoice = themeGraphite
	shot(t, base+"-sidebar-graphite.png", s)
	s.themeChoice = themePaper
	s.openClusters()
	shot(t, base+"-manager-paper.png", s)
}
