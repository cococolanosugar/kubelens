package kube

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// ApplyOptions choose the object a server-side apply writes, and whether the
// cluster only checks it.
type ApplyOptions struct {
	// Resource is where the API serves the object: a kind the window browses,
	// or one it only creates, as a namespace.
	Resource schema.GroupVersionResource
	// Namespace is empty for a cluster-scoped object.
	Namespace string
	// Object is the object as the editor holds it, with its apiVersion, kind
	// and name.
	Object map[string]any
	// DryRun checks the object without writing it: the cluster validates it as
	// it would write it, and says what it would refuse.
	DryRun bool
	// Force takes over the fields another manager owns, which is what a
	// server-side apply conflict asks the user to decide. It is never set
	// without that decision.
	Force bool
}

// applyFieldManager names who wrote the fields: the window, so a later apply
// that leaves a field alone does not fight another manager over it.
const applyFieldManager = "kubelens"

// KindResource is where the API serves a catalog kind, or false when the window
// does not browse it.
func KindResource(name string) (schema.GroupVersionResource, bool) {
	kind, ok := kindNamed(name)
	if !ok {
		return schema.GroupVersionResource{}, false
	}
	return kind.Resource, true
}

// Apply writes an object with server-side apply, or checks it when DryRun says
// so. A dry run is the cluster's own validation of the exact object: what it
// refuses, it refuses here, in its own words.
func (c *Connection) Apply(ctx context.Context, o ApplyOptions) (map[string]any, error) {
	if c.dyn == nil {
		return nil, fmt.Errorf("apply: the connection cannot write")
	}
	object := &unstructured.Unstructured{Object: o.Object}
	name := object.GetName()
	if name == "" {
		return nil, fmt.Errorf("apply: the object has no name")
	}
	if object.GetKind() == "" || object.GetAPIVersion() == "" {
		return nil, fmt.Errorf("apply %s: the object has no apiVersion or kind", name)
	}
	if o.Resource.Resource == "" {
		return nil, fmt.Errorf("apply %s: nothing says where the object goes", name)
	}
	// An apply writes fields, not a version. A resourceVersion the object
	// carried from an older read would make the cluster refuse the write as
	// stale (status alone moves it), while what changed since that read is the
	// freshness check's to notice, and the merge's to reconcile.
	if metadata, ok := object.Object["metadata"].(map[string]any); ok {
		delete(metadata, "resourceVersion")
	}
	options := metav1.ApplyOptions{FieldManager: applyFieldManager}
	if o.Force {
		options.Force = true
	}
	verb := "apply"
	if o.DryRun {
		options.DryRun = []string{metav1.DryRunAll}
		verb = "check"
	}
	var applied *unstructured.Unstructured
	var err error
	resource := c.dyn.Resource(o.Resource)
	if o.Namespace == "" {
		applied, err = resource.Apply(ctx, name, object, options)
	} else {
		applied, err = resource.Namespace(o.Namespace).Apply(ctx, name, object, options)
	}
	if err != nil {
		// The cluster's message is the point: it says which field it refused,
		// and a conflict says another manager wrote it.
		return nil, fmt.Errorf("%s %s %s: %w", verb, o.Resource.Resource, qualified(o.Namespace, name), err)
	}
	return applied.Object, nil
}
