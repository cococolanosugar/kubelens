package app

import (
	"context"
	"fmt"
	"os"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// This test runs the log dock against the cluster the kubeconfig points at. It
// builds a pod of its own whose two containers keep writing, so it never reads
// somebody else's silence, and removes the namespace after it. It skips unless
// KUBELENS_CLUSTER is set, as the other real-cluster tests do:
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterLogs -v

// TestRealClusterLogs reads a pod's logs from a real cluster: the pod's two
// containers, the stream following the container as it keeps writing, and the
// refusal a previous run that never was gets.
func TestRealClusterLogs(t *testing.T) {
	realClusterSkip(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	client := realClient(t)

	namespace := fmt.Sprintf("kubelens-logs-%d", time.Now().Unix()%1000000)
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

	// Two containers that write forever, both able to run a shell: the log tab
	// can switch between them, and a later terminal test can exec into them.
	writer := func(name, prefix string) corev1.Container {
		return corev1.Container{
			Name:    name,
			Image:   "busybox:1.36",
			Command: []string{"sh", "-c", fmt.Sprintf(`i=0; while true; do echo "%s line $i"; i=$((i+1)); sleep 1; done`, prefix)},
		}
	}
	podName := "talker"
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: podName, Namespace: namespace},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers:    []corev1.Container{writer("app", "app"), writer("sidecar", "sidecar")},
		},
	}
	if _, err := client.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create pod: %v", err)
	}
	waitPodRunning(t, client, namespace, podName, 90*time.Second)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	// One namespace's pods is all this test reads.
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 1, 60*time.Second)

	s.rowIdx = 0
	s.selectRow()
	s.openLogs(namespace, podName)
	tab := s.currentLog()
	if tab == nil {
		t.Fatal("no log tab opened")
	}
	if !tab.opening {
		t.Log("the tab opened before the first frame; the stream may already have answered")
	}
	waitLogLine(t, s, tab, "app line", 30*time.Second)
	if got := containerNames(tab); len(got) != 2 || got[0] != "app" || got[1] != "sidecar" {
		t.Errorf("containers %v, want app and sidecar", got)
	}
	if tab.applied != "app" {
		t.Errorf("the first stream reads %q, want the first container", tab.applied)
	}
	t.Logf("%d lines: %q", len(tab.lines), firstLines(tab, 3))

	// The stream follows: the container writes another line every second.
	before := len(tab.lines)
	waitLogs(t, s, func() bool { return len(tab.lines) > before })

	// A tab that reads the second container starts over, and its lines say so.
	tab.container = "sidecar"
	s.applyLogControls(tab)
	waitLogLine(t, s, tab, "sidecar line", 30*time.Second)
	for _, line := range tab.lines {
		if strings.Contains(line, "app line") {
			t.Fatalf("the tab kept the other container's line %q", line)
		}
	}
	t.Logf("switched to sidecar: %d lines: %q", len(tab.lines), firstLines(tab, 2))

	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		base = strings.TrimSuffix(base, ".png")
		shot(t, base+"-logs.png", s)
	}

	// The sidecar never restarted, so the cluster refuses the previous run and
	// the tab says what the cluster said.
	tab.previous = true
	s.applyLogControls(tab)
	waitLogs(t, s, func() bool { return tab.err != "" })
	if !strings.Contains(strings.ToLower(tab.err), "previous") {
		t.Errorf("the refusal %q does not say it was about the previous run", tab.err)
	}
	t.Logf("previous run refused: %s", tab.err)
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		base = strings.TrimSuffix(base, ".png")
		shot(t, base+"-logs-refused.png", s)
	}
}

// waitPodRunning waits for a pod to run, as the log tab needs a container that
// started.
func waitPodRunning(t *testing.T, client kubernetes.Interface, namespace, name string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		pod, err := client.CoreV1().Pods(namespace).Get(context.Background(), name, metav1.GetOptions{})
		switch {
		case err != nil:
			t.Logf("reading pod %s/%s: %v", namespace, name, err)
		case pod.Status.Phase == corev1.PodRunning:
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("pod %s/%s did not run within %s", namespace, name, timeout)
}

// waitLogLine drives the state until the tab holds a line with want in it.
func waitLogLine(t *testing.T, s *State, tab *logTab, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if tab.err != "" {
			t.Fatalf("the log tab failed: %s", tab.err)
		}
		for _, line := range tab.lines {
			if strings.Contains(line, want) {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if os.Getenv("KUBELENS_DEBUG_STACKS") != "" {
		pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
	}
	t.Fatalf("no line with %q among %d lines: %q (opening %v, ended %v, error %q, container %q applied %q, %d queued)",
		want, len(tab.lines), firstLines(tab, 5), tab.opening, tab.ended, tab.err, tab.container, tab.applied,
		len(tab.chunks))
}

// containerNames lists the containers a tab may choose.
func containerNames(tab *logTab) []string {
	names := make([]string, 0, len(tab.containers))
	for _, container := range tab.containers {
		names = append(names, container.Name)
	}
	return names
}

// firstLines is the first n lines of a tab, for a failure message.
func firstLines(tab *logTab, n int) []string {
	if len(tab.lines) < n {
		n = len(tab.lines)
	}
	return tab.lines[:n]
}
