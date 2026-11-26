package app

// What a tab means when the window changes cluster: a tab is the window's, not
// the context's, so a tab left watching another cluster's namespace has to be
// pointed somewhere this cluster has. DESIGN §7.7.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xushc/kubelens/internal/kube"
)

// TestSwitchingContextDropsAnotherClustersNamespace opens a tab watching a
// namespace of one cluster, switches to a cluster that has no such namespace,
// and checks the tab is pointed at every namespace rather than at a watch this
// cluster cannot serve.
func TestSwitchingContextDropsAnotherClustersNamespace(t *testing.T) {
	alpha := &fakeSource{namespaces: []string{"team-a", "team-b"}}
	beta := &fakeSource{namespaces: []string{"other"}}
	contexts := []kube.Context{
		{Name: "alpha", Cluster: "alpha", Server: "https://alpha.example", Current: true},
		{Name: "beta", Cluster: "beta", Server: "https://beta.example"},
	}
	s := newState(
		func() ([]kube.Context, string, error) { return contexts, "alpha", nil },
		func(_ context.Context, name string) (Source, error) {
			if name == "beta" {
				return beta, nil
			}
			return alpha, nil
		},
	)
	s.Start()
	waitTable(t, s, 5*time.Second, "the first cluster", func() bool { return s.phase == phaseLive })

	// A tab watching team-a, and a second one watching team-b: the second is
	// hidden when the window changes cluster, which is the tab that used to
	// keep another cluster's namespace.
	s.nsValue, s.nsApplied = "team-a", "team-a"
	s.flush()
	s.openView(kube.KindPods, "team-b")
	if len(s.views) != 2 {
		t.Fatalf("%d tabs, want 2", len(s.views))
	}
	s.selectView(0)
	if s.nsValue != "team-a" {
		t.Fatalf("the tab shows %q, want team-a", s.nsValue)
	}

	s.activate(1)
	if s.active != "beta" {
		t.Fatalf("the window shows %q, want beta", s.active)
	}
	if s.phase != phaseConnecting {
		t.Errorf("phase right after a context change is %v, want connecting", s.phase)
	}
	if !alpha.closed {
		t.Error("the connection to the cluster left behind is still open")
	}
	waitTable(t, s, 5*time.Second, "the second cluster", func() bool { return s.phase == phaseLive })

	for i, v := range s.views {
		if v.nsValue != allNamespaces {
			t.Errorf("tab %d still watches %q, which beta does not have", i, v.nsValue)
		}
	}
	if s.ns != "" {
		t.Errorf("the watch points at namespace %q, want every namespace", s.ns)
	}
	if !strings.Contains(s.status, "does not have") {
		t.Errorf("status %q does not say why the namespace changed", s.status)
	}
}

// TestSwitchingContextKeepsTheConnectedClusterOpen checks the other half: the
// connection to the cluster left behind is closed, rather than kept for a
// window that is not looking at it.
func TestSwitchingContextClosesTheClusterLeftBehind(t *testing.T) {
	first, second := &fakeSource{}, &fakeSource{}
	contexts := []kube.Context{
		{Name: "one", Cluster: "one", Server: "https://one.example", Current: true},
		{Name: "two", Cluster: "two", Server: "https://two.example"},
	}
	s := newState(
		func() ([]kube.Context, string, error) { return contexts, "one", nil },
		func(_ context.Context, name string) (Source, error) {
			if name == "two" {
				return second, nil
			}
			return first, nil
		},
	)
	s.Start()
	waitTable(t, s, 5*time.Second, "the first cluster", func() bool { return s.phase == phaseLive })

	s.activate(1)
	waitTable(t, s, 5*time.Second, "the second cluster", func() bool { return s.phase == phaseLive })
	if !first.closed {
		t.Error("the first cluster's connection outlived the switch")
	}
	if second.closed {
		t.Error("the second cluster's connection was closed while the window looks at it")
	}
	s.Close()
	if !second.closed {
		t.Error("Close left the connection to the cluster open")
	}
}
