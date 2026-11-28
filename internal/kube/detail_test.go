package kube

import (
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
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

func TestPodDetailCapturesInitContainersVolumesAndEnvRefs(t *testing.T) {
	pod := testPod("default", "api-1", "Running", true, 0)
	pod.Spec.InitContainers = []corev1.Container{{
		Name:  "init-db",
		Image: "busybox:1.36",
	}}
	pod.Status.InitContainerStatuses = []corev1.ContainerStatus{{
		Name:  "init-db",
		Ready: true,
		State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Completed"}},
	}}
	pod.Spec.Containers[0].VolumeMounts = []corev1.VolumeMount{{
		Name:      "cfg",
		MountPath: "/etc/app",
		ReadOnly:  true,
	}}
	pod.Spec.Containers[0].EnvFrom = []corev1.EnvFromSource{{
		ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "app-env"}},
	}}
	pod.Spec.Containers[0].Env = []corev1.EnvVar{{
		Name: "DB_PASS",
		ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "db-secret"},
				Key:                  "password",
			},
		},
	}}
	pod.Spec.Volumes = []corev1.Volume{{
		Name:         "cfg",
		VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: "app-config"}}},
	}}

	detail := podDetail(pod)
	if len(detail.Containers) != 2 || !detail.Containers[0].Init || detail.Containers[1].Init {
		t.Fatalf("expected init + regular container, got %+v", detail.Containers)
	}
	if len(detail.Containers[1].Mounts) != 1 || detail.Containers[1].Mounts[0].MountPath != "/etc/app" || !detail.Containers[1].Mounts[0].ReadOnly {
		t.Fatalf("unexpected volume mounts: %+v", detail.Containers[1].Mounts)
	}
	if len(detail.Containers[1].EnvRefs) != 2 || detail.Containers[1].EnvRefs[0].RefName != "app-env" || detail.Containers[1].EnvRefs[1].RefName != "db-secret" {
		t.Fatalf("unexpected env refs: %+v", detail.Containers[1].EnvRefs)
	}
	if len(detail.Volumes) != 1 || detail.Volumes[0].Kind != "ConfigMap" || detail.Volumes[0].RefName != "app-config" {
		t.Fatalf("unexpected volumes: %+v", detail.Volumes)
	}
	var linked []string
	for _, l := range detail.Links {
		linked = append(linked, l.Kind+"/"+l.Name)
	}
	joined := strings.Join(linked, ",")
	for _, want := range []string{"ConfigMap/app-config", "ConfigMap/app-env", "Secret/db-secret"} {
		if !strings.Contains(joined, want) {
			t.Errorf("detail.Links missing %q: %v", want, linked)
		}
	}
}

func TestWorkloadAndServiceDetailCarrySelector(t *testing.T) {
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
		},
	}
	if got := deploymentDetail(dep).Selector["app"]; got != "web" {
		t.Fatalf("deployment selector=%v, want app=web", deploymentDetail(dep).Selector)
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web-svc", Namespace: "default"},
		Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "web"}},
	}
	if got := serviceDetail(svc).Selector["app"]; got != "web" {
		t.Fatalf("service selector=%v, want app=web", serviceDetail(svc).Selector)
	}
}
