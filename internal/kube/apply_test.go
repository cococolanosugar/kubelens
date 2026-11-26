package kube

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

// Server-side apply is how the window writes an edited object: the cluster
// decides what the object becomes, and a dry run is that decision without the
// write.

func applyTestObject(name string) map[string]any {
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata":   map[string]any{"name": name, "namespace": "default"},
	}
}

// applyTestConnection is a cluster that answers an apply with the object it was
// sent, as a server-side apply does, and keeps the action for the test to read.
func applyTestConnection(t *testing.T) (*Connection, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	client := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme())
	client.PrependReactor("patch", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		patch := action.(k8stesting.PatchAction)
		object := map[string]any{}
		if err := json.Unmarshal(patch.GetPatch(), &object); err != nil {
			return true, nil, err
		}
		return true, &unstructured.Unstructured{Object: object}, nil
	})
	return &Connection{dyn: client}, client
}

func TestApplyWritesTheObject(t *testing.T) {
	conn, _ := applyTestConnection(t)
	object := applyTestObject("api")
	object["metadata"].(map[string]any)["labels"] = map[string]any{"edited": "yes"}

	resource, ok := KindResource(KindPods)
	if !ok {
		t.Fatal("pods are not a kind")
	}
	applied, err := conn.Apply(context.Background(), ApplyOptions{
		Resource: resource, Namespace: "default", Object: object,
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied == nil {
		t.Fatal("apply returned no object")
	}
	if name, _, _ := unstructured.NestedString(applied, "metadata", "name"); name != "api" {
		t.Errorf("applied %q, want api", name)
	}
}

func TestADryRunIsAFlagAndNotAWrite(t *testing.T) {
	conn, fake := applyTestConnection(t)
	pods, _ := KindResource(KindPods)
	if _, err := conn.Apply(context.Background(), ApplyOptions{
		Resource: pods, Namespace: "default", Object: applyTestObject("api"), DryRun: true,
	}); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	actions := fake.Actions()
	if len(actions) != 1 {
		t.Fatalf("%d actions, want one apply", len(actions))
	}
	patch, ok := actions[0].(k8stesting.PatchActionImpl)
	if !ok {
		t.Fatalf("the action is %T, want a patch", actions[0])
	}
	if patch.GetPatchType() != types.ApplyPatchType {
		t.Errorf("the patch is %q, want server-side apply", patch.GetPatchType())
	}
	if len(patch.PatchOptions.DryRun) != 1 || patch.PatchOptions.DryRun[0] != metav1.DryRunAll {
		t.Errorf("the dry run flag is %v, want DryRunAll", patch.PatchOptions.DryRun)
	}
	if patch.PatchOptions.FieldManager != applyFieldManager {
		t.Errorf("the field manager is %q, want %q", patch.PatchOptions.FieldManager, applyFieldManager)
	}
}

func TestApplySaysWhatTheObjectIsMissing(t *testing.T) {
	conn, _ := applyTestConnection(t)
	pods, _ := KindResource(KindPods)
	_, err := conn.Apply(context.Background(), ApplyOptions{Resource: pods, Namespace: "default", Object: applyTestObject("")})
	if err == nil || !strings.Contains(err.Error(), "no name") {
		t.Errorf("applying an object without a name said %v", err)
	}
	if _, ok := KindResource("Gadgets"); ok {
		t.Error("an unknown kind has a resource")
	}
}

func TestClusterScopedKindsApplyWithoutANamespace(t *testing.T) {
	conn, _ := applyTestConnection(t)
	object := map[string]any{
		"apiVersion": "v1",
		"kind":       "Node",
		"metadata":   map[string]any{"name": "desktop-control-plane"},
	}
	nodes, _ := KindResource(KindNodes)
	if _, err := conn.Apply(context.Background(), ApplyOptions{Resource: nodes, Object: object}); err != nil {
		t.Fatalf("apply a node: %v", err)
	}
}

// TestAnApplyLeavesTheVersionOut: an apply writes fields, not a version. A
// resourceVersion carried from an older read would make the cluster refuse the
// write as stale, and the freshness check is what notices that, not the write.
func TestAnApplyLeavesTheVersionOut(t *testing.T) {
	conn, fake := applyTestConnection(t)
	object := applyTestObject("api")
	object["metadata"].(map[string]any)["resourceVersion"] = "12345"
	pods, _ := KindResource(KindPods)

	applied, err := conn.Apply(context.Background(), ApplyOptions{
		Resource: pods, Namespace: "default", Object: object,
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if version, _, _ := unstructured.NestedString(applied, "metadata", "resourceVersion"); version != "" {
		t.Errorf("the write carried resourceVersion %q, want none", version)
	}
	actions := fake.Actions()
	patch := actions[len(actions)-1].(k8stesting.PatchActionImpl)
	sent := map[string]any{}
	if err := json.Unmarshal(patch.GetPatch(), &sent); err != nil {
		t.Fatalf("the patch is not JSON: %v", err)
	}
	metadata, _ := sent["metadata"].(map[string]any)
	if _, ok := metadata["resourceVersion"]; ok {
		t.Errorf("the sent object carries a resourceVersion: %v", metadata)
	}
}
