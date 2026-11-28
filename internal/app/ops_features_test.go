package app

import (
	"context"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

type fakeLiveMetricsSource struct {
	*fakeSource
	snap model.ClusterMetricsSnapshot
}

func (f *fakeLiveMetricsSource) LiveMetrics(context.Context) (model.ClusterMetricsSnapshot, error) {
	return f.snap, nil
}

func TestLiveMetricsColumnsDetailAndOverviewFallback(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	base := d.last()
	base.byKind = map[string][]model.Row{
		kube.KindNodes: {model.NewRowOf("", "worker-1", "Ready", now, nil)},
		kube.KindPods:  {model.NewRowOf("default", "api-7d9f2c-2kx", "Running", now, nil)},
	}
	s.src = &fakeLiveMetricsSource{
		fakeSource: base,
		snap: model.ClusterMetricsSnapshot{
			Available: true,
			Nodes: map[string]model.ResourceUsage{
				"worker-1": {CPUMillis: 250, MemBytes: 512 * 1024 * 1024},
			},
			Pods: map[string]model.ResourceUsage{
				"default/api-7d9f2c-2kx": {CPUMillis: 150, MemBytes: 192 * 1024 * 1024},
			},
		},
	}
	s.prometheus, s.settingsProm, s.prom = "", "", nil

	s.tickLiveMetrics()
	waitState(t, s, "live metrics snapshot", func() bool { return s.liveMetrics.Available && !s.liveBusy })
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("150m") || !tt.HasText("192Mi") {
		t.Fatalf("Pods table missing live CPU/Memory columns; texts %q", tt.Texts())
	}

	s.openRow(0)
	tt.Frame()
	if !tt.HasText("Live CPU") || !tt.HasText("Live Memory") {
		t.Fatalf("Pod detail missing Live CPU/Memory fields; texts %q", tt.Texts())
	}

	// Cluster Overview without Prometheus uses live node totals in Donut cards.
	s.openView(kindClusterOverview, allNamespaces)
	tt.Frame()
	if !tt.HasText("0.250 cores") || !tt.HasText("512.0 MiB") {
		t.Fatalf("Overview Donut cards missing Metrics Server usage fallback; texts %q", tt.Texts())
	}
}

type fakeOpsSource struct {
	*fakeSource
	mu         sync.Mutex
	suspended  []bool
	evicted    []string
	nodeShells []string
	cleaned    []string
	debugged   []string
	execs      []kube.ExecOptions
	pods       []string
}

func (f *fakeOpsSource) SetCronJobSuspended(_ context.Context, _, _ string, suspend bool) error {
	f.mu.Lock()
	f.suspended = append(f.suspended, suspend)
	f.mu.Unlock()
	return nil
}

func (f *fakeOpsSource) EvictPod(_ context.Context, ns, name string) error {
	f.mu.Lock()
	f.evicted = append(f.evicted, ns+"/"+name)
	f.mu.Unlock()
	return nil
}

func (f *fakeOpsSource) StartNodeShell(_ context.Context, node, _ string) (kube.NodeShellTarget, error) {
	f.mu.Lock()
	f.nodeShells = append(f.nodeShells, node)
	f.mu.Unlock()
	return kube.NodeShellTarget{
		Namespace: "kube-system",
		Pod:       "kubelens-node-shell-test",
		Container: "shell",
		Command:   []string{"nsenter", "--target", "1", "--", "sh"},
	}, nil
}

func (f *fakeOpsSource) CleanupNodeShell(_ context.Context, ns, pod string) error {
	f.mu.Lock()
	f.cleaned = append(f.cleaned, ns+"/"+pod)
	f.mu.Unlock()
	return nil
}

func (f *fakeOpsSource) StartDebugContainer(_ context.Context, ns, pod, target, image string) (string, error) {
	f.mu.Lock()
	f.debugged = append(f.debugged, ns+"/"+pod+"/"+target+":"+image)
	f.mu.Unlock()
	return "debugger-1", nil
}

func (f *fakeOpsSource) Exec(_ context.Context, o kube.ExecOptions) (kube.Session, error) {
	f.mu.Lock()
	f.execs = append(f.execs, o)
	f.mu.Unlock()
	return newFakeSession(), nil
}

func (f *fakeOpsSource) PodContainers(context.Context, string, string) ([]kube.Container, error) {
	return []kube.Container{{Name: "app"}}, nil
}

func (f *fakeOpsSource) WorkloadPods(context.Context, string, string, string) ([]string, error) {
	return f.pods, nil
}

func (f *fakeOpsSource) OpenLogs(_ context.Context, o kube.LogOptions) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("2026-11-28T00:00:01Z hello from " + o.Pod + "\n")), nil
}

