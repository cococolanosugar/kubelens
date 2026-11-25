package kube

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// ApplyOptions choose the object a server-side apply writes, and whether the
// cluster only checks it.
type ApplyOptions struct {
	// Kind is the catalog's name of the kind, as the sidebar lists it.
	Kind      string
	Namespace string
	// Object is the object as the editor holds it, with its apiVersion, kind
	// and name.
	Object map[string]any
	// DryRun checks the object without writing it: the cluster validates it as
	// it would write it, and says what it would refuse.
	DryRun bool
}

// applyFieldManager names who wrote the fields: the window, so a later apply
// that leaves a field alone does not fight another manager over it.
const applyFieldManager = "kubelens"

// Apply writes an object with server-side apply, or checks it when DryRun says
// so. A dry run is the cluster's own validation of the exact object: what it
// refuses, it refuses here, in its own words.
func (c *Connection) Apply(ctx context.Context, o ApplyOptions) (map[string]any, error) {
	kind, ok := kindNamed(o.Kind)
	if !ok {
		return nil, fmt.Errorf("apply: %q is not a kind the window knows", o.Kind)
	}
	if c.dyn == nil {
		return nil, fmt.Errorf("apply %s: the connection cannot write", o.Kind)
	}
	object := &unstructured.Unstructured{Object: o.Object}
	name := object.GetName()
	if name == "" {
		return nil, fmt.Errorf("apply %s: the object has no name", o.Kind)
	}
	if object.GetKind() == "" || object.GetAPIVersion() == "" {
		return nil, fmt.Errorf("apply %s %s: the object has no apiVersion or kind", o.Kind, name)
	}
	options := metav1.ApplyOptions{FieldManager: applyFieldManager}
	verb := "apply"
	if o.DryRun {
		options.DryRun = []string{metav1.DryRunAll}
		verb = "check"
	}
	var applied *unstructured.Unstructured
	resource := c.dyn.Resource(kind.Resource)
	var err error
	if o.Namespace == "" || kind.ClusterScoped {
		applied, err = resource.Apply(ctx, name, object, options)
	} else {
		applied, err = resource.Namespace(o.Namespace).Apply(ctx, name, object, options)
	}
	if err != nil {
		// The cluster's message is the point: it says which field it refused,
		// and a conflict says another manager wrote it.
		return nil, fmt.Errorf("%s %s %s: %w", verb, o.Kind, qualified(o.Namespace, name), err)
	}
	return applied.Object, nil
}
