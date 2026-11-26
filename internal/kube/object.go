package kube

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Object reads one object as the cluster holds it now. The row a person picked
// and the panel behind it can both be behind the object: an edit that is about
// to write it asks first, and a change that arrived meanwhile is merged rather
// than written over.
func (c *Connection) Object(ctx context.Context, resource schema.GroupVersionResource, namespace, name string) (map[string]any, error) {
	if c.dyn == nil {
		return nil, fmt.Errorf("read %s: the connection cannot read it", qualified(namespace, name))
	}
	if resource.Resource == "" {
		return nil, fmt.Errorf("read %s: nothing says where it lives", qualified(namespace, name))
	}
	client := c.dyn.Resource(resource)
	var object *unstructured.Unstructured
	var err error
	if namespace == "" {
		object, err = client.Get(ctx, name, metav1.GetOptions{})
	} else {
		object, err = client.Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	}
	if err != nil {
		// The cluster's words say which object, or that the credentials of
		// this context cannot read it.
		return nil, fmt.Errorf("read %s: %w", qualified(namespace, name), err)
	}
	return object.Object, nil
}
