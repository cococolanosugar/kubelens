package kube

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

// waitWatch waits for the watch the window shows to list what it watches.
func waitWatch(t *testing.T, c *Connection) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !c.Synced() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !c.Synced() {
		t.Fatalf("the watch of %s never listed", c.kind.Name)
	}
}

// poolConnection is a connection over a fake cluster holding one pod and one
// deployment.
func poolConnection(t *testing.T) *Connection {
	t.Helper()
	client := fake.NewSimpleClientset(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "default"}},
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"}},
	)
	conn, err := newConnection(context.Background(), client)
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestComingBackToAWatchedKindShowsItsRowsAtOnce(t *testing.T) {
	conn := poolConnection(t)
	conn.SetKind(KindPods)
	waitWatch(t, conn)
	rows, changed := conn.Take()
	if !changed || len(rows) != 1 || rows[0].Name != "api" {
		t.Fatalf("pods: %+v (changed %v)", rows, changed)
	}

	conn.SetKind(KindDeployments)
	waitWatch(t, conn)
	conn.Take()

	// Back to pods: the watch never stopped, so the rows are there before any
	// new list could have been asked for.
	conn.SetKind(KindPods)
	rows, changed = conn.Take()
	if !changed {
		t.Fatal("coming back to a watched kind reported no rows")
	}
	if len(rows) != 1 || rows[0].Name != "api" {
		t.Fatalf("rows on the way back: %+v", rows)
	}
	if !conn.Synced() {
		t.Fatal("a watch that stayed open is not synced")
	}
}

func TestThePoolStopsTheWatchItUsedLeast(t *testing.T) {
	conn := poolConnection(t)
	conn.limit = 2
	for _, kind := range []string{KindPods, KindDeployments, KindServices} {
		conn.SetKind(kind)
		waitWatch(t, conn)
		conn.Take()
	}
	if len(conn.watches) != 2 {
		t.Fatalf("the pool holds %d watches, want 2", len(conn.watches))
	}
	// Pods was used least: its watch stopped, so coming back lists again.
	if _, ok := conn.watches[watchKey{kind: KindPods}]; ok {
		t.Fatal("the pool kept the watch it used least")
	}
	conn.SetKind(KindPods)
	waitWatch(t, conn)
	if len(conn.watches) != 2 {
		t.Fatalf("the pool grew past its limit: %d", len(conn.watches))
	}
}

func TestAWatchNobodyShowsAsksForNoFrame(t *testing.T) {
	conn := poolConnection(t)
	var wakes atomic.Int32
	conn.SetWake(func() { wakes.Add(1) })

	conn.SetKind(KindPods)
	waitWatch(t, conn)
	conn.Take()

	conn.SetKind(KindDeployments)
	waitWatch(t, conn)
	conn.Take()
	before := wakes.Load()

	// A pod appears while the window shows deployments: the pods watch keeps
	// its rows current, but nothing the window shows changed.
	client := conn.client.(*fake.Clientset)
	if _, err := client.CoreV1().Pods("default").Create(context.Background(),
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "worker", Namespace: "default"}},
		metav1.CreateOptions{}); err != nil {
		t.Fatalf("create pod: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if wakes.Load() != before {
		t.Fatalf("a watch nobody shows asked for %d frames", wakes.Load()-before)
	}

	// Coming back shows it, without waiting for a list.
	conn.SetKind(KindPods)
	rows, changed := conn.Take()
	if !changed || len(rows) != 2 {
		t.Fatalf("rows on the way back: %d (changed %v)", len(rows), changed)
	}
}
