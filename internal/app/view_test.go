package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// fakeSource is a Source the tests feed, so they need no cluster.
type fakeSource struct {
	rows       []model.Row
	sent       bool
	namespaces []string
	ns         string
	kind       string
	closed     bool
	kinds      []kube.Kind // the kinds the cluster defines, for discovery
	// containers is what PodContainers answers, for the requests and limits a
	// metrics page draws its reference lines at.
	containers []kube.Container
	// The rollout a deployment's history reads, and what the window asked of it.
	mu         sync.Mutex
	rollout    kube.Rollout
	rolloutErr error
	rolledBack []int
	pausedTo   []bool
	// byKind is what a watch for another kind holds, for the pane on the other
	// side of a split: the fake cluster serves the kinds a test gives it.
	byKind map[string][]model.Row
	// warmed are the (kind, namespace) watches the window asked to keep open.
	warmed []string
}

// PodContainers answers the containers the test gave the source.
func (f *fakeSource) PodContainers(_ context.Context, namespace, pod string) ([]kube.Container, error) {
	return f.containers, nil
}

// The rollout the test gives the source: what reading a deployment's history
// answers, and what a rollback and a pause were asked for.
func (f *fakeSource) Revisions(_ context.Context, namespace, name string) (kube.Rollout, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rolloutErr != nil {
		return kube.Rollout{}, f.rolloutErr
	}
	return f.rollout, nil
}

func (f *fakeSource) Rollback(_ context.Context, namespace, name string, revision int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rolloutErr != nil {
		return f.rolloutErr
	}
	f.rolledBack = append(f.rolledBack, revision)
	return nil
}

func (f *fakeSource) SetPaused(_ context.Context, namespace, name string, paused bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rolloutErr != nil {
		return f.rolloutErr
	}
	f.pausedTo = append(f.pausedTo, paused)
	return nil
}

// rolloutCalls is what the window asked of the deployment's rollout.
func (f *fakeSource) rolloutCalls() (rolledBack []int, pausedTo []bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.rolledBack...), append([]bool(nil), f.pausedTo...)
}

// Kinds answers with the kinds the test's cluster defines.
func (f *fakeSource) Kinds() []kube.Kind { return f.kinds }

func (f *fakeSource) Take() ([]model.Row, bool) {
	if f.sent {
		return nil, false
	}
	f.sent = true
	if rows, ok := f.byKind[f.kind]; ok {
		return rows, true
	}
	return f.rows, true
}

// TakeOf answers a split pane's kind from byKind.
func (f *fakeSource) TakeOf(kind, namespace string) ([]model.Row, bool) {
	rows, ok := f.byKind[kind]
	if !ok {
		return nil, false
	}
	return rows, true
}

// Warm records that the window asked this watch to stay open.
func (f *fakeSource) Warm(kind, namespace string) bool {
	f.warmed = append(f.warmed, kind+"/"+namespace)
	return true
}

func (f *fakeSource) SetKind(kind string)    { f.kind = kind }
func (f *fakeSource) SetNamespace(ns string) { f.ns = ns }
func (f *fakeSource) Namespaces() []string   { return f.namespaces }
func (f *fakeSource) Synced() bool           { return true }
func (f *fakeSource) Close() error           { f.closed = true; return nil }

// Detail answers the panel with a detail built from the row it holds.
func (f *fakeSource) Detail(namespace, name string) (model.Detail, bool) {
	for _, row := range f.rows {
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
				{Name: "Ready", Value: row.Value(model.KeyReady)},
				{Name: "Node", Value: row.Value(model.KeyNode)},
				{Name: "Pod IP", Value: "10.0.1.7"},
			},
			Containers: []model.ContainerDetail{{
				Name: "app", Image: "ghcr.io/example/app:1", State: "Running since 1h", Ready: true,
			}},
			Conditions: []model.ConditionDetail{{Type: "Ready", Status: "True"}},
			Labels:     []model.Label{{Name: "app", Value: row.Name}},
			YAML:       "apiVersion: v1\nkind: Pod\nmetadata:\n  name: " + row.Name + "\n",
		}, true
	}
	return model.Detail{}, false
}

// dialer records what it was asked for and answers with a fresh source, as the
// real dialler answers with a fresh connection.
type dialer struct {
	mu      sync.Mutex
	names   []string
	sources []*fakeSource
	err     error
	kinds   []kube.Kind
}

