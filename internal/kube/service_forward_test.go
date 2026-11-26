package kube

import (
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

// A service forward goes through a pod, so these check the two choices that
// route it: the service port to reach, and the pod that will carry the stream.

func serviceForwardConnection(t *testing.T) *Connection {
	t.Helper()
	client := fake.NewClientset(
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
			Spec: corev1.ServiceSpec{
				Selector: map[string]string{"app": "web"},
				Ports: []corev1.ServicePort{
					{Name: "http", Port: 80, TargetPort: intstr.FromString("http")},
					{Name: "metrics", Port: 9090, TargetPort: intstr.FromInt32(9100)},
				},
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "headless", Namespace: "default"},
			Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 80}}},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "default", Labels: map[string]string{"app": "web"}},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{
				Name:  "web",
				Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 8080}},
			}}},
			Status: corev1.PodStatus{
				Phase:      corev1.PodRunning,
				Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
			},
		},
	)
	return &Connection{client: client}
}

func TestChooseServicePortFindsThePortAsked(t *testing.T) {
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
		Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{
			{Name: "http", Port: 80},
			{Name: "metrics", Port: 9090, Protocol: corev1.ProtocolUDP},
		}},
	}
	byName, err := chooseServicePort(service, "metrics")
	if err != nil || byName.Port != 9090 {
		t.Errorf("choosing by name gave %v, %v", byName, err)
	}
	byNumber, err := chooseServicePort(service, "80")
	if err != nil || byNumber.Name != "http" {
		t.Errorf("choosing by number gave %v, %v", byNumber, err)
	}
	// Two ports and no choice asked for: the error names both, rather than
	// forwarding the wrong one.
	if _, err := chooseServicePort(service, ""); err == nil ||
		!strings.Contains(err.Error(), "http:80") || !strings.Contains(err.Error(), "metrics:9090/UDP") {
		t.Errorf("choosing none of two ports said %v", err)
	}
	if _, err := chooseServicePort(service, "nope"); err == nil || !strings.Contains(err.Error(), "no port") {
		t.Errorf("choosing a port the service does not have said %v", err)
	}
	// One port is the one, without being asked.
	only := &corev1.Service{Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 443}}}}
	if port, err := chooseServicePort(only, ""); err != nil || port.Port != 443 {
		t.Errorf("the only port of a service gave %v, %v", port, err)
	}
}

func TestChooseBackingPodWantsOneRunningAndReady(t *testing.T) {
	ready := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "ready"},
		Status: corev1.PodStatus{
			Phase:      corev1.PodRunning,
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
		},
	}
	pending := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "pending"},
		Status:     corev1.PodStatus{Phase: corev1.PodPending},
	}
	running := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "running"},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	pod, why := chooseBackingPod([]corev1.Pod{pending, running, ready})
	if pod == nil || pod.Name != "ready" {
		t.Errorf("chose %v (%s), want the ready pod", pod, why)
	}
	if pod, why := chooseBackingPod(nil); pod != nil || !strings.Contains(why, "no pod matches") {
		t.Errorf("no pods gave %v, %q", pod, why)
	}
	if pod, why := chooseBackingPod([]corev1.Pod{running}); pod != nil || !strings.Contains(why, "not running") && !strings.Contains(why, "ready") {
		t.Errorf("a running but unready pod gave %v, %q", pod, why)
	}
	if pod, why := chooseBackingPod([]corev1.Pod{pending}); pod != nil || !strings.Contains(why, "running") {
		t.Errorf("a pending pod gave %v, %q", pod, why)
	}
}

func TestRemotePortOfResolvesANamedTarget(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-1"},
		Spec: corev1.PodSpec{Containers: []corev1.Container{
			{Name: "app", Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 8080}}},
		}},
	}
	remote, err := remotePortOf(corev1.ServicePort{Port: 80, TargetPort: intstr.FromString("http")}, pod)
	if err != nil || remote != 8080 {
		t.Errorf("a named target gave %d, %v, want 8080", remote, err)
	}
	remote, err = remotePortOf(corev1.ServicePort{Port: 80, TargetPort: intstr.FromInt32(9000)}, pod)
	if err != nil || remote != 9000 {
		t.Errorf("a number target gave %d, %v, want 9000", remote, err)
	}
	// No targetPort at all means the service port is the pod's port.
	remote, err = remotePortOf(corev1.ServicePort{Port: 80}, pod)
	if err != nil || remote != 80 {
		t.Errorf("no target gave %d, %v, want 80", remote, err)
	}
	if _, err := remotePortOf(corev1.ServicePort{Port: 80, TargetPort: intstr.FromString("nope")}, pod); err == nil ||
		!strings.Contains(err.Error(), "no container port named") {
		t.Errorf("an unknown named target said %v", err)
	}
	if _, err := remotePortOf(corev1.ServicePort{Port: 53, Protocol: corev1.ProtocolUDP}, pod); err == nil ||
		!strings.Contains(err.Error(), "TCP only") {
		t.Errorf("a UDP port said %v", err)
	}
}

func TestForwardServiceSaysWhyItCannot(t *testing.T) {
	conn := serviceForwardConnection(t)
	ctx := context.Background()
	// A service that selects nothing of its own has no pod to go through.
	if _, err := conn.ForwardService(ctx, ServiceForwardOptions{Namespace: "default", Service: "headless"}); err == nil ||
		!strings.Contains(err.Error(), "selects no pods") {
		t.Errorf("a selectorless service said %v", err)
	}
	// A port it does not publish is refused before any stream opens.
	if _, err := conn.ForwardService(ctx, ServiceForwardOptions{Namespace: "default", Service: "web", Port: "81"}); err == nil ||
		!strings.Contains(err.Error(), "no port") {
		t.Errorf("an unpublished port said %v", err)
	}
	// Two ports and no choice: say both instead of picking one.
	if _, err := conn.ForwardService(ctx, ServiceForwardOptions{Namespace: "default", Service: "web"}); err == nil ||
		!strings.Contains(err.Error(), "80") || !strings.Contains(err.Error(), "9090") {
		t.Errorf("no port chosen on a two-port service said %v", err)
	}
	if _, err := conn.ForwardService(ctx, ServiceForwardOptions{Namespace: "default", Service: "missing", Port: "80"}); err == nil ||
		!strings.Contains(err.Error(), "missing") {
		t.Errorf("a service that is not there said %v", err)
	}
}
