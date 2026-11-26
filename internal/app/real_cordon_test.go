package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterCordon cordons the node the cluster runs on and uncordons it
// again, through the window's own dialog: the table says the node takes no new
// pods while it is cordoned, and says it is ready again after.
//
// The node is always left schedulable: a test that fails mid-way must not leave
// a cluster that schedules nothing.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterCordon -v

func TestRealClusterCordon(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	node := aNode(t, client)
	// A node left cordoned by someone else would make this test start on the
	// wrong foot: the window would offer the other direction.
	setSchedulable(t, client, node, true)
	t.Cleanup(func() { setSchedulable(t, client, node, true) })

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.setKind(kube.KindNodes)
	waitRows(t, s, 1, 60*time.Second)
	s.rowIdx = 0
	s.selectRow()
	s.openDetail()
	if s.detail == nil {
		t.Fatal("the node's panel did not open")
	}
	if covered := nodeStatus(s); strings.Contains(covered, "SchedulingDisabled") {
		t.Fatalf("the node reads %q before the cordon", covered)
	}

	// Cordon through the dialog, then let the watch show what the cluster did.
	s.askCordon()
	if s.target.Unschedulable != true {
		t.Fatalf("the dialog offers unschedulable=%v for a schedulable node", s.target.Unschedulable)
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-cordon.png", s)
	}
	s.runCordon()
	waitNodeStatus(t, s, "Ready,SchedulingDisabled")
	if !strings.Contains(nodeStatus(s), "SchedulingDisabled") {
		t.Fatalf("the row reads %q after the cordon, want it to say SchedulingDisabled", nodeStatus(s))
	}
	cordoned, err := client.CoreV1().Nodes().Get(context.Background(), node, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the node: %v", err)
	}
	if !cordoned.Spec.Unschedulable {
		t.Error("the cluster's node is still schedulable after the window cordoned it")
	}

	// The other direction is offered now, and takes the node back.
	s.askCordon()
	if s.target.Unschedulable != false {
		t.Fatalf("the dialog offers unschedulable=%v for a cordoned node", s.target.Unschedulable)
	}
	s.runCordon()
	waitNodeStatus(t, s, "Ready")
	schedulable, err := client.CoreV1().Nodes().Get(context.Background(), node, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the node again: %v", err)
	}
	if schedulable.Spec.Unschedulable {
		t.Error("the node is still cordoned after the window uncordoned it")
	}
}

// aNode names the node the tests run on: the first one the cluster lists.
func aNode(t *testing.T, client kubernetes.Interface) string {
	t.Helper()
	nodes, err := client.CoreV1().Nodes().List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list nodes: %v", err)
	}
	if len(nodes.Items) == 0 {
		t.Fatal("the cluster has no node to cordon")
	}
	return nodes.Items[0].Name
}

// setSchedulable puts a node back the way a test found it, saying so when it
// cannot: a node left cordoned would be the test's lasting damage.
func setSchedulable(t *testing.T, client kubernetes.Interface, node string, schedulable bool) {
	t.Helper()
	want := "true"
	if schedulable {
		want = "false"
	}
	patch := []byte(`{"spec":{"unschedulable":` + want + `}}`)
	if _, err := client.CoreV1().Nodes().Patch(context.Background(), node,
		types.StrategicMergePatchType, patch, metav1.PatchOptions{}); err != nil {
		t.Fatalf("put node %s back (schedulable=%v): %v", node, schedulable, err)
	}
}

// nodeStatus is the status the table shows for the first node.
func nodeStatus(s *State) string {
	if len(s.shown) == 0 {
		return ""
	}
	return s.shown[0].Status
}

// waitNodeStatus flushes until the node's row says what the cluster made true.
func waitNodeStatus(t *testing.T, s *State, want string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.actionErr != "" {
			t.Fatalf("the change was refused: %s", s.actionErr)
		}
		if nodeStatus(s) == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the node's row reads %q, want it to say %q", nodeStatus(s), want)
}