func (d *dialer) connect(_ context.Context, name string) (Source, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.names = append(d.names, name)
	if d.err != nil {
		return nil, d.err
	}
	src := &fakeSource{
		rows:       testPods(),
		namespaces: []string{"default", "kube-system"},
		kinds:      d.kinds,
	}
	d.sources = append(d.sources, src)
	return src, nil
}

func (d *dialer) called() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.names...)
}

func (d *dialer) last() *fakeSource {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.sources) == 0 {
		return nil
	}
	return d.sources[len(d.sources)-1]
}

func testPods() []model.Row {
	pod := func(namespace, name, status, ready, restarts, node string) model.Row {
		return model.NewRow(kube.PodsSchema, namespace, name, status, time.Now().Add(-time.Hour),
			"1h", ready, restarts, node,
		)
	}
	return []model.Row{
		pod("default", "api-7d9f2c-2kx", "Running", "2/2", "0", "worker-1"),
		pod("default", "api-7d9f2c-9xq", "CrashLoopBackOff", "1/2", "7", "worker-3"),
		pod("kube-system", "coredns-5c8f", "Running", "1/1", "2", "worker-2"),
	}
}

// testState is a state with a fixed kubeconfig and a fake cluster, connected
// and live.
func testState(t *testing.T) (*State, *dialer) {
	t.Helper()
	d := &dialer{}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{
			{Name: "dev", Cluster: "dev", Server: "https://dev.example.com"},
			{Name: "prod", Cluster: "prod", Server: "https://prod.example.com", Current: true},
		}, "prod", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	return s, d
}

// waitLive flushes what the background brought until the cluster answers.
func waitLive(t *testing.T, s *State) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.phase == phaseLive {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("state did not connect: phase %v, error %q", s.phase, s.connErr)
}

func TestViewShowsPodsOfTheActiveContext(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1280, 800)

	for _, want := range []string{"Kubelens", "dev", "prod", "api-7d9f2c-2kx", "CrashLoopBackOff", "live"} {
		if !tt.HasText(want) {
			t.Errorf("view has no %q; texts %q", want, tt.Texts())
		}
	}
	if s.active != "prod" {
		t.Errorf("active context %q, want prod", s.active)
	}
	if s.ns != "" {
		t.Errorf("watched namespace %q, want every namespace", s.ns)
	}
}

func TestClickingAnotherContextConnectsToIt(t *testing.T) {
	s, d := testState(t)
	tt := ui.NewTester(s.View, 1280, 800)

	if err := tt.Click("dev"); err != nil {
		t.Fatal(err)
	}
	waitLive(t, s)
	if s.active != "dev" {
		t.Errorf("active context %q after clicking dev, want dev", s.active)
	}
	if got := d.called(); len(got) != 2 || got[0] != "prod" || got[1] != "dev" {
		t.Errorf("connected to %v, want prod then dev", got)
	}
}

func TestKubeconfigErrorIsShown(t *testing.T) {
	s := newState(func() ([]kube.Context, string, error) {
		return nil, "", errors.New("no kubeconfig found")
	}, (&dialer{}).connect)
	tt := ui.NewTester(s.View, 1280, 800)

	if !tt.HasText("no kubeconfig found") {
		t.Errorf("view does not show the kubeconfig error; texts %q", tt.Texts())
	}
	if s.phase != phaseNoContext {
		t.Errorf("phase %v with no kubeconfig, want phaseNoContext", s.phase)
	}
}

func TestConnectionErrorOffersARetry(t *testing.T) {
	d := &dialer{err: errors.New("dial tcp 10.0.0.1:6443: connect: connection refused")}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "prod", Cluster: "prod"}}, "prod", nil
	}, d.connect)
	s.Start()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && s.phase != phaseError; {
		s.flush()
		time.Sleep(time.Millisecond)
	}

	tt := ui.NewTester(s.View, 1280, 800)
	for _, want := range []string{"Could not reach prod", "connection refused", "Try again"} {
		if !tt.HasText(want) {
			t.Errorf("error state has no %q; texts %q", want, tt.Texts())
		}
	}
}

