package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterCreate makes objects from the template dialog, checks them
// with the cluster and writes them: a namespace, which the window does not
// browse, and a pod in it, which it does.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real.png mise exec -- go test ./internal/app -run TestRealClusterCreate -v

func TestRealClusterCreate(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	namespace := fmt.Sprintf("kubelens-new-%d", time.Now().UnixNano()%1000000)
	t.Cleanup(func() {
		police := metav1.DeletePropagationForeground
		if err := client.CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{PropagationPolicy: &police}); err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)

	// A namespace, made by the dialog: the window cannot browse namespaces, so
	// this also proves a template writes somewhere the catalog does not go.
	s.openCreate()
	s.createKind = "Namespaces"
	s.createName = namespace
	s.resetCreateYAML()
	s.previewCreate()
	waitDiff(t, s)
	if s.diffErr != "" {
		t.Fatalf("the dry run refused the namespace: %s", s.diffErr)
	}
	s.applyChecked()
	waitCreate(t, s)
	if _, err := client.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{}); err != nil {
		t.Fatalf("the namespace did not reach the cluster: %v", err)
	}
	t.Logf("created namespace %s", namespace)

	// A pod, made by the dialog in that namespace, in front of the table.
	s.nsValue = namespace
	s.flush()
	s.openCreate()
	s.createKind = kube.KindPods
	s.createName = "hello"
	s.createNS = namespace
	s.resetCreateYAML()
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-create.png", s)
	}
	s.previewCreate()
	waitDiff(t, s)
	if s.diffErr != "" {
		t.Fatalf("the dry run refused the pod: %s", s.diffErr)
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-create-diff.png", s)
	}
	s.applyChecked()
	waitCreate(t, s)

	pod, err := client.CoreV1().Pods(namespace).Get(ctx, "hello", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("the pod did not reach the cluster: %v", err)
	}
	t.Logf("created pod %s with image %s", pod.Name, pod.Spec.Containers[0].Image)

	// The table follows the cluster: the pod it just made shows up.
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if len(s.shown) == 1 && s.shown[0].Name == "hello" {
			t.Logf("the table shows %s", s.shown[0].Name)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the created pod is not in the table: %d rows", len(s.shown))
}

// waitDiff drives the state until the diff of a check is open.
func waitDiff(t *testing.T, s *State) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.diffOpen {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the check never came back: yaml %q, create %q", s.yamlErr, s.createErr)
}

// waitCreate drives the state until the create dialog closed by itself.
func waitCreate(t *testing.T, s *State) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.diffOpen && !s.applyBusy {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the write never came back: diff %v, error %q", s.diffOpen, s.diffErr)
}
