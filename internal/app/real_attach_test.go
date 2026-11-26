package app

import (
	"context"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterAttach follows a real container's program over SPDY: what it
// writes arrives, dropping the stream leaves the container running, and what it
// writes afterwards keeps growing. Attaching must never end what it watched.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterAttach -v

func TestRealClusterAttach(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	namespace, pod := startTalker(t, client)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)

	src, ok := s.src.(AttachSource)
	if !ok {
		t.Fatalf("the live connection cannot attach: %T", s.src)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	session, err := src.Attach(ctx, kube.AttachOptions{Namespace: namespace, Pod: pod, Container: "app"})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	out := readSession(t, session, "app line", 30*time.Second)
	t.Logf("the container wrote %q through the attach", out)

	// Detaching drops the stream: the container is not a program this window
	// started, so nothing of it may end.
	before := lastTalkerLine(t, client, namespace, pod)
	start := time.Now()
	if err := session.Close(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	select {
	case <-session.Done():
		t.Logf("the attach ended %v after detaching", time.Since(start))
	case <-time.After(10 * time.Second):
		t.Fatal("the attach outlived its detach")
	}

	// Two more lines would have been written by now: the container kept going.
	time.Sleep(4 * time.Second)
	after := lastTalkerLine(t, client, namespace, pod)
	if after <= before {
		t.Errorf("the container's last line went from %d to %d after the detach: it stopped", before, after)
	}
	running, err := client.CoreV1().Pods(namespace).Get(context.Background(), pod, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the pod: %v", err)
	}
	if running.Status.Phase != corev1.PodRunning {
		t.Errorf("the pod is %s after an attach was dropped, want it running", running.Status.Phase)
	}
}

// lastTalkerLine reads the number the talker's container last wrote.
func lastTalkerLine(t *testing.T, client kubernetes.Interface, namespace, pod string) int {
	t.Helper()
	tail := int64(3)
	stream, err := client.CoreV1().Pods(namespace).GetLogs(pod, &corev1.PodLogOptions{
		Container: "app",
		TailLines: &tail,
	}).Stream(context.Background())
	if err != nil {
		t.Fatalf("read the pod's logs: %v", err)
	}
	defer stream.Close()
	body, err := io.ReadAll(io.LimitReader(stream, 4096))
	if err != nil {
		t.Fatalf("read the pod's log stream: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	last := lines[len(lines)-1]
	_, number, ok := strings.Cut(last, "app line ")
	if !ok {
		t.Fatalf("the last line of the talker is %q, want it to say app line N", last)
	}
	count, err := strconv.Atoi(strings.TrimSpace(number))
	if err != nil {
		t.Fatalf("the talker's line %q has no number: %v", last, err)
	}
	return count
}

// the types a live connection answers as, checked at build time so a change to
// one of them fails here rather than in a test on a cluster.
var (
	_ AttachSource         = (*kube.Connection)(nil)
	_ ContainerSource      = (*kube.Connection)(nil)
	_ ExecSource           = (*kube.Connection)(nil)
	_ ServiceForwardSource = (*kube.Connection)(nil)
)
