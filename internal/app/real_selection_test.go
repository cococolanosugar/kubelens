package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterBatchDelete chooses three of five pods and deletes them
// through the batch dialog: it deletes exactly the rows chosen, the table loses
// them, and the two left are the two that were not.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real.png mise exec -- go test ./internal/app -run TestRealClusterBatchDelete -v

func TestRealClusterBatchDelete(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	namespace := fmt.Sprintf("kubelens-batch-%d", time.Now().UnixNano()%1000000)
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
	for i := 0; i < 5; i++ {
		if _, err := client.CoreV1().Pods(namespace).Create(ctx, &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("batch-%d", i), Namespace: namespace},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{
				Name: "worker", Image: "busybox:1.36", Command: []string{"sh", "-c", "sleep 3600"},
			}}},
		}, metav1.CreateOptions{}); err != nil {
			t.Fatalf("create pod %d: %v", i, err)
		}
	}

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.setKind(kube.KindPods)
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 5, 60*time.Second)

	// Three of the five, by their position in the table.
	if len(s.shown) != 5 {
		t.Fatalf("the table shows %d pods, want five", len(s.shown))
	}
	want := []string{s.shown[0].Name, s.shown[1].Name, s.shown[3].Name}
	keep := []string{s.shown[2].Name, s.shown[4].Name}
	for _, name := range want {
		for _, row := range s.shown {
			if row.Name == name {
				s.sel.Add(row.ID())
				break
			}
		}
	}
	if s.sel.Len() != 3 {
		t.Fatalf("the choice holds %d pods, want three", s.sel.Len())
	}

	s.askDeleteChosen()
	if s.confirm != confirmDeleteMany || !s.modalOpen {
		t.Fatalf("the dialog is %v open %v, want a batch delete question", s.confirm, s.modalOpen)
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-batch-delete.png", s)
	}
	s.typed = "delete"
	s.runBatchDelete()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })

	// The watch takes the rows away; the two left are the two not chosen.
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if len(s.shown) == 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(s.shown) != 2 {
		t.Fatalf("the table shows %d pods after the delete, want two", len(s.shown))
	}
	for _, row := range s.shown {
		left := false
		for _, name := range keep {
			if row.Name == name {
				left = true
			}
		}
		if !left {
			t.Errorf("the delete took %s, which was not chosen", row.Name)
		}
	}
	pods, err := client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list the pods: %v", err)
	}
	if len(pods.Items) != 2 {
		names := make([]string, len(pods.Items))
		for i, pod := range pods.Items {
			names[i] = pod.Name
		}
		t.Fatalf("the cluster holds %d pods (%v), want the two not chosen", len(pods.Items), names)
	}
	t.Logf("deleted %v, kept %v", want, keep)
}
