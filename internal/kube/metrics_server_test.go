package kube

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	fakedynamic "k8s.io/client-go/dynamic/fake"
)

func TestLiveMetricsReadsNodeAndPodUsage(t *testing.T) {
	scheme := runtime.NewScheme()
	gvrToListKind := map[schema.GroupVersionResource]string{
		nodeMetricsGVR: "NodeMetricsList",
		podMetricsGVR:  "PodMetricsList",
	}
	nodeMetric := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "metrics.k8s.io/v1beta1",
		"kind":       "NodeMetrics",
		"metadata":   map[string]any{"name": "worker-1"},
		"usage":      map[string]any{"cpu": "250m", "memory": "512Mi"},
	}}
	podMetric := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "metrics.k8s.io/v1beta1",
		"kind":       "PodMetrics",
		"metadata":   map[string]any{"name": "api-1", "namespace": "default"},
		"containers": []any{
			map[string]any{"name": "app", "usage": map[string]any{"cpu": "100m", "memory": "128Mi"}},
			map[string]any{"name": "sidecar", "usage": map[string]any{"cpu": "50m", "memory": "64Mi"}},
		},
	}}
	dyn := fakedynamic.NewSimpleDynamicClientWithCustomListKinds(scheme, gvrToListKind)
	if _, err := dyn.Resource(nodeMetricsGVR).Create(context.Background(), nodeMetric, metav1.CreateOptions{}); err != nil {
		t.Fatalf("seed node metric: %v", err)
	}
	if _, err := dyn.Resource(podMetricsGVR).Namespace("default").Create(context.Background(), podMetric, metav1.CreateOptions{}); err != nil {
		t.Fatalf("seed pod metric: %v", err)
	}
	conn := &Connection{dyn: dyn}

	snap, err := conn.LiveMetrics(context.Background())
	if err != nil {
		t.Fatalf("LiveMetrics: %v", err)
	}
	if !snap.Available {
		t.Fatal("expected Available=true")
	}
	if got := snap.Nodes["worker-1"]; got.CPUMillis != 250 || got.MemBytes != 512*1024*1024 {
		t.Errorf("worker-1 usage = %+v, want 250m / 512Mi", got)
	}
	if got := snap.Pods["default/api-1"]; got.CPUMillis != 150 || got.MemBytes != 192*1024*1024 {
		t.Errorf("default/api-1 usage = %+v, want 150m / 192Mi", got)
	}
}
