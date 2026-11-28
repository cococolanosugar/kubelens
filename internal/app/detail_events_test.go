package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

func TestPodDetailShowsQuickActionsAndCopyYAML(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if !s.detailOpen || s.detail == nil {
		t.Fatal("detail drawer did not open")
	}
	for _, want := range []string{"Logs", "Terminal", "Attach", "Forward", "Delete", "Overview", "YAML", "Metrics", "Events"} {
		if !tt.HasText(want) {
			t.Errorf("pod detail drawer missing %q; texts %q", want, tt.Texts())
		}
	}
	if err := tt.Click("YAML"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Copy") {
		t.Fatalf("read-only YAML tab missing Copy button; texts %q", tt.Texts())
	}
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got == "" {
		t.Error("Copy button in YAML tab wrote nothing to clipboard")
	}
}

func TestDetailEventsTabFiltersObjectEvents(t *testing.T) {
	s, d := testState(t)
	src := d.last()
	src.kind = kube.KindPods
	now := time.Now()
	src.byKind = map[string][]model.Row{
		kube.KindEvents: {
			model.NewRowOf("default", "api-7d9f2c-2kx.1", "Warning", now.Add(-time.Minute), map[string]string{
				model.KeyReason:          "BackOff",
				model.KeyCount:           "3",
				model.KeyMessage:         "Back-off restarting failed container",
				model.KeyObjectKind:      "Pod",
				model.KeyObjectNamespace: "default",
				model.KeyObjectName:      "api-7d9f2c-2kx",
			}),
			model.NewRowOf("default", "other.1", "Normal", now.Add(-2*time.Minute), map[string]string{
				model.KeyReason:          "Pulled",
				model.KeyCount:           "1",
				model.KeyMessage:         "Successfully pulled image",
				model.KeyObjectKind:      "Pod",
				model.KeyObjectNamespace: "default",
				model.KeyObjectName:      "other-pod",
			}),
		},
	}

	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	metricsTab, ok := tt.Find("Metrics")
	if !ok {
		t.Fatalf("detail Metrics tab missing; texts %q", tt.Texts())
	}
	// Click the Events tab immediately to the right of Metrics in the detail drawer
	// (distinct from the top-level Events entry in the Navigator sidebar).
	tt.ClickAt(metricsTab.X+metricsTab.W+32, metricsTab.Y+metricsTab.H/2)
	tt.Frame()
	if !tt.HasText("BackOff") || !tt.HasText("Back-off restarting failed container") || !tt.HasText("×3") {
		t.Errorf("detail Events tab missing matching event; texts %q", tt.Texts())
	}
	if tt.HasText("Successfully pulled image") {
		t.Errorf("detail Events tab leaked event for another pod")
	}
}

func TestDetailRelatedLinkNavigatesToNode(t *testing.T) {
	s, d := testState(t)
	src := d.last()
	src.byKind = map[string][]model.Row{
		kube.KindNodes: {
			model.NewRowOf("", "worker-1", "Ready", time.Now().Add(-24*time.Hour), nil),
		},
	}
	s.openRow(0)
	s.detail.Links = []model.Link{
		{Label: "Node", Kind: "Node", Name: "worker-1"},
	}

	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("RELATED") || !tt.HasText("Node/worker-1") {
		t.Fatalf("detail Overview missing RELATED link; texts %q", tt.Texts())
	}
	if err := tt.Click("Node/worker-1"); err != nil {
		t.Fatal(err)
	}
	src.sent = false
	s.flush()
	if s.kind != kube.KindNodes {
		t.Fatalf("kind = %q after clicking Node link, want Nodes", s.kind)
	}
	if s.rowIdx != 0 || s.shown[0].Name != "worker-1" {
		t.Errorf("selected row %d, want worker-1", s.rowIdx)
	}
}

type fakeNodeDetailSource struct {
	*fakeSource
	nodeCap model.ClusterCapacity
}