func (f *fakeOpsSource) Detail(namespace, name string) (model.Detail, bool) {
	if d, ok := f.fakeSource.Detail(namespace, name); ok {
		return d, true
	}
	for _, row := range f.byKind[f.kind] {
		if row.Namespace != namespace || row.Name != name {
			continue
		}
		return model.Detail{
			Kind:      strings.TrimSuffix(f.kind, "s"),
			Namespace: row.Namespace,
			Name:      row.Name,
			Status:    row.Status,
			Age:       row.Value(model.KeyAge),
			Created:   row.Created,
			Fields: []model.Label{
				{Name: "Suspend", Value: row.Value(model.KeySuspend)},
			},
			Containers: []model.ContainerDetail{{
				Name: "app", Image: "ghcr.io/example/app:1", State: "Running", Ready: true,
			}},
		}, true
	}
	return model.Detail{}, false
}

func TestCronJobSuspendPodEvictNodeShellAndDebug(t *testing.T) {
	s, d := testState(t)
	useFakeTerminalScreen(t)
	now := time.Now()
	base := d.last()
	base.byKind = map[string][]model.Row{
		kube.KindPods: {
			model.NewRowOf("default", "api-1", "Running", now, nil),
		},
		kube.KindCronJobs: {
			model.NewRowOf("default", "nightly", "Active", now, map[string]string{model.KeySuspend: "false"}),
		},
		kube.KindNodes: {
			model.NewRowOf("", "worker-1", "Ready", now, nil),
		},
	}
	ops := &fakeOpsSource{fakeSource: base}
	s.src = ops

	// 1. Pod Evict & Ephemeral Debug Container
	base.sent = false
	s.setKind(kube.KindPods)
	s.flush()
	s.openRow(0)
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("Evict"); err != nil {
		t.Fatalf("click Evict: %v", err)
	}
	tt.Frame()
	if s.confirm != confirmEvict {
		t.Fatalf("expected confirmEvict, got %v", s.confirm)
	}
	if err := tt.Click("Evict pod"); err != nil {
		t.Fatalf("confirm Evict: %v", err)
	}
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	tt.Frame()
	ops.mu.Lock()
	evictCount := len(ops.evicted)
	ops.mu.Unlock()
	if evictCount != 1 {
		t.Fatalf("evictCount = %d, want 1", evictCount)
	}

	if err := tt.Click("Debug"); err != nil {
		t.Fatalf("click Debug: %v", err)
	}
	tt.Frame()
	if s.confirm != confirmDebug {
		t.Fatalf("expected confirmDebug, got %v", s.confirm)
	}
	if err := tt.Click("Start debug shell"); err != nil {
		t.Fatalf("click Start debug shell: %v", err)
	}
	waitState(t, s, "debug container exec", func() bool {
		ops.mu.Lock()
		defer ops.mu.Unlock()
		return len(ops.debugged) == 1 && len(ops.execs) == 1
	})
	if ops.execs[0].Container != "debugger-1" {
		t.Fatalf("debug exec container = %q, want debugger-1", ops.execs[0].Container)
	}

	// 2. CronJob Suspend
	base.sent = false
	s.openView(kube.KindCronJobs, allNamespaces)
	s.flush()
	s.openRow(0)
	tt.Frame()
	if !tt.HasText("Suspend") {
		t.Fatalf("CronJob detail missing Suspend button; texts %q", tt.Texts())
	}
	s.askSuspend()
	tt.Frame()
	if err := tt.Click("Suspend CronJob"); err != nil {
		t.Fatalf("confirm Suspend: %v", err)
	}
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	tt.Frame()
	ops.mu.Lock()
	suspendCount := len(ops.suspended)
	suspended := suspendCount > 0 && ops.suspended[0]
	ops.mu.Unlock()
	if !suspended {
		t.Fatalf("expected cronjob suspended, count=%d", suspendCount)
	}

	// 3. Node Shell opens & cleans up helper pod on tab close
	base.sent = false
	s.openView(kube.KindNodes, allNamespaces)
	s.flush()
	s.openRow(0)
	tt.Frame()
	if err := tt.Click("Node shell"); err != nil {
		t.Fatalf("click Node shell: %v", err)
	}
	waitState(t, s, "node shell opened", func() bool {
		ops.mu.Lock()
		defer ops.mu.Unlock()
		return len(ops.nodeShells) == 1 && len(ops.execs) == 2
	})
	nodeTabIdx := len(s.tabs) - 1
	if got := s.tabs[nodeTabIdx].tabLabel(); got != "Node shell · worker-1" {
		t.Fatalf("node shell label = %q, want Node shell · worker-1", got)
	}
	s.closeTab(nodeTabIdx)
	waitState(t, s, "node shell cleanup", func() bool {
		ops.mu.Lock()
		defer ops.mu.Unlock()
		return len(ops.cleaned) == 1
	})
}

