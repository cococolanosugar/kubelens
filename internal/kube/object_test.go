package kube

import (
	"context"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// TestObjectReadsWhatTheClusterHoldsNow: the freshness check asks for the
// object itself, not the row a watch filled, and gets the cluster's own words.
func TestObjectReadsWhatTheClusterHoldsNow(t *testing.T) {
	resource := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	dyn := dynWith(t, map[schema.GroupVersionResource]string{resource: "ConfigMapList"},
		map[schema.GroupVersionResource][]*unstructured.Unstructured{resource: {{
			Object: map[string]any{
				"apiVersion": "v1",
				"kind":       "ConfigMap",
				"metadata": map[string]any{
					"name": "settings", "namespace": "default", "resourceVersion": "42",
				},
				"data": map[string]any{"color": "green"},
			},
		}}})

	conn := &Connection{dyn: dyn}
	object, err := conn.Object(context.Background(), resource, "default", "settings")
	if err != nil {
		t.Fatal(err)
	}
	if version := ResourceVersionOf(object); version != "42" {
		t.Errorf("the object is at %q, want 42", version)
	}
	data, _ := object["data"].(map[string]any)
	if data["color"] != "green" {
		t.Errorf("the object holds %v, want the cluster's data", object["data"])
	}
}

// TestObjectReportsWhatTheClusterSays: an object that is gone says so, with the
// cluster's own words.
func TestObjectReportsWhatTheClusterSays(t *testing.T) {
	resource := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	conn := &Connection{dyn: dynWith(t, map[schema.GroupVersionResource]string{resource: "ConfigMapList"}, nil)}
	_, err := conn.Object(context.Background(), resource, "default", "missing")
	if err == nil {
		t.Fatal("a missing object read as one")
	}
	if !strings.Contains(err.Error(), "missing") {
		t.Errorf("the error does not name the object: %v", err)
	}
}
