package kube

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/xushc/kubelens/internal/model"
)

func gatewayResource(name, kind string, namespaced bool) metav1.APIResource {
	return metav1.APIResource{
		Name: name, Kind: kind, Namespaced: namespaced,
		Verbs: []string{"get", "list", "watch"},
	}
}

func TestDiscoverPromotesGatewayAPIIntoItsOwnGroup(t *testing.T) {
	lists := []*metav1.APIResourceList{
		{
			GroupVersion: "gateway.solo.io/v1",
			APIResources: []metav1.APIResource{
				gatewayResource("gateways", "Gateway", true),
			},
		},
		{
			GroupVersion: "gateway.networking.k8s.io/v1",
			APIResources: []metav1.APIResource{
				gatewayResource("gateways", "Gateway", true),
				gatewayResource("gatewayclasses", "GatewayClass", false),
				gatewayResource("httproutes", "HTTPRoute", true),
				gatewayResource("tcproutes", "TCPRoute", true),
				gatewayResource("referencegrants", "ReferenceGrant", true),
				// Listable but not watchable: the catalog does not browse it.
				{Name: "backendtlspolicies", Kind: "BackendTLSPolicy", Namespaced: true, Verbs: []string{"list"}},
			},
		},
	}
	disco, dyn := discoveryFor(t, lists,
		crdObject("gateway.solo.io", "gateways", "Gateway", nil),
		crdObject("gateway.networking.k8s.io", "gateways", "Gateway", nil),
		crdObject("gateway.networking.k8s.io", "gatewayclasses", "GatewayClass", nil),
		crdObject("gateway.networking.k8s.io", "httproutes", "HTTPRoute", nil),
		crdObject("gateway.networking.k8s.io", "referencegrants", "ReferenceGrant", nil),
		crdObject("gateway.networking.k8s.io", "backendtlspolicies", "BackendTLSPolicy", nil),
		crdObject("gateway.networking.k8s.io", "tcproutes", "TCPRoute", nil),
	)

	found, err := Discover(context.Background(), disco, dyn)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	var gateway []Kind
	for _, kind := range found {
		if kind.Group == GroupGatewayAPI {
			gateway = append(gateway, kind)
		}
	}
	want := []string{"Gateways", "Gateway Classes", "HTTP Routes", "TCP Routes", "Reference Grants"}
	if len(gateway) != len(want) {
		t.Fatalf("Gateway API kinds %v, want %v", names(gateway), want)
	}
	for i, name := range want {
		kind := gateway[i]
		if kind.Name != name {
			t.Errorf("kind %d is %q, want %q", i, kind.Name, name)
		}
		if !kind.Dynamic {
			t.Errorf("%s should stay on the dynamic client", name)
		}
		if kind.Resource.Group != gatewayNetworkingGroup {
			t.Errorf("%s resource group: %s", name, kind.Resource.Group)
		}
	}
	if gateway[0].ClusterScoped || !gateway[1].ClusterScoped {
		t.Fatalf("scope: gateways cluster=%v class cluster=%v", gateway[0].ClusterScoped, gateway[1].ClusterScoped)
	}
	// UDP is not installed, and BackendTLSPolicy cannot be watched.
	for _, gone := range []string{"UDP Routes", "Backend TLS Policies", "gRPC Routes", "TLS Routes", "Listener Sets"} {
		for _, kind := range found {
			if kind.Name == gone {
				t.Errorf("catalog shows %s without a watchable CRD", gone)
			}
		}
	}
	// The other project's Gateway keeps a qualified name so Lens can keep "Gateways".
	var solo Kind
	for _, kind := range found {
		if kind.Resource.Group == "gateway.solo.io" {
			solo = kind
		}
	}
	if solo.Name != "Gateways (gateway.solo.io)" || solo.Group != "gateway.solo.io" {
		t.Fatalf("solo.io gateway: %+v", solo)
	}
	// Curated columns, not the empty printer-column fallback.
	titles := map[string][]string{}
	for _, kind := range gateway {
		var names []string
		for _, column := range kind.Columns {
			names = append(names, column.Name)
		}
		titles[kind.Name] = names
	}
	if got, want := titles["Gateways"], []string{"Class", "Addresses", "Programmed", "Listeners"}; !sameStrings(got, want) {
		t.Errorf("Gateway columns %v, want %v", got, want)
	}
	if got, want := titles["HTTP Routes"], []string{"Hostnames", "Parent Gateways", "Rules"}; !sameStrings(got, want) {
		t.Errorf("HTTPRoute columns %v, want %v", got, want)
	}
}

