package app

import (
	"testing"
	"time"

	"github.com/xushc/kubelens/internal/kube"
)

// This file tests the watch pool against a cluster that is really there:
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterWatchPool -v
//
// It is offline-safe: it skips unless KUBELENS_CLUSTER is set.

// TestRealClusterWatchPool checks that leaving a kind and coming back to it
// shows the table in the very next frame, and that the pool stays bounded as
// kinds are visited.
func TestRealClusterWatchPool(t *testing.T) {
	realClusterSkip(t)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	waitQuiet(t, s, 30*time.Second)
	if len(s.shown) == 0 {
		t.Skip("the cluster has no pods to come back to")
	}

	// Leave pods for deployments, and let the deployment watch list.
	s.setKind(kube.KindDeployments)
	waitSynced(t, s, 30*time.Second)
	waitQuiet(t, s, 30*time.Second)

	// Back to pods: the watch never stopped, so a single frame has the rows.
	s.setKind(kube.KindPods)
	s.flush()
	if len(s.shown) == 0 {
		t.Fatalf("coming back to pods showed nothing; status %q", s.status)
	}
	if !s.src.(*kube.Connection).Synced() {
		t.Fatal("the pods watch was restarted instead of kept")
	}

	// Visiting more kinds than the pool holds must not grow it.
	for _, kind := range kube.Kinds() {
		s.setKind(kind.Name)
		s.flush()
	}
	watches := s.src.(*kube.Connection).Watches()
	t.Logf("%d watches open after visiting every kind", watches)
	if watches > 6 {
		t.Fatalf("the pool holds %d watches, past its limit", watches)
	}
}
