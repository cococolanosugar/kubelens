package kube

import (
	"context"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestWorkloadPodsResolvesDeploymentSelector(t *testing.T) {
	client := fake.NewClientset(
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
			Spec: appsv1.DeploymentSpec{
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "default", Labels: map[string]string{"app": "web"}},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "other-1", Namespace: "default", Labels: map[string]string{"app": "other"}},
		},
	)
	conn := &Connection{client: client}
	pods, err := conn.WorkloadPods(context.Background(), KindDeployments, "default", "web")
	if err != nil {
		t.Fatalf("WorkloadPods: %v", err)
	}
	if len(pods) != 1 || pods[0] != "web-1" {
		t.Fatalf("WorkloadPods = %v, want [web-1]", pods)
	}
}

func TestStartNodeShellCreatesPrivilegedPodAndCleansUp(t *testing.T) {
	client := fake.NewClientset()
	conn := &Connection{client: client}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Simulate kubelet transitioning the helper pod to Running shortly after creation.
	go func() {
		for {
			list, _ := client.CoreV1().Pods(nodeShellNS).List(context.Background(), metav1.ListOptions{})
			if len(list.Items) > 0 {
				p := list.Items[0].DeepCopy()
				p.Status.Phase = corev1.PodRunning
				_, _ = client.CoreV1().Pods(nodeShellNS).UpdateStatus(context.Background(), p, metav1.UpdateOptions{})
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	target, err := conn.StartNodeShell(ctx, "worker-1", "")
	if err != nil {
		t.Fatalf("StartNodeShell: %v", err)
	}
	if target.Namespace != nodeShellNS || target.Container != "shell" || target.Pod == "" {
		t.Fatalf("unexpected target: %+v", target)
	}
	pod, err := client.CoreV1().Pods(target.Namespace).Get(ctx, target.Pod, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get helper pod: %v", err)
	}
	if !pod.Spec.HostPID || !pod.Spec.HostNetwork || pod.Spec.NodeName != "worker-1" {
		t.Errorf("helper pod spec mismatch: %+v", pod.Spec)
	}

	if err := conn.CleanupNodeShell(ctx, target.Namespace, target.Pod); err != nil {
		t.Fatalf("CleanupNodeShell: %v", err)
	}
	list, _ := client.CoreV1().Pods(nodeShellNS).List(ctx, metav1.ListOptions{})
	if len(list.Items) != 0 {
		t.Errorf("expected helper pod deleted, still got %d", len(list.Items))
	}
}
