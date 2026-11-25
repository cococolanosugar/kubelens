package kube

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPodDetailReadsThePanelsView(t *testing.T) {
	pod := testPod("default", "api-7d9", "Running", true, 3)
	pod.Spec.Containers = append(pod.Spec.Containers, corev1.Container{
		Name: "sidecar", Image: "ghcr.io/example/sidecar:2",
	})
	pod.Status.ContainerStatuses = append(pod.Status.ContainerStatuses, corev1.ContainerStatus{
		Name:  "sidecar",
		State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
	})
	pod.Status.ContainerStatuses[0].State = corev1.ContainerState{
		Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(time.Now().Add(-time.Hour))},
	}
	pod.Status.PodIP = "10.0.1.7"
	pod.Status.QOSClass = corev1.PodQOSBurstable
	pod.Spec.ServiceAccountName = "default"
	pod.Labels = map[string]string{"app": "api", "tier": "backend"}
	pod.Status.Conditions = []corev1.PodCondition{
		{Type: "Ready", Status: "True"},
		{Type: "ContainersReady", Status: "False", Reason: "ContainersNotReady"},
	}

	detail := PodDetail(pod)
	if detail.Name != "api-7d9" || detail.Status != "CrashLoopBackOff" || detail.Ready != "1/2" {
		t.Errorf("detail %+v, want api-7d9 CrashLoopBackOff 1/2", detail)
	}
	if detail.Node != "worker-1" || detail.PodIP != "10.0.1.7" || detail.QoS != "Burstable" {
		t.Errorf("detail node/ip/qos %q/%q/%q", detail.Node, detail.PodIP, detail.QoS)
	}
	if detail.Restarts != 3 {
		t.Errorf("restarts %d, want 3", detail.Restarts)
	}
	if len(detail.Containers) != 2 {
		t.Fatalf("%d containers, want 2", len(detail.Containers))
	}
	if !strings.HasPrefix(detail.Containers[0].State, "Running") ||
		detail.Containers[1].State != "Waiting: CrashLoopBackOff" {
		t.Errorf("container states %q, %q", detail.Containers[0].State, detail.Containers[1].State)
	}
	if len(detail.Labels) != 2 || detail.Labels[0].Name != "app" || detail.Labels[1].Name != "tier" {
		t.Errorf("labels %v, want app then tier", detail.Labels)
	}
	if len(detail.Conditions) != 2 || detail.Conditions[1].Reason != "ContainersNotReady" {
		t.Errorf("conditions %v", detail.Conditions)
	}
	for _, want := range []string{"kind: Pod", "name: api-7d9", "restartCount: 3", "image: ghcr.io/example/sidecar:2"} {
		if !strings.Contains(detail.YAML, want) {
			t.Errorf("YAML has no %q:\n%s", want, detail.YAML)
		}
	}
}

func TestPodDetailFillsEmptyFields(t *testing.T) {
	pod := testPod("default", "pending-1", "Pending", false, 0)
	pod.Spec.NodeName = ""
	detail := PodDetail(pod)

	for name, got := range map[string]string{
		"node": detail.Node,
		"ip":   detail.PodIP,
		"qos":  detail.QoS,
		"sa":   detail.ServiceAccount,
	} {
		if got != "<none>" {
			t.Errorf("%s %q, want <none>", name, got)
		}
	}
}
