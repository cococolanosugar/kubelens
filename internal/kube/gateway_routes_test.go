package kube

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

func TestRoutesForServiceListsEveryKindThatTargetsIt(t *testing.T) {
	httpGVR := schema.GroupVersionResource{Group: gatewayNetworkingGroup, Version: "v1", Resource: "httproutes"}
	grpcGVR := schema.GroupVersionResource{Group: gatewayNetworkingGroup, Version: "v1", Resource: "grpcroutes"}
	tcpGVR := schema.GroupVersionResource{Group: gatewayNetworkingGroup, Version: "v1alpha2", Resource: "tcproutes"}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		httpGVR: "HTTPRouteList",
		grpcGVR: "GRPCRouteList",
		tcpGVR:  "TCPRouteList",
	})
	created := time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339)
	seed := func(gvr schema.GroupVersionResource, obj *unstructured.Unstructured) {
		t.Helper()
		obj.SetCreationTimestamp(metav1.NewTime(time.Now().Add(-3 * time.Minute)))
		if err := dyn.Tracker().Create(gvr, obj, obj.GetNamespace()); err != nil {
			t.Fatalf("seed %s/%s: %v", gvr.Resource, obj.GetName(), err)
		}
	}
	seed(httpGVR, routeObject("HTTPRoute", "v1", "app", "web", created, []any{"example.com"}, []any{
		map[string]any{"name": "frontend"},
		map[string]any{"name": "other"},
	}, "prod", "eg"))
	seed(httpGVR, routeObject("HTTPRoute", "v1", "app", "skip", created, []any{"skip.example.com"}, []any{
		map[string]any{"name": "elsewhere"},
	}, "prod", "eg"))
	seed(grpcGVR, routeObject("GRPCRoute", "v1", "other", "api", created, []any{"api.example.com"}, []any{
		map[string]any{"name": "frontend", "namespace": "app", "kind": "Service"},
	}, "prod", "eg"))
	seed(tcpGVR, routeObject("TCPRoute", "v1alpha2", "app", "db", created, nil, []any{
		map[string]any{"name": "frontend", "group": "core"},
	}, "prod", "eg"))

	conn := &Connection{dyn: dyn, kinds: []Kind{
		{KindName: "Gateway", Resource: schema.GroupVersionResource{Group: gatewayNetworkingGroup, Version: "v1", Resource: "gateways"}},
		{KindName: "HTTPRoute", Resource: httpGVR},
		{KindName: "GRPCRoute", Resource: grpcGVR},
		{KindName: "TCPRoute", Resource: tcpGVR},
	}}
	routes, err := conn.RoutesForService(context.Background(), "app", "frontend")
	if err != nil {
		t.Fatalf("routes: %v", err)
	}
	if len(routes) != 3 {
		t.Fatalf("routes: %+v", routes)
	}
	if routes[0].Kind != "HTTPRoute" || routes[0].Name != "web" || routes[0].Namespace != "app" {
		t.Errorf("first route: %+v", routes[0])
	}
	if routes[0].Hostnames != "example.com" || routes[0].Parents != "prod/eg" {
		t.Errorf("http fields: %+v", routes[0])
	}
	if routes[1].Kind != "GRPCRoute" || routes[1].Name != "api" || routes[1].Namespace != "other" {
		t.Errorf("grpc route: %+v", routes[1])
	}
	if routes[2].Kind != "TCPRoute" || routes[2].Name != "db" {
		t.Errorf("tcp route: %+v", routes[2])
	}
	if routes[2].Hostnames != "<none>" {
		t.Errorf("tcp hostnames: %q", routes[2].Hostnames)
	}
}

func routeObject(kind, version, namespace, name, created string, hostnames, backends []any, parentNS, parent string) *unstructured.Unstructured {
	spec := map[string]any{
		"rules": []any{map[string]any{"backendRefs": backends}},
	}
	if hostnames != nil {
		spec["hostnames"] = hostnames
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": gatewayNetworkingGroup + "/" + version,
		"kind":       kind,
		"metadata": map[string]any{
			"name": name, "namespace": namespace, "creationTimestamp": created,
		},
		"spec": spec,
		"status": map[string]any{
			"parents": []any{map[string]any{
				"parentRef": map[string]any{"name": parent, "namespace": parentNS, "kind": "Gateway"},
			}},
		},
	}}
}
