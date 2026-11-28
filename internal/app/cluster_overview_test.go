package app

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
	"github.com/xushc/kubelens/internal/model"
)

func TestCatalogContainsLensCoreGroups(t *testing.T) {
	s, _ := testState(t)
	var groups []string
	for _, g := range s.groups {
		groups = append(groups, g.name)
	}
	for _, want := range []string{kube.GroupWorkloads, kube.GroupConfig, kube.GroupNetwork, kube.GroupStorage, "Helm", kube.GroupAccess} {
		if !slices.Contains(groups, want) {
			t.Errorf("catalog missing group %q: %v", want, groups)
		}
	}
	for _, kind := range []string{kube.KindNodes, kube.KindConfigMaps, kube.KindSecrets, kube.KindReplicaSets, kube.KindPVCs, kube.KindServiceAccounts, kube.KindNamespaces, kube.KindEvents, kindClusterOverview} {
		if _, ok := s.kindInfo(kind); !ok {
			t.Errorf("kind %q missing from catalog", kind)
		}
		if _, ok := columnsByKind[kind]; !ok && kind != kindClusterOverview {
			t.Errorf("kind %q missing columnsByKind entry", kind)
		}
	}
}

func TestSecretDetailMasksValuesUntilRevealed(t *testing.T) {
	s, _ := testState(t)
	s.openRow(0)
	s.detail.Kind = "Secret"
	s.detail.SecretData = []model.SecretEntry{
		{Key: "api-key", Value: "super-secret-value", Size: 18},
	}

	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("api-key") || !tt.HasText("••••••••") {
		t.Fatalf("secret detail missing masked key; texts %q", tt.Texts())
	}
	if tt.HasText("super-secret-value") {
		t.Fatalf("secret value exposed before Reveal")
	}
	if err := tt.Click("Reveal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("super-secret-value") {
		t.Errorf("secret value not shown after Reveal; texts %q", tt.Texts())
	}
	s.closeDetail()
	if len(s.secretRevealed) != 0 {
		t.Errorf("secretRevealed not cleared on closeDetail: %v", s.secretRevealed)
	}
}

func TestClusterOverviewSummarizesWatchesAndNavigates(t *testing.T) {
	s, d := testState(t)
	src := d.last()
	now := time.Now()
	src.byKind = map[string][]model.Row{
		kube.KindNodes: {
			model.NewRowOf("", "node-1", "Ready", now.Add(-24*time.Hour), nil),
		},
		kube.KindPods: {
			model.NewRowOf("default", "web-1", "Running", now.Add(-time.Hour), nil),
			model.NewRowOf("default", "broken-pod", "CrashLoopBackOff", now.Add(-5*time.Minute), nil),
		},
		kube.KindDeployments: {
			model.NewRowOf("default", "web", "Available", now.Add(-time.Hour), nil),
		},
		kube.KindEvents: {
			model.NewRowOf("default", "broken-pod.1", "Warning", now.Add(-time.Minute), map[string]string{
				model.KeyReason:          "BackOff",
				model.KeyObject:          "Pod/broken-pod",
				model.KeyMessage:         "Back-off restarting failed container",
				model.KeyAge:             "1m",
				model.KeyObjectKind:      "Pod",
				model.KeyObjectNamespace: "default",
				model.KeyObjectName:      "broken-pod",
			}),
		},
	}

	s.openView(kindClusterOverview, allNamespaces)
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"1 / 1", "1 / 2", "broken-pod", "BackOff", "Pods needing attention", "Recent warnings"} {
		if !tt.HasText(want) {
			t.Errorf("cluster overview missing %q; texts %q", want, tt.Texts())
		}
	}
	if err := tt.Click("broken-pod"); err != nil {
		t.Fatal(err)
	}
	src.sent = false
	s.flush()
	if s.kind != kube.KindPods {
		t.Errorf("clicking unhealthy pod opened %q, want Pods", s.kind)
	}
}

type fakeCapSource struct {
	*fakeSource
	cap model.ClusterCapacity
}

func (f *fakeCapSource) Capacity() (model.ClusterCapacity, bool) { return f.cap, true }

func TestClusterOverviewShowsCapacityBarsWhenAvailable(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	base := d.last()
	base.byKind = map[string][]model.Row{
		kube.KindNodes: {model.NewRowOf("", "node-1", "Ready", now, nil)},
		kube.KindPods:  {model.NewRowOf("default", "web-1", "Running", now, nil)},
	}
	s.src = &fakeCapSource{
		fakeSource: base,
		cap: model.ClusterCapacity{
			CPUAllocatableMillis: 4000,
			CPURequestMillis:     1000,
			CPULimitMillis:       2000,
			MemAllocatableBytes:  8 * 1024 * 1024 * 1024,
			MemRequestBytes:      2 * 1024 * 1024 * 1024,
			MemLimitBytes:        4 * 1024 * 1024 * 1024,
		},
	}

	s.openView(kindClusterOverview, allNamespaces)
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"CPU requests", "Memory requests", "25%", "1.00 cores", "4.00 cores", "2.0 GiB", "8.0 GiB"} {
		if !tt.HasText(want) {
			t.Errorf("overview missing capacity text %q; texts %q", want, tt.Texts())
		}
	}
}

