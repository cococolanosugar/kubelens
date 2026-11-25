package kube

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/xushc/kubelens/internal/model"
)

func testPod(namespace, name, phase string, ready bool, restarts int32) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         namespace,
			Name:              name,
			CreationTimestamp: metav1.NewTime(time.Now().Add(-2 * time.Hour)),
		},
		Spec: corev1.PodSpec{
			NodeName:   "worker-1",
			Containers: []corev1.Container{{Name: "app"}},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodPhase(phase),
			ContainerStatuses: []corev1.ContainerStatus{{
				Name:         "app",
				Ready:        ready,
				RestartCount: restarts,
			}},
		},
	}
}

func TestPodRowShowsWhatKubectlShows(t *testing.T) {
	pod := testPod("default", "api-7d9", "Running", true, 3)
	pod.Spec.Containers = append(pod.Spec.Containers, corev1.Container{Name: "sidecar"})

	row := podRowOf(pod, time.Now())
	if row.Namespace != "default" || row.Name != "api-7d9" || row.Status != "Running" {
		t.Errorf("row %+v, want default/api-7d9 Running", row)
	}
	if got := row.Value(model.KeyReady); got != "1/2" {
		t.Errorf("ready %q, want 1/2", got)
	}
	if got := row.Value(model.KeyRestarts); got != "3" {
		t.Errorf("restarts %q, want 3", got)
	}
	if got := row.Value(model.KeyNode); got != "worker-1" {
		t.Errorf("node %q, want worker-1", got)
	}
	if got := row.Value(model.KeyAge); got != "120m" {
		// kubectl shows minutes up to three hours, so two hours is "120m".
		t.Errorf("age %q, want 120m", got)
	}
}

func TestPodStatusPrefersTheWaitingReason(t *testing.T) {
	pod := testPod("default", "api-1", "Running", false, 7)
	pod.Status.ContainerStatuses[0].State.Waiting = &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}

	if got := podStatus(pod); got != "CrashLoopBackOff" {
		t.Errorf("status %q, want CrashLoopBackOff", got)
	}

	pod.DeletionTimestamp = &metav1.Time{Time: time.Now()}
	if got := podStatus(pod); got != "Terminating" {
		t.Errorf("status %q of a deleted pod, want Terminating", got)
	}

	pending := testPod("default", "pending-1", "Pending", false, 0)
	if got := podStatus(pending); got != "Pending" {
		t.Errorf("status %q, want Pending", got)
	}
}

func TestResourceSourceMergesEventsIntoOneTake(t *testing.T) {
	src := newResourceSource()
	if rows, changed := src.take(podRow); changed || len(rows) != 0 {
		t.Fatalf("empty source took %v, changed %v", rows, changed)
	}

	src.onAdd(testPod("default", "b", "Running", true, 0))
	src.onAdd(testPod("default", "a", "Running", true, 0))
	src.onUpdate(nil, testPod("default", "c", "Pending", false, 0))
	src.onAdd(testPod("kube-system", "dns", "Running", true, 0))

	rows, changed := src.take(podRow)
	if !changed {
		t.Fatal("take after four events reports no change")
	}
	if len(rows) != 4 {
		t.Fatalf("%d rows, want 4", len(rows))
	}
	if rows[0].ID() != "default/a" || rows[1].ID() != "default/b" {
		t.Errorf("rows %v, want default/a then default/b", []string{rows[0].ID(), rows[1].ID()})
	}
	if _, changed := src.take(podRow); changed {
		t.Error("take without a new event reports a change")
	}
}

func TestResourceSourceForgetsDeletedObjects(t *testing.T) {
	src := newResourceSource()
	src.onAdd(testPod("default", "a", "Running", true, 0))
	src.onAdd(testPod("default", "b", "Running", true, 0))
	src.take(podRow)

	src.onDelete(testPod("default", "a", "Running", true, 0))
	rows, changed := src.take(podRow)
	if !changed {
		t.Fatal("take after a delete reports no change")
	}
	if len(rows) != 1 || rows[0].Name != "b" {
		t.Errorf("rows %v after deleting a, want only b", rows)
	}
}

// waitRows takes rows until the watch has listed something or the deadline
// passes: a fake clientset answers at once, but the informer lists from its own
// goroutine.
func waitRows(t *testing.T, c *Connection, want int) []model.Row {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if rows, changed := c.Take(); changed && len(rows) == want {
			return rows
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("watch did not list %d objects before the deadline", want)
	return nil
}

func TestConnectionWatchesOneNamespaceAtATime(t *testing.T) {
	client := fake.NewSimpleClientset(
		testPod("default", "api-1", "Running", true, 0),
		testPod("kube-system", "coredns", "Running", true, 0),
	)
	c, err := newConnection(context.Background(), client)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	c.SetNamespace("default")
	rows := waitRows(t, c, 1)
	if rows[0].Namespace != "default" {
		t.Errorf("row namespace %q, want default", rows[0].Namespace)
	}

	c.SetNamespace("kube-system")
	rows = waitRows(t, c, 1)
	if rows[0].Name != "coredns" {
		t.Errorf("row name %q after switching, want coredns", rows[0].Name)
	}
}

func TestConnectionListsNamespaces(t *testing.T) {
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "zeta"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "alpha"}},
	)
	c, err := newConnection(context.Background(), client)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	names := c.Namespaces()
	if len(names) != 2 || names[0] != "alpha" || names[1] != "zeta" {
		t.Errorf("namespaces %v, want alpha then zeta", names)
	}
	if c.NamespaceError() != "" {
		t.Errorf("namespace error %q, want none", c.NamespaceError())
	}
}