func TestWorkloadAggregatedLogsStreamsMultiplePods(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	base := d.last()
	base.byKind = map[string][]model.Row{
		kube.KindDeployments: {model.NewRowOf("default", "web", "Available", now, nil)},
	}
	ops := &fakeOpsSource{fakeSource: base, pods: []string{"web-1", "web-2"}}
	s.src = ops

	base.sent = false
	s.openView(kube.KindDeployments, allNamespaces)
	s.flush()
	s.rowIdx = 0
	s.openWorkloadLogsSelected()
	if len(s.tabs) != 1 || s.tabs[0].tabLabel() != "Logs · web" {
		t.Fatalf("unexpected workload log tab: %+v", s.tabs)
	}
	tab := s.tabs[0].(*logTab)
	waitState(t, s, "workload logs lines", func() bool {
		s.flush()
		return len(tab.lines) >= 2
	})
	joined := strings.Join(tab.lines, "\n")
	if !strings.Contains(joined, "[web-1] hello from web-1") || !strings.Contains(joined, "[web-2] hello from web-2") {
		t.Fatalf("workload logs missing pod-prefixed lines:\n%s", joined)
	}
}

func TestPortForwardingPageSavesPersistsAndStartsRule(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)

	s := settingsState(t)
	s.loadSettings()
	s.phase = phaseLive
	s.openView(kindPortForwards, allNamespaces)
	s.pfDraftTarget = "svc/default/api"
	s.pfDraftRemote = "8080"
	s.pfDraftLocal = "18080"

	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("Save rule"); err != nil {
		t.Fatalf("click Save rule: %v", err)
	}
	tt.Frame()
	if !tt.HasText("svc/default/api:8080") || !tt.HasText("127.0.0.1:18080") {
		t.Fatalf("Port Forwarding page missing saved rule; texts %q", tt.Texts())
	}
	s.Close()

	reloaded := settingsState(t)
	reloaded.loadSettings()
	defer reloaded.Close()
	if len(reloaded.savedForwards) != 1 || reloaded.savedForwards[0].Target != "svc/default/api" {
		t.Fatalf("savedForwards after restart = %+v, want svc/default/api", reloaded.savedForwards)
	}
	if !slices.Contains(kindNames(reloaded), kindPortForwards) {
		t.Fatalf("catalog missing %q", kindPortForwards)
	}
}