func TestClusterOverviewAndDetailVisualShot(t *testing.T) {
	base := os.Getenv("KUBELENS_SHOT")
	if base == "" {
		t.Skip("set KUBELENS_SHOT=<prefix> to render overview and detail screenshots")
	}
	s, d := testState(t)
	src := d.last()
	now := time.Now()
	src.byKind = map[string][]model.Row{
		kube.KindNodes: {
			model.NewRowOf("", "node-1", "Ready", now.Add(-24*time.Hour), nil),
			model.NewRowOf("", "node-2", "Ready", now.Add(-24*time.Hour), nil),
		},
		kube.KindPods: {
			model.NewRowOf("default", "api-7d9f2c-2kx", "Running", now.Add(-time.Hour), nil),
			model.NewRowOf("default", "worker-1", "Running", now.Add(-time.Hour), nil),
			model.NewRowOf("default", "job-cache", "Pending", now.Add(-2*time.Minute), nil),
			model.NewRowOf("default", "broken-pod", "CrashLoopBackOff", now.Add(-5*time.Minute), nil),
		},
		kube.KindDeployments: {
			model.NewRowOf("default", "web", "Available", now.Add(-time.Hour), nil),
		},
		kube.KindEvents: {
			model.NewRowOf("default", "broken-pod.1", "Warning", now.Add(-time.Minute), map[string]string{
				model.KeyReason:          "BackOff",
				model.KeyObject:          "Pod/broken-pod",
				model.KeyMessage:         "Back-off restarting failed container",
				model.KeyAge:             "1m",
				model.KeyObjectKind:      "Pod",
				model.KeyObjectNamespace: "default",
				model.KeyObjectName:      "broken-pod",
			}),
		},
	}
	s.followSystem = false
	s.themeChoice = themeMidnight
	s.openView(kindClusterOverview, allNamespaces)
	shot(t, base+"-overview-midnight.png", s)

	s.openView(kube.KindPods, allNamespaces)
	s.rowIdx = 0
	s.openRow(0)
	s.detail.Links = []model.Link{
		{Label: "Controlled by", Kind: "ReplicaSet", Namespace: "default", Name: "api-7d9f2c"},
		{Label: "Node", Kind: "Node", Name: "worker-1"},
	}
	s.themeChoice = themePaper
	shot(t, base+"-detail-paper.png", s)
}

func TestOverviewRendersDonutsPrometheusHistogramAndNodeScope(t *testing.T) {
	prom := newClusterPrometheus(t)
	s, d := testState(t)
	s.prometheus = prom.server.URL
	s.prom = metrics.New(prom.server.URL)
	src := d.last()
	now := time.Now()
	src.byKind = map[string][]model.Row{
		kube.KindNodes: {
			model.NewRowOf("", "cp-1", "Ready", now, map[string]string{model.KeyRoles: "control-plane"}),
			model.NewRowOf("", "worker-1", "Ready", now, map[string]string{model.KeyRoles: "worker"}),
			model.NewRowOf("", "worker-2", "Ready", now, map[string]string{model.KeyRoles: "worker"}),
		},
		kube.KindPods: {
			model.NewRowOf("default", "api-1", "Running", now, nil),
		},
	}

	s.openView(kindClusterOverview, allNamespaces)
	waitState(t, s, "overview prometheus samples", func() bool { return len(s.cluster.cpu) > 0 && !s.cluster.busy })
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"CPU usage history", "CPU", "Memory", "Pods", "Usage", "peak 2.00", "2.000 cores", "1.000 cores", "0"} {
		if !tt.HasText(want) {
			t.Errorf("overview missing %q; texts %q", want, tt.Texts())
		}
	}

	s.overviewScope = "Worker nodes"
	tt.Frame()
	if !tt.HasText("2 / 2") {
		t.Errorf("Worker nodes scope did not filter to 2 nodes; texts %q", tt.Texts())
	}
}

func TestWorkloadsOverviewSummarizesControllersAndNavigates(t *testing.T) {
	s, d := testState(t)
	src := d.last()
	now := time.Now()
	src.byKind = map[string][]model.Row{
		kube.KindPods:        {model.NewRowOf("default", "web-1", "Running", now, nil)},
		kube.KindDeployments: {model.NewRowOf("default", "web", "Available", now, nil)},
		kube.KindDaemonSets:  {model.NewRowOf("kube-system", "proxy", "Ready", now, nil)},
	}

	s.openView(kindWorkloadsOverview, allNamespaces)
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Workloads overview", "Pods", "Deployments", "Daemon Sets", "1 / 1 available"} {
		if !tt.HasText(want) {
			t.Errorf("workloads overview missing %q; texts %q", want, tt.Texts())
		}
	}
	if err := tt.Click("1 / 1 available"); err != nil {
		t.Fatal(err)
	}
	if s.kind != kube.KindDeployments {
		t.Errorf("clicking Deployments card opened %q, want Deployments", s.kind)
	}
}

func TestOverviewWithoutPrometheusUsesCompactBannerAndFullWidthDonuts(t *testing.T) {
	s, _ := testState(t)
	s.prometheus, s.settingsProm, s.prom = "", "", nil
	s.openView(kindClusterOverview, allNamespaces)

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Prometheus not configured", "Configure Prometheus", "CPU", "Memory", "Pods"} {
		if !tt.HasText(want) {
			t.Fatalf("overview missing %q; texts %q", want, tt.Texts())
		}
	}
	if tt.HasText("CPU usage history") {
		t.Error("expected full empty histogram card to be hidden when Prometheus is unconfigured")
	}
	// Clicking Configure Prometheus opens Settings.
	if err := tt.Click("Configure Prometheus"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.settingsOpen {
		t.Error("Configure Prometheus button did not open Settings")
	}
}
