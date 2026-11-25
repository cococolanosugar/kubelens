package app

// How fast a watch reaches the table, measured on the cluster this machine has
// rather than guessed:
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterWatchLatency -v
//
// It writes to a namespace of its own, two hundred pods' worth, and removes it.

import (
	"context"
	"fmt"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// perfPodsNamespace puts a namespace of its own in the cluster, to be removed
// when the test ends.
func perfPodsNamespace(t *testing.T, client kubernetes.Interface) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	namespace := fmt.Sprintf("kubelens-perf-%d", time.Now().Unix()%1000000)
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
	return namespace
}

// TestRealClusterWatchLatency measures the two things a person feels: how long
// a pod takes to appear in the table after the API server accepted it, and what
// two hundred pods arriving at once cost the frame that applies them.
func TestRealClusterWatchLatency(t *testing.T) {
	realClusterSkip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client := realClient(t)
	namespace := perfPodsNamespace(t, client)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 60*time.Second)
	// One namespace's pods is all this test cares about.
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 0, 60*time.Second)

	pod := func(name string) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers: []corev1.Container{{
					Name: "sleeper", Image: "busybox:1.36", Command: []string{"sh", "-c", "sleep 3600"},
				}},
			},
		}
	}

	// One pod at a time: the API server takes it, the watch carries it, the
	// table shows it.
	var slowestFlush time.Duration
	flush := func() {
		start := time.Now()
		s.flush()
		if cost := time.Since(start); cost > slowestFlush {
			slowestFlush = cost
		}
	}
	var latencies []time.Duration
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("single-%d", i)
		if _, err := client.CoreV1().Pods(namespace).Create(ctx, pod(name), metav1.CreateOptions{}); err != nil {
			t.Fatalf("create pod: %v", err)
		}
		accepted := time.Now()
		found := false
		for time.Since(accepted) < 60*time.Second {
			flush()
			if len(s.shown) == i+1 {
				latencies = append(latencies, time.Since(accepted))
				found = true
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !found {
			t.Fatalf("%s did not reach the table in a minute (table holds %d rows)", name, len(s.shown))
		}
		t.Logf("%s reached the table in %s", name, time.Since(accepted).Round(time.Millisecond))
	}

	// Away with them, so the two hundred are all that is left to count.
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("single-%d", i)
		if err := client.CoreV1().Pods(namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil {
			t.Fatalf("delete pod: %v", err)
		}
	}
	waitRows(t, s, 0, 60*time.Second)

	// Two hundred at once: what a busy namespace costs when its objects appear.
	const replicas = 200
	slowestFlush = 0
	started := time.Now()
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "load", Namespace: namespace},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr(int32(replicas)),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "load"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "load"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{
					Name: "sleeper", Image: "busybox:1.36", Command: []string{"sh", "-c", "sleep 3600"},
				}}},
			},
		},
	}
	if _, err := client.AppsV1().Deployments(namespace).Create(ctx, deployment, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create deployment: %v", err)
	}
	seen := 0
	var lastRow time.Duration
	for time.Since(started) < 120*time.Second {
		flush()
		if len(s.shown) != seen {
			seen = len(s.shown)
			lastRow = time.Since(started)
		}
		if seen >= replicas {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	total := time.Since(started)
	if seen < replicas {
		t.Fatalf("the table shows %d of %d pods after %s", seen, replicas, total.Round(time.Millisecond))
	}

	var worstLatency time.Duration
	var sumLatency time.Duration
	for _, d := range latencies {
		sumLatency += d
		if d > worstLatency {
			worstLatency = d
		}
	}
	t.Logf("one pod: %s on average, slowest %s", (sumLatency / time.Duration(len(latencies))).Round(time.Millisecond), worstLatency.Round(time.Millisecond))
	t.Logf("%d pods: the table reached %d rows in %s (last change at %s), slowest flush %s",
		replicas, seen, total.Round(time.Millisecond), lastRow.Round(time.Millisecond), slowestFlush.Round(time.Microsecond))

	// A frame that applies what the watch brought must stay inside a frame.
	if slowestFlush > 16*time.Millisecond {
		t.Errorf("a flush of %s is past a frame: the window would stutter", slowestFlush.Round(time.Microsecond))
	}
}
