package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// fakeSource is a Source the tests feed, so they need no cluster.
type fakeSource struct {
	rows       []model.Row
	sent       bool
	namespaces []string
	ns         string
	closed     bool
}

func (f *fakeSource) Take() ([]model.Row, bool) {
	if f.sent {
		return nil, false
	}
	f.sent = true
	return f.rows, true
}

func (f *fakeSource) SetNamespace(ns string) { f.ns = ns }
func (f *fakeSource) Namespaces() []string   { return f.namespaces }
func (f *fakeSource) Synced() bool           { return true }
func (f *fakeSource) Close() error           { f.closed = true; return nil }

// dialer records what it was asked for and answers with a fresh source, as the
// real dialler answers with a fresh connection.
type dialer struct {
	mu      sync.Mutex
	names   []string
	sources []*fakeSource
	err     error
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
		return model.Row{
			Namespace: namespace,
			Name:      name,
			Status:    status,
			Created:   time.Now().Add(-time.Hour),
			Values: map[string]string{
				model.KeyName:      name,
				model.KeyNamespace: namespace,
				model.KeyReady:     ready,
				model.KeyStatus:    status,
				model.KeyRestarts:  restarts,
				model.KeyAge:       "1h",
				model.KeyNode:      node,
			},
		}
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
