package kube

import (
	"context"
	"errors"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// TestConnectionToleratesCredentialsThatMayNotListNamespaces covers the common
// RBAC case: the cluster answers, the namespace list is forbidden, and the
// window still watches pods (DESIGN §8).
func TestConnectionToleratesCredentialsThatMayNotListNamespaces(t *testing.T) {
	client := fake.NewSimpleClientset()
	client.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(
			schema.GroupResource{Resource: "namespaces"}, "", errors.New("not allowed"))
	})

	c, err := newConnection(context.Background(), client)
	if err != nil {
		t.Fatalf("connect with a forbidden namespace list: %v", err)
	}
	if names := c.Namespaces(); len(names) != 0 {
		t.Errorf("namespaces %v, want none", names)
	}
	if c.NamespaceError() == "" {
		t.Error("namespace error is empty, want the reason the list failed")
	}
}

// TestConnectionFailsWhenTheClusterDoesNotAnswer covers the other case: an API
// server that is not there is not an empty cluster, and says so.
func TestConnectionFailsWhenTheClusterDoesNotAnswer(t *testing.T) {
	client := fake.NewSimpleClientset()
	client.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("dial tcp 127.0.0.1:52327: connect: connection refused")
	})

	if _, err := newConnection(context.Background(), client); err == nil {
		t.Fatal("connect to a refused port returned no error")
	}
}