func TestSearchFiltersPods(t *testing.T) {
	s, _ := testState(t)
	s.query = "coredns"
	s.flush()

	if len(s.shown) != 1 || s.shown[0].Name != "coredns-5c8f" {
		t.Fatalf("shown %v with the coredns filter, want only coredns", s.shown)
	}
	tt := ui.NewTester(s.View, 1280, 800)
	if !tt.HasText("coredns-5c8f") || tt.HasText("api-7d9f2c-2kx") {
		t.Errorf("filtered table shows the wrong rows; texts %q", tt.Texts())
	}
}

func TestNamespaceChoiceNarrowsTheWatch(t *testing.T) {
	s, d := testState(t)
	s.nsValue = "kube-system"
	s.flush()

	src := d.last()
	if src == nil {
		t.Fatal("no source was dialled")
	}
	if src.ns != "kube-system" {
		t.Fatalf("source watches %q, want kube-system", src.ns)
	}
	if s.ns != "kube-system" || len(s.rows) != 0 {
		t.Errorf("state ns %q rows %d, want kube-system with the old rows dropped", s.ns, len(s.rows))
	}
}

func TestSortingByRestartsDescending(t *testing.T) {
	s, _ := testState(t)
	s.sortOrder = ui.SortOrder{Column: model.KeyRestarts, Descending: true}
	s.flush()

	if len(s.shown) != 3 {
		t.Fatalf("shown %d rows, want 3", len(s.shown))
	}
	if s.shown[0].Name != "api-7d9f2c-9xq" {
		t.Errorf("first row %q sorted by restarts descending, want the pod with 7 restarts", s.shown[0].Name)
	}
}

func TestEmptyTableSaysWhy(t *testing.T) {
	d := &dialer{}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "prod", Cluster: "prod"}}, "prod", nil
	}, func(ctx context.Context, name string) (Source, error) {
		src, err := d.connect(ctx, name)
		if err == nil {
			src.(*fakeSource).rows = nil
		}
		return src, err
	})
	s.Start()
	waitLive(t, s)

	tt := ui.NewTester(s.View, 1280, 800)
	if !tt.HasText("No pods here") {
		t.Errorf("empty table says nothing about why; texts %q", tt.Texts())
	}
}

// openFirstDetail chooses the first row with a click and opens it with Enter,
// as the window does: a single click only chooses.
func openFirstDetail(t *testing.T, s *State, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if !s.detailOpen {
		t.Fatalf("Enter did not open the detail panel; texts %q", tt.Texts())
	}
}

func TestDetailPanelOpensOnEnter(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1280, 800)
	openFirstDetail(t, s, tt)

	for _, want := range []string{"Overview", "YAML", "CONTAINERS", "ghcr.io/example/app:1", "10.0.1.7", "Ready"} {
		if !tt.HasText(want) {
			t.Errorf("detail panel has no %q; texts %q", want, tt.Texts())
		}
	}
	if !strings.Contains(s.yaml.Buffer.String(), "kind: Pod") {
		t.Errorf("YAML buffer holds %q, want the pod's YAML", s.yaml.Buffer.String())
	}
}

func TestEscapeClosesTheDetailPanel(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1280, 800)
	openFirstDetail(t, s, tt)

	tt.Key(0, ui.KeyEscape)
	if s.detailOpen {
		t.Error("Escape left the detail panel open")
	}
}

func TestHotbarPinsAndAppliesNamespaces(t *testing.T) {
	s, d := testState(t)
	if len(s.currentPins()) != 1 {
		t.Fatalf("%d pins at start, want the default one", len(s.currentPins()))
	}

	s.nsValue = "kube-system"
	s.flush()
	s.pinCurrent()
	if len(s.currentPins()) != 2 {
		t.Fatalf("%d pins after pinning, want 2", len(s.currentPins()))
	}
	s.pinCurrent() // the same pin twice stays one
	if len(s.currentPins()) != 2 {
		t.Errorf("%d pins after pinning twice, want 2", len(s.currentPins()))
	}

	s.nsValue = allNamespaces
	s.flush()
	s.applyPin(1)
	s.flush()
	if s.nsValue != "kube-system" {
		t.Errorf("filter %q after applying the pin, want kube-system", s.nsValue)
	}
	if src := d.last(); src == nil || src.ns != "kube-system" {
		t.Errorf("source watches %v, want kube-system", src)
	}
}

