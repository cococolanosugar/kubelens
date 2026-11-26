package app

// Ten contexts, a window that visits all of them, and what that costs: the
// DESIGN §10.3 number, against the cluster the kubeconfig points at.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterTenContexts -v
//
// The ten contexts all point at the same API server, because this machine has
// one cluster: it measures the window's own behaviour (connection churn, what
// a tab means across a switch, the watch pool), not ten clusters' bandwidth.

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/xushc/kubelens/internal/kube"
)

// tenContexts is how many contexts this file opens, the number M4's acceptance
// asks a window to hold.
const tenContexts = 10

// writeTenContexts writes a kubeconfig of ten contexts pointing at the cluster
// the user's own kubeconfig points at, and points KUBECONFIG at it.
func writeTenContexts(t *testing.T) {
	t.Helper()
	raw, err := clientcmd.NewDefaultClientConfigLoadingRules().Load()
	if err != nil {
		t.Fatalf("read the kubeconfig: %v", err)
	}
	current, ok := raw.Contexts[raw.CurrentContext]
	if !ok {
		t.Fatalf("the kubeconfig has no current context")
	}
	cluster, ok := raw.Clusters[current.Cluster]
	if !ok {
		t.Fatalf("the kubeconfig has no cluster %q", current.Cluster)
	}
	user := raw.AuthInfos[current.AuthInfo]

	cfg := clientcmdapi.NewConfig()
	cfg.Clusters["kubelens"] = cluster
	cfg.AuthInfos["kubelens"] = user
	for i := 0; i < tenContexts; i++ {
		cfg.Contexts[fmt.Sprintf("ctx-%d", i)] = &clientcmdapi.Context{
			Cluster:  "kubelens",
			AuthInfo: "kubelens",
		}
	}
	cfg.CurrentContext = "ctx-0"
	path := filepath.Join(t.TempDir(), "config")
	if err := clientcmd.WriteToFile(*cfg, path); err != nil {
		t.Fatalf("write the ten-context kubeconfig: %v", err)
	}
	t.Setenv("KUBECONFIG", path)
}

// watchesOf is how many watches the window's connection holds, -1 for a source
// that does not say.
func watchesOf(s *State) int {
	if w, ok := s.src.(interface{ Watches() int }); ok {
		return w.Watches()
	}
	return -1
}

// settled waits for the goroutines a change of cluster leaves behind to end,
// and returns how many are left.
func settled(t *testing.T) int {
	t.Helper()
	last := -1
	for i := 0; i < 40; i++ {
		runtime.GC()
		n := runtime.NumGoroutine()
		if n == last && i > 1 {
			return n
		}
		last = n
		time.Sleep(150 * time.Millisecond)
	}
	return last
}

// TestRealClusterTenContexts visits ten contexts and checks what the window
// costs doing it: no connection outlives its context, the watch pool stays
// bounded, and coming back to a context dials it again rather than pretending
// to have cached it.
func TestRealClusterTenContexts(t *testing.T) {
	realClusterSkip(t)
	writeTenContexts(t)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 60*time.Second)
	if len(s.contexts) != tenContexts {
		t.Fatalf("%d contexts in the test's kubeconfig, want %d", len(s.contexts), tenContexts)
	}

	baseline := settled(t)
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	var worst time.Duration
	for i := 1; i < tenContexts; i++ {
		name := fmt.Sprintf("ctx-%d", i)
		at := time.Now()
		s.activate(i)
		if s.active != name {
			t.Fatalf("the window opened %q, want %s", s.active, name)
		}
		// A change of context drops the rows of the one left behind before it
		// asks the new cluster for its own.
		if len(s.rows) != 0 && s.views[0].kind != kindHelm {
			t.Errorf("%d rows of %s still in the table after opening %s", len(s.rows), s.contexts[i-1].Name, name)
		}
		waitSynced(t, s, 60*time.Second)
		d := time.Since(at)
		if d > worst {
			worst = d
		}
		t.Logf("%s live in %.0fms, %d watches, %d goroutines", name, ms(d), watchesOf(s), runtime.NumGoroutine())
	}

	afterG := settled(t)
	var afterMem runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&afterMem)
	t.Logf("after %d contexts: goroutines %d → %d, heap %d KiB → %d KiB, slowest switch %.0fms",
		tenContexts-1, baseline, afterG, before.HeapAlloc/1024, afterMem.HeapAlloc/1024, ms(worst))
	// The goroutines of a closed connection (its informers, its transport's
	// read and write loops) go when the connection does: a window that visits
	// ten contexts must not carry nine of them.
	if afterG > baseline+20 {
		t.Errorf("%d goroutines after visiting %d contexts, was %d before: a connection outlived its context",
			afterG, tenContexts, baseline)
	}

	// Back to the first: a context is dialled again, there is no cache of
	// another cluster's connection to come back to.
	s.activate(0)
	if s.phase != phaseConnecting {
		t.Errorf("coming back to ctx-0 left the window in phase %v, want connecting: it reused a connection", s.phase)
	}
	waitSynced(t, s, 60*time.Second)
	t.Logf("back on ctx-0, %d watches", watchesOf(s))

	// One context's watch pool stays bounded while the window visits kinds.
	for _, kind := range kube.Kinds()[:8] {
		s.setKind(kind.Name)
		waitSynced(t, s, 60*time.Second)
	}
	if watches := watchesOf(s); watches < 0 || watches > 6 {
		t.Errorf("%d watches after visiting eight kinds, want at most 6", watches)
	} else {
		t.Logf("eight kinds visited, %d watches held", watches)
	}
}
