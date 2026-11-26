package app

// The split view against the cluster the kubeconfig points at: two panes on two
// different kinds, each reading the cluster on its own, and the watch pool
// bounded however long the window stays.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterSplit -v

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestRealClusterSplitPanes splits the window over Pods and Deployments, and
// checks that both panes hold what the cluster has, that the pool carries both
// watches, and that a filter in one pane leaves the other alone.
func TestRealClusterSplitPanes(t *testing.T) {
	realClusterSkip(t)
	client := realClient(t)
	ctx := t.Context()

	// What the cluster has, read without the window: the panes must show the
	// same numbers.
	pods, err := client.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list the pods: %v", err)
	}
	deployments, err := client.AppsV1().Deployments("").List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list the deployments: %v", err)
	}
	if len(pods.Items) == 0 || len(deployments.Items) == 0 {
		t.Skip("the cluster needs both pods and deployments for this test")
	}

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 60*time.Second)

	s.toggleSplit()
	s.switchPane(1)
	s.setKind("Deployments")

	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		left, right := s.panes[0].views[0], s.panes[1].views[0]
		if len(left.rows) == len(pods.Items) && len(right.rows) == len(deployments.Items) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	left, right := s.panes[0].views[0], s.panes[1].views[0]
	if left.kind != "Pods" || len(left.rows) != len(pods.Items) {
		t.Fatalf("the left pane shows %d pods of %q, want %d", len(left.rows), left.kind, len(pods.Items))
	}
	if right.kind != "Deployments" || len(right.rows) != len(deployments.Items) {
		t.Fatalf("the right pane shows %d deployments of %q, want %d",
			len(right.rows), right.kind, len(deployments.Items))
	}
	// The pool carries the window's watch and the pane's: not one per frame.
	if n := watchesOf(s); n < 2 || n > 4 {
		t.Fatalf("the pool holds %d watches, want the two kinds it shows", n)
	}
	// A filter in the pane the window acts on leaves the other pane alone.
	right.query = "no-deployment-has-this-name"
	s.refresh()
	if len(right.shown) != 0 {
		t.Fatalf("the right pane shows %d rows through a filter that matches nothing", len(right.shown))
	}
	if left.query != "" {
		t.Fatalf("the left pane's filter became %q", left.query)
	}
	// And the pane the window does not act on comes back with its own rows.
	s.switchPane(0)
	if s.kind != "Pods" {
		t.Fatalf("the window shows %q after taking the left pane, want Pods", s.kind)
	}
	if len(s.rows) != len(pods.Items) {
		t.Fatalf("the left pane holds %d pods after taking it, want %d", len(s.rows), len(pods.Items))
	}
}
