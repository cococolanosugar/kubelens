package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// waitAtLeastRows drives the state until its table holds want rows, which the
// synced flag alone does not promise: a fresh watch may report itself synced of
// the kind the window left behind.
func waitAtLeastRows(t *testing.T, s *State, want int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if s.phase == phaseError {
			t.Fatalf("connection failed: %s", s.connErr)
		}
		if len(s.rows) >= want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the table holds %d rows after %s, want %d (tab %q, namespace %q)",
		len(s.rows), timeout, want, s.kind, s.ns)
}

// startFailingPod puts a pod whose image cannot be pulled in a namespace of its
// own: the kubelet writes warning events about it, which the events page shows.
// The namespace goes away with the test.
func startFailingPod(t *testing.T, client kubernetes.Interface) (namespace, pod string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	namespace = fmt.Sprintf("kubelens-events-%d", time.Now().UnixNano()%1000000)
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: namespace},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	t.Cleanup(func() {
		police := metav1.DeletePropagationForeground
		if err := client.CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{PropagationPolicy: &police}); err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})
	pod = "broken"
	if _, err := client.CoreV1().Pods(namespace).Create(ctx, &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: pod, Namespace: namespace},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers: []corev1.Container{{
				Name:  "app",
				Image: "registry.invalid/kubelens/nope:1",
			}},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create pod: %v", err)
	}
	return namespace, pod
}

// warningsFromKubectl counts the warning events kubectl sees in a namespace, the
// reference the page is checked against, or -1 when kubectl cannot say.
func warningsFromKubectl(t *testing.T, namespace string) int {
	t.Helper()
	out, err := exec.Command("kubectl", "get", "events", "-n", namespace, "-o", "json").Output()
	if err != nil {
		t.Logf("kubectl could not list the events of %s, so the count is unchecked: %v", namespace, err)
		return -1
	}
	var list struct {
		Items []struct {
			Type string `json:"type"`
		} `json:"items"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		t.Logf("kubectl's events are not JSON: %v", err)
		return -1
	}
	warnings := 0
	for _, item := range list.Items {
		if item.Type == "Warning" {
			warnings++
		}
	}
	return warnings
}

// TestRealClusterEvents checks the events page against the cluster: a warning
// the kubelet wrote about a pod it cannot start, the page's filter for it, and
// the jump from that warning to the pod.
func TestRealClusterEvents(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	namespace, pod := startFailingPod(t, client)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	// The window may have been left on a namespace; the test watches the
	// whole cluster, as the event of a moment ago may be anywhere.
	s.nsValue = allNamespaces
	s.flush()
	s.setKind(kube.KindEvents)
	waitAtLeastRows(t, s, 1, 90*time.Second)

	// The kubelet writes its warning a moment after the pod cannot start.
	var mine model.Row
	found := false
	deadline := time.Now().Add(90 * time.Second)
	for !found && time.Now().Before(deadline) {
		s.flush()
		for _, row := range s.rows {
			if row.Namespace != namespace || row.Status != "Warning" {
				continue
			}
			if row.Value(model.KeyObjectName) != pod || row.Value(model.KeyObjectKind) != "Pod" {
				continue
			}
			mine, found = row, true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !found {
		t.Fatalf("no warning about %s/%s among %d events", namespace, pod, len(s.rows))
	}
	t.Logf("the kubelet wrote %q (%s) about %s/%s",
		mine.Value(model.KeyReason), mine.Name, namespace, pod)

	// The page filters by type, and it catches up with what kubectl sees in
	// the test's namespace: the kubelet may write one more while the two are
	// looked at, so the page is given a moment to reach the count, never to
	// pass it unnoticed.
	s.eventType = "Warning"
	s.flush()
	countInNamespace := func() int {
		shown := 0
		for _, row := range s.shown {
			if row.Namespace != namespace {
				continue
			}
			shown++
			if row.Status != "Warning" {
				t.Errorf("a %s event passed the Warning filter", row.Status)
			}
		}
		return shown
	}
	if want := warningsFromKubectl(t, namespace); want >= 0 {
		catchUp := time.Now().Add(20 * time.Second)
		for {
			s.flush()
			if countInNamespace() >= want {
				break
			}
			if time.Now().After(catchUp) {
				t.Errorf("the page shows %d warnings in %s, kubectl says %d",
					countInNamespace(), namespace, want)
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		shot(t, path+"-events.png", s)
	}

	// Enter or a double click on that warning opens the pod it names.
	index := -1
	for i, row := range s.shown {
		if row.Value(model.KeyObjectName) == pod && row.Value(model.KeyObjectKind) == "Pod" {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatalf("the warning about %s is not in the filtered page", pod)
	}
	s.rowIdx = index
	s.jumpToObject()
	t.Logf("jumped to tab %q, namespace %q, status %q", s.kind, s.nsValue, s.status)
	if s.kind != kube.KindPods {
		t.Fatalf("tab %q after the jump, want Pods", s.kind)
	}
	if s.nsValue != namespace {
		t.Errorf("namespace filter %q, want the pod's own %q", s.nsValue, namespace)
	}
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.pendingSelect == "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s.pendingSelect != "" {
		t.Fatalf("the jump never chose %s/%s", namespace, pod)
	}
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) || s.shown[s.rowIdx].Name != pod {
		t.Errorf("the jump chose row %d of %d, want %q", s.rowIdx, len(s.shown), pod)
	}
	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		shot(t, path+"-jump.png", s)
	}
}

// The events page under a filter that matches nothing says so, rather than
// leaving the table looking broken.
func TestRealClusterEventsFilteredToNothing(t *testing.T) {
	realClusterSkip(t)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.setKind(kube.KindEvents)
	waitSynced(t, s, 30*time.Second)

	s.query = "there-is-no-such-event-name"
	s.flush()
	if len(s.shown) != 0 {
		t.Fatalf("%d rows passed a filter that matches nothing", len(s.shown))
	}
	if s.sortOrder.Column == "" {
		t.Error("the table lost its sort with no rows to show")
	}
	if s.kind != kube.KindEvents {
		t.Errorf("the tab shows %q", s.kind)
	}
}
