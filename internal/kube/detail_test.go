package kube

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/xushc/kubelens/internal/model"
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

	detail := podDetail(pod)
	if detail.Kind != "Pod" || detail.Name != "api-7d9" || detail.Status != "CrashLoopBackOff" {
		t.Errorf("detail %+v, want Pod api-7d9 CrashLoopBackOff", detail)
	}
	fields := fieldMap(detail)
	for name, want := range map[string]string{
		"Node": "worker-1", "Pod IP": "10.0.1.7", "QoS": "Burstable",
		"Service account": "default", "Ready": "1/2", "Restarts": "3",
	} {
		if got := fields[name]; got != want {
			t.Errorf("field %q is %q, want %q", name, got, want)
		}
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
	detail := podDetail(pod)

	fields := fieldMap(detail)
	for _, name := range []string{"Node", "Pod IP", "Host IP", "QoS", "Service account"} {
		if fields[name] != "<none>" {
			t.Errorf("field %q is %q, want <none>", name, fields[name])
		}
	}
}

// fieldMap reads a detail's labelled fields by name.
func fieldMap(detail model.Detail) map[string]string {
	fields := make(map[string]string, len(detail.Fields))
	for _, field := range detail.Fields {
		fields[field.Name] = field.Value
	}
	return fields
}