func (f *fakeNodeDetailSource) NodeCapacity(string) (model.ClusterCapacity, bool) {
	return f.nodeCap, true
}

func TestNodeAndWorkloadDetailDrilldownPodsAndCapacity(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	base := d.last()
	podA := model.NewRow(kube.PodsSchema, "default", "web-abc", "Running", now, "1m", "1/1", "0", "worker-1")
	podA.Labels = map[string]string{"app": "web"}
	podB := model.NewRow(kube.PodsSchema, "default", "other-pod", "Running", now, "1m", "1/1", "0", "worker-2")
	podB.Labels = map[string]string{"app": "other"}
	base.byKind = map[string][]model.Row{
		kube.KindNodes: {
			model.NewRowOf("", "worker-1", "Ready", now, nil),
		},
		kube.KindPods: {podA, podB},
		kube.KindDeployments: {
			model.NewRowOf("default", "web", "Available", now, nil),
		},
	}
	s.src = &fakeNodeDetailSource{
		fakeSource: base,
		nodeCap: model.ClusterCapacity{
			CPUAllocatableMillis: 2000,
			CPURequestMillis:     500,
			MemAllocatableBytes:  4 * 1024 * 1024 * 1024,
			MemRequestBytes:      1 * 1024 * 1024 * 1024,
			PodCapacity:          110,
			PodCount:             1,
		},
	}

	// Node detail shows CPU/Memory capacity and only pods scheduled on worker-1.
	s.openView(kube.KindNodes, allNamespaces)
	base.rows = base.byKind[kube.KindNodes]
	base.sent = false
	s.flush()
	s.openRow(0)
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"CAPACITY", "CPU requests", "Pods scheduled: 1 / 110", "PODS ON NODE (1)", "web-abc"} {
		if !tt.HasText(want) {
			t.Errorf("node detail missing %q; texts %q", want, tt.Texts())
		}
	}
	if tt.HasText("other-pod") {
		t.Errorf("node detail leaked pod on another node")
	}

	// Deployment detail with Selector matches podA and excludes podB.
	s.openView(kube.KindDeployments, allNamespaces)
	base.rows = base.byKind[kube.KindDeployments]
	base.sent = false
	s.flush()
	s.openRow(0)
	s.detail.Selector = map[string]string{"app": "web"}
	tt = ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("PODS (1)") || !tt.HasText("web-abc") {
		t.Errorf("deployment detail missing matching pod; texts %q", tt.Texts())
	}
	if tt.HasText("other-pod") {
		t.Errorf("deployment detail leaked non-matching pod")
	}
}

func TestPodDetailRendersInitMountsVolumesAndEnv(t *testing.T) {
	s, _ := testState(t)
	s.openRow(0)
	s.detail.Containers = []model.ContainerDetail{
		{Name: "init-wait", Image: "busybox", State: "Terminated: Completed", Ready: true, Init: true},
		{
			Name:  "app",
			Image: "nginx:1.27",
			State: "Running since 1h",
			Ready: true,
			Mounts: []model.VolumeMountDetail{
				{Name: "cfg", MountPath: "/etc/app", ReadOnly: true},
			},
			EnvRefs: []model.EnvRefDetail{
				{Name: "PORT", Source: "8080"},
				{Name: "DB_PASS", Source: "Secret/db (pass)", Kind: "Secret", RefName: "db"},
			},
		},
	}
	s.detail.Volumes = []model.VolumeDetail{
		{Name: "cfg", Source: "ConfigMap: app-cfg", Kind: "ConfigMap", RefName: "app-cfg"},
	}

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"init-wait", "init", "MOUNTS", "/etc/app (ro)", "ENV", "Secret/db (pass)", "VOLUMES", "ConfigMap: app-cfg"} {
		if !tt.HasText(want) {
			t.Errorf("pod detail drilldown missing %q; texts %q", want, tt.Texts())
		}
	}
}