func TestColumnMenuHidesAColumn(t *testing.T) {
	s, _ := testState(t)
	s.sortOrder = ui.SortOrder{Column: model.KeyNode}
	s.toggleColumn(model.KeyNode)

	if s.sortOrder.Column != model.KeyName {
		t.Errorf("sort column %q after hiding it, want name", s.sortOrder.Column)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if tt.HasText("worker-1") {
		t.Errorf("hidden node column still shows a node; texts %q", tt.Texts())
	}
	for _, column := range s.columns() {
		if column.ID == model.KeyNode {
			t.Error("columns still hold the hidden node column")
		}
	}
}

// TestSwitchingKindChangesTheTable walks the catalog, as a click in the sidebar
// does, and checks that the watch, the rows and the columns follow.
func TestSwitchingKindChangesTheTable(t *testing.T) {
	s, d := testState(t)
	expandCatalog(s)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.Click("Deployments"); err != nil {
		t.Fatal(err)
	}
	if s.kind != kube.KindDeployments {
		t.Fatalf("kind %q after clicking Deployments, want Deployments", s.kind)
	}
	src := d.last()
	if src == nil || src.kind != kube.KindDeployments {
		t.Fatalf("source watches %v, want deployments", src)
	}
	if len(s.shown) != 0 {
		t.Errorf("%d rows kept from the kind left behind, want none", len(s.shown))
	}

	// The new watch lists, and the table is of the new kind.
	src.sent = false
	s.flush()
	if len(s.shown) == 0 {
		t.Fatal("no rows after the deployment watch listed")
	}
	columns := s.columns()
	ids := make([]string, 0, len(columns))
	for _, column := range columns {
		ids = append(ids, column.ID)
	}
	if !slices.Contains(ids, model.KeyReadyReplicas) {
		t.Errorf("deployment columns %v, want a ready-replicas column", ids)
	}
	if slices.Contains(ids, model.KeyRestarts) {
		t.Errorf("deployment columns %v still hold the pod's restart column", ids)
	}
}

func TestEventsSortByWhenTheyHappened(t *testing.T) {
	s, _ := testState(t)
	s.setKind(kube.KindEvents)

	if s.sortOrder.Column != model.KeyAge {
		t.Errorf("events sort by %q, want the age column", s.sortOrder.Column)
	}
}

func TestClusterScopedKindDropsTheNamespaceColumn(t *testing.T) {
	s, _ := testState(t)
	s.setKind(kube.KindNodes)

	if !s.clusterScoped() {
		t.Error("nodes should be cluster-scoped")
	}
	if s.showNamespaceColumn() {
		t.Error("nodes show no namespace column")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("cluster-wide") {
		t.Errorf("filter bar does not say the kind is cluster-wide; texts %q", tt.Texts())
	}
}

func TestDetailPanelShowsAnotherKindsFields(t *testing.T) {
	s, _ := testState(t)
	s.setKind(kube.KindDeployments)
	src := s.src.(*fakeSource)
	src.sent = false
	s.flush()
	if len(s.shown) == 0 {
		t.Fatal("no rows to open")
	}
	s.rowIdx = 0
	s.openDetail()

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Overview", "YAML", "Deployment", "CONTAINERS", "CONDITIONS"} {
		if !tt.HasText(want) {
			t.Errorf("detail panel has no %q; texts %q", want, tt.Texts())
		}
	}
}

// gatewayKind is a kind a cluster defines, as discovery brings it in.
func gatewayKind() kube.Kind {
	return kube.Kind{
		Name:     "Gateways",
		Group:    "gateway.solo.io",
		Dynamic:  true,
		Resource: schema.GroupVersionResource{Group: "gateway.solo.io", Version: "v1", Resource: "gateways"},
		Columns: []kube.Column{
			{Name: "Name", Type: kube.ColumnString, JSONPath: ".metadata.name"},
			{Name: "Status", Type: kube.ColumnString, JSONPath: ".status.status"},
			{Name: "Listeners", Type: kube.ColumnInteger, JSONPath: ".spec.listeners", Priority: 1},
		},
	}
}

func TestDiscoveryAddsTheClustersOwnKinds(t *testing.T) {
	d := &dialer{kinds: []kube.Kind{gatewayKind()}}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	if _, ok := s.kindInfo("Gateways"); !ok {
		t.Fatalf("the catalog has no Gateways: %v", kindNames(s))
	}
	found := false
	for _, group := range s.groups {
		if group.name == "gateway.solo.io" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no heading for the cluster's API group: %+v", s.groups)
	}

	// The kind browses: its table is the one the cluster declares, and the
	// column it marks as extra starts hidden.
	s.setKind("Gateways")
	if got := s.src.(*fakeSource).kind; got != "Gateways" {
		t.Fatalf("the watch was pointed at %q", got)
	}
	ids := make([]string, 0, 4)
	for _, column := range s.columns() {
		ids = append(ids, column.ID)
	}
	if !slices.Contains(ids, model.KeyName) || !slices.Contains(ids, model.KeyStatus) || !slices.Contains(ids, model.KeyAge) {
		t.Fatalf("gateway columns: %v", ids)
	}
	if slices.Contains(ids, "col:listeners") {
		t.Fatalf("a wide-only column shows by default: %v", ids)
	}
	s.toggleColumn("col:listeners")
	shown := make([]string, 0, 5)
	for _, column := range s.columns() {
		shown = append(shown, column.ID)
	}
	if !slices.Contains(shown, "col:listeners") {
		t.Fatalf("the column menu cannot show a wide column: %v", shown)
	}
}

func TestMultiNamespaceSelectionFiltersRows(t *testing.T) {
	s, d := testState(t)
	s.nsOptions = []string{allNamespaces, "default", "kube-system", "zadig"}
	rows := []model.Row{
		model.NewRow(kube.PodsSchema, "default", "pod-a", "Running", time.Now()),
		model.NewRow(kube.PodsSchema, "kube-system", "coredns", "Running", time.Now()),
		model.NewRow(kube.PodsSchema, "zadig", "aslan", "Pending", time.Now()),
	}
	s.src.(*fakeSource).rows = rows
	s.rows = rows
	s.rowsDirty = true
	s.flush()

	// Select first namespace -> narrows watch directly to "default".
	s.toggleNamespace("default")
	s.flush()
	if got := d.last().ns; got != "default" {
		t.Fatalf("single toggle watched %q, want default", got)
	}

	// Add second namespace -> watches cluster-wide ("") and filters shown rows to both.
	s.toggleNamespace("zadig")
	s.flush()
	if got := d.last().ns; got != "" {
		t.Fatalf("multi toggle watched %q, want cluster-wide empty", got)
	}
	if s.namespaceDropdownLabel() != "2 namespaces" {
		t.Fatalf("dropdown label %q, want 2 namespaces", s.namespaceDropdownLabel())
	}
	s.src.(*fakeSource).rows = rows
	s.rows = rows
	s.rowsDirty = true
	s.refresh()
	if len(s.shown) != 2 {
		t.Fatalf("shown %d rows across 2 namespaces, want 2", len(s.shown))
	}
	for _, r := range s.shown {
		if r.Namespace == "kube-system" {
			t.Fatalf("unexpected row from unselected namespace: %+v", r)
		}
	}

	// Reset via All namespaces.
	s.toggleNamespace(allNamespaces)
	s.flush()
	if s.nsValue != allNamespaces || len(s.nsMulti) != 0 {
		t.Fatalf("after All namespaces: nsValue=%q nsMulti=%v", s.nsValue, s.nsMulti)
	}
}

func TestLabelAndStatusFilters(t *testing.T) {
	s, _ := testState(t)
	r1 := model.NewRow(kube.PodsSchema, "default", "api-1", "Running", time.Now())
	r1.Labels = map[string]string{"app": "api", "tier": "backend"}
	r2 := model.NewRow(kube.PodsSchema, "default", "web-1", "CrashLoopBackOff", time.Now())
	r2.Labels = map[string]string{"app": "web", "tier": "frontend"}
	s.rows = []model.Row{r1, r2}
	s.rowsDirty = true
	s.refresh()

	s.query = "app=web"
	s.refresh()
	if len(s.shown) != 1 || s.shown[0].Name != "web-1" {
		t.Fatalf("label filter app=web got %v, want web-1", s.shown)
	}

	s.query = "l:tier=backend"
	s.refresh()
	if len(s.shown) != 1 || s.shown[0].Name != "api-1" {
		t.Fatalf("label filter l:tier=backend got %v, want api-1", s.shown)
	}

	s.query = ""
	s.statusFilter = "CrashLoopBackOff"
	s.refresh()
	if len(s.shown) != 1 || s.shown[0].Name != "web-1" {
		t.Fatalf("statusFilter CrashLoopBackOff got %v, want web-1", s.shown)
	}
}