func TestGatewayRowsUseLensColumns(t *testing.T) {
	kind := styledGateway("Gateway", "gateways", "v1", true)
	object := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1",
		"kind":       "Gateway",
		"metadata": map[string]any{
			"name": "eg", "namespace": "prod",
		},
		"spec": map[string]any{
			"gatewayClassName": "eg-class",
			"listeners":        []any{map[string]any{"name": "http"}, map[string]any{"name": "https"}},
		},
		"status": map[string]any{
			"addresses": []any{
				map[string]any{"type": "IPAddress", "value": "192.0.2.1"},
				map[string]any{"type": "IPAddress", "value": "192.0.2.2"},
			},
			"conditions": []any{
				map[string]any{"type": "Accepted", "status": "True"},
				map[string]any{"type": "Programmed", "status": "True"},
			},
		},
	}}
	object.SetCreationTimestamp(metav1.NewTime(time.Now().Add(-5 * time.Minute)))

	row := kind.Row(object)
	if row.Name != "eg" || row.Namespace != "prod" {
		t.Fatalf("row identity: %+v", row)
	}
	if row.Status != "True" {
		t.Fatalf("programmed status: %q", row.Status)
	}
	if got := row.Value("col:class"); got != "eg-class" {
		t.Errorf("class: %q", got)
	}
	if got := row.Value("col:addresses"); got != "192.0.2.1, 192.0.2.2" {
		t.Errorf("addresses: %q", got)
	}
	if got := row.Value("col:programmed"); got != "True" {
		t.Errorf("programmed: %q", got)
	}
	if got := row.Value("col:listeners"); got != "2" {
		t.Errorf("listeners: %q", got)
	}
	if got := row.Value(model.KeyAge); got == "" || got == "<none>" {
		t.Errorf("age: %q", got)
	}

	detail := kind.Detail(object)
	if detail.Kind != "Gateway" || detail.Status != "True" {
		t.Fatalf("detail: %+v", detail)
	}
	if !containsLabel(detail.Fields, "Class", "eg-class") || !containsLabel(detail.Fields, "Listeners", "2") {
		t.Fatalf("detail fields: %+v", detail.Fields)
	}
	if !containsText(detail.YAML, "kind: Gateway") || !containsText(detail.YAML, "gatewayClassName: eg-class") {
		t.Fatalf("yaml:\n%s", detail.YAML)
	}
}

func TestHTTPRouteRowReadsParentsAndRules(t *testing.T) {
	kind := styledGateway("HTTPRoute", "httproutes", "v1", true)
	object := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1",
		"kind":       "HTTPRoute",
		"metadata":   map[string]any{"name": "web", "namespace": "app"},
		"spec": map[string]any{
			"hostnames": []any{"example.com", "www.example.com"},
			"parentRefs": []any{
				map[string]any{"name": "eg", "namespace": "prod", "kind": "Gateway"},
			},
			"rules": []any{
				map[string]any{"backendRefs": []any{map[string]any{"name": "web"}}},
				map[string]any{"backendRefs": []any{map[string]any{"name": "web"}}},
			},
		},
		"status": map[string]any{
			"parents": []any{map[string]any{
				"parentRef": map[string]any{"name": "eg", "namespace": "prod", "kind": "Gateway"},
				"conditions": []any{
					map[string]any{"type": "Accepted", "status": "True"},
				},
			}},
		},
	}}
	row := kind.Row(object)
	if got := row.Value("col:hostnames"); got != "example.com, www.example.com" {
		t.Errorf("hostnames: %q", got)
	}
	if got := row.Value("col:parent gateways"); got != "prod/eg" {
		t.Errorf("parents: %q", got)
	}
	if got := row.Value("col:rules"); got != "2" {
		t.Errorf("rules: %q", got)
	}
}

func styledGateway(kind, resource, version string, namespaced bool) Kind {
	k := dynamicKind(schema.GroupVersion{Group: gatewayNetworkingGroup, Version: version},
		metav1.APIResource{Name: resource, Kind: kind, Namespaced: namespaced}, nil)
	if !styleGatewayAPI(&k) {
		panic("style " + kind)
	}
	return k
}

func sameStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
