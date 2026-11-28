package kube

import (
	"context"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func testDeployment(ns, name string, containers ...corev1.Container) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels:    map[string]string{"app": name},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr(int32(2)),
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: containers,
				},
			},
		},
		Status: appsv1.DeploymentStatus{
			ReadyReplicas:     2,
			UpdatedReplicas:   2,
			AvailableReplicas: 2,
		},
	}
}

func TestListAndGetDeployments(t *testing.T) {
	d1 := testDeployment("prod", "web", corev1.Container{Name: "web", Image: "ghcr.io/acme/web:v1.0.0"})
	d2 := testDeployment("default", "api",
		corev1.Container{Name: "api", Image: "ghcr.io/acme/api:v2"},
		corev1.Container{Name: "proxy", Image: "envoyproxy/envoy:v1.30"},
	)
	d2.Spec.Template.Spec.InitContainers = []corev1.Container{{Name: "init-db", Image: "busybox:1.36"}}

	client := fake.NewClientset(d1, d2)
	ctx := context.Background()

	all, err := ListDeployments(ctx, client, "", "")
	if err != nil {
		t.Fatalf("ListDeployments all: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("got %d deployments, want 2", len(all))
	}
	if all[0].Namespace != "default" || all[0].Name != "api" || all[1].Namespace != "prod" {
		t.Fatalf("unexpected sort order: %+v", all)
	}
	if len(all[0].Containers) != 3 || !all[0].Containers[0].Init || all[0].Containers[0].Name != "init-db" {
		t.Fatalf("unexpected container summary: %+v", all[0].Containers)
	}

	filtered, err := ListDeployments(ctx, client, "prod", "app=web")
	if err != nil {
		t.Fatalf("ListDeployments filtered: %v", err)
	}
	if len(filtered) != 1 || filtered[0].Name != "web" {
		t.Fatalf("unexpected filtered deployments: %+v", filtered)
	}

	got, err := GetDeployment(ctx, client, "prod", "web")
	if err != nil {
		t.Fatalf("GetDeployment: %v", err)
	}
	if got.Replicas != 2 || got.Containers[0].Image != "ghcr.io/acme/web:v1.0.0" {
		t.Fatalf("unexpected deployment detail: %+v", got)
	}
}

func TestSetDeploymentImage(t *testing.T) {
	single := testDeployment("default", "web", corev1.Container{Name: "web", Image: "nginx:1.25"})
	multi := testDeployment("default", "api",
		corev1.Container{Name: "api", Image: "ghcr.io/acme/api:v1"},
		corev1.Container{Name: "sidecar", Image: "busybox:1.35"},
	)
	multi.Spec.Template.Spec.InitContainers = []corev1.Container{{Name: "migrate", Image: "ghcr.io/acme/migrate:v1"}}

	client := fake.NewClientset(single, multi)
	ctx := context.Background()

	// Single container deployment allows omitting container name.
	res, err := SetDeploymentImage(ctx, client, SetDeploymentImageOptions{
		Namespace: "default",
		Name:      "web",
		Image:     "nginx:1.27.3",
	})
	if err != nil {
		t.Fatalf("SetDeploymentImage single: %v", err)
	}
	if res.Container != "web" || res.PreviousImage != "nginx:1.25" || res.Image != "nginx:1.27.3" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Deployment.Containers[0].Image != "nginx:1.27.3" {
		t.Fatalf("patched deployment kept old image: %+v", res.Deployment)
	}

	// Multi-container deployment refuses empty container name.
	if _, err := SetDeploymentImage(ctx, client, SetDeploymentImageOptions{
		Namespace: "default",
		Name:      "api",
		Image:     "ghcr.io/acme/api:v2",
	}); err == nil || !strings.Contains(err.Error(), "specify container") {
		t.Fatalf("expected ambiguity error for multi-container deployment, got %v", err)
	}

	// Explicit container updates only that container, leaving sibling & init intact.
	res, err = SetDeploymentImage(ctx, client, SetDeploymentImageOptions{
		Namespace: "default",
		Name:      "api",
		Container: "sidecar",
		Image:     "busybox:1.37",
	})
	if err != nil {
		t.Fatalf("SetDeploymentImage multi: %v", err)
	}
	if res.PreviousImage != "busybox:1.35" || res.Image != "busybox:1.37" {
		t.Fatalf("unexpected sidecar result: %+v", res)
	}
	gotAPI, err := GetDeployment(ctx, client, "default", "api")
	if err != nil {
		t.Fatalf("GetDeployment api: %v", err)
	}
	if gotAPI.Containers[1].Image != "ghcr.io/acme/api:v1" || gotAPI.Containers[2].Image != "busybox:1.37" {
		t.Fatalf("unexpected images after sidecar patch: %+v", gotAPI.Containers)
	}

	// Init container update by name.
	res, err = SetDeploymentImage(ctx, client, SetDeploymentImageOptions{
		Namespace: "default",
		Name:      "api",
		Container: "migrate",
		Image:     "ghcr.io/acme/migrate:v2",
	})
	if err != nil {
		t.Fatalf("SetDeploymentImage init: %v", err)
	}
	if res.PreviousImage != "ghcr.io/acme/migrate:v1" {
		t.Fatalf("unexpected init previous image: %+v", res)
	}

	// Validation errors.
	for _, bad := range []SetDeploymentImageOptions{
		{Namespace: "", Name: "web", Image: "nginx:1.27"},
		{Namespace: "default", Name: "", Image: "nginx:1.27"},
		{Namespace: "default", Name: "web", Image: "nginx:1.27 --extra"},
		{Namespace: "default", Name: "web", Container: "missing", Image: "nginx:1.27"},
	} {
		if _, err := SetDeploymentImage(ctx, client, bad); err == nil {
			t.Errorf("expected validation/lookup error for %+v", bad)
		}
	}
}
