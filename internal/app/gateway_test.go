package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

func TestGatewayAPICatalogSitsAfterNetwork(t *testing.T) {
	found := discoverGatewayAPI(t)
	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)

	network, gateway := -1, -1
	for i, group := range s.groups {
		switch group.name {
		case kube.GroupNetwork:
			network = i
		case kube.GroupGatewayAPI:
			gateway = i
			if group.dynamic {
				t.Errorf("Gateway API is filed under Custom Resources")
			}
		}
	}
	if network < 0 || gateway != network+1 {
		t.Fatalf("Network at %d, Gateway API at %d; groups %v", network, gateway, groupNames(s))
	}
	var got []string
	for _, kind := range s.groups[gateway].kinds {
		got = append(got, kind.Name)
	}
	want := []string{"Gateways", "HTTP Routes"}
	if !slices.Equal(got, want) {
		t.Fatalf("Gateway API kinds %v, want %v", got, want)
	}
	// The other API group's Gateway stays under Custom Resources.
	solo := false
	for _, group := range s.groups {
		if group.name == "gateway.solo.io" {
			solo = group.dynamic
		}
	}
	if !solo {
		t.Fatalf("gateway.solo.io should stay a custom-resource group: %+v", s.groups)
	}

	expandCatalog(s)
	tt := ui.NewTester(s.View, 1440, 900)
	for _, text := range []string{"GATEWAY API", "Gateways", "HTTP Routes", "CUSTOM RESOURCES"} {
		if !tt.HasText(text) {
			t.Errorf("catalog missing %q; texts %q", text, tt.Texts())
		}
	}
	if tt.HasText("UDP Routes") || tt.HasText("GATEWAY.NETWORKING.K8S.IO") {
		t.Errorf("catalog shows a kind or heading the cluster does not serve that way; texts %q", tt.Texts())
	}
}

func TestGatewayTableShowsLensColumns(t *testing.T) {
	found := discoverGatewayAPI(t)
	var gateways kube.Kind
	for _, kind := range found {
		if kind.Name == "Gateways" {
			gateways = kind
		}
	}
	if gateways.Row == nil {
		t.Fatal("discovered Gateways has no row reader")
	}
	object := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1",
		"kind":       "Gateway",
		"metadata":   map[string]any{"name": "eg", "namespace": "prod"},
		"spec": map[string]any{
			"gatewayClassName": "eg-class",
			"listeners":        []any{map[string]any{"name": "http"}, map[string]any{"name": "https"}},
		},
		"status": map[string]any{
			"addresses": []any{map[string]any{"value": "192.0.2.1"}},
			"conditions": []any{
				map[string]any{"type": "Programmed", "status": "True"},
			},
		},
	}}
	object.SetCreationTimestamp(metav1.NewTime(time.Now().Add(-2 * time.Minute)))
	row := gateways.Row(object)

	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	src := d.sources[0]
	src.byKind = map[string][]model.Row{"Gateways": {row}}
	s.setKind("Gateways")
	src.sent = false
	s.flush()

	var titles []string
	for _, column := range s.columns() {
		titles = append(titles, column.Title)
	}
	want := []string{"Namespace", "Name", "Class", "Addresses", "Programmed", "Listeners", "Age"}
	if !slices.Equal(titles, want) {
		t.Fatalf("columns %v, want %v", titles, want)
	}
	if len(s.shown) != 1 || s.shown[0].Value("col:class") != "eg-class" {
		t.Fatalf("shown %+v", s.shown)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, text := range []string{"eg", "eg-class", "192.0.2.1", "True"} {
		if !tt.HasText(text) {
			t.Errorf("gateway table missing %q; texts %q", text, tt.Texts())
		}
	}
}

func TestServiceDetailListsGatewayRoutes(t *testing.T) {
	found := discoverGatewayAPI(t)
	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	src := d.sources[0]
	src.rows = []model.Row{model.NewRow(kube.PodsSchema, "default", "frontend", "ClusterIP", time.Now())}
	src.serviceRoutes = []kube.ServiceRoute{{
		Kind:       "HTTPRoute",
		APIVersion: "gateway.networking.k8s.io/v1",
		Namespace:  "default",
		Name:       "web",
		Hostnames:  "example.com",
		Parents:    "prod/eg",
		Age:        "5m",
	}}
	src.sent = false
	s.setKind(kube.KindServices)
	s.flush()
	s.rowIdx = 0
	s.openDetail()
	if s.detail == nil || s.detail.Kind != "Service" {
		t.Fatalf("detail: %+v", s.detail)
	}
	_, _, _, routesTab := s.detailTabPlan()
	if routesTab < 0 {
		t.Fatal("service detail has no Routes tab")
	}
	s.detailTab = routesTab

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.serviceRoutesBusy && s.serviceRoutesFor == "default/frontend" && len(s.serviceRoutes) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(s.serviceRoutes) != 1 || s.serviceRoutes[0].Name != "web" {
		t.Fatalf("routes %+v err %q busy %v for %q", s.serviceRoutes, s.serviceRoutesErr, s.serviceRoutesBusy, s.serviceRoutesFor)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, text := range []string{"Routes", "HTTPRoute", "default/web", "example.com", "prod/eg"} {
		if !tt.HasText(text) {
			t.Errorf("routes tab missing %q; texts %q", text, tt.Texts())
		}
	}
	if err := tt.Click("default/web"); err != nil {
		t.Fatal(err)
	}
	if s.kind != "HTTP Routes" {
		t.Fatalf("click opened %q, want HTTP Routes", s.kind)
	}
}

func TestServiceDetailSaysWhenNothingRoutesToIt(t *testing.T) {
	found := discoverGatewayAPI(t)
	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	src := d.sources[0]
	src.rows = []model.Row{model.NewRow(kube.PodsSchema, "default", "frontend", "ClusterIP", time.Now())}
	src.sent = false
	s.setKind(kube.KindServices)
	s.flush()
	s.rowIdx = 0
	s.openDetail()
	_, _, _, routesTab := s.detailTabPlan()
	s.detailTab = routesTab
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.serviceRoutesBusy && s.serviceRoutesFor == "default/frontend" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("No routes") {
		t.Fatalf("empty routes tab; texts %q err %q", tt.Texts(), s.serviceRoutesErr)
	}
}

func discoverGatewayAPI(t *testing.T) []kube.Kind {
	t.Helper()
	lists := []*metav1.APIResourceList{{
		GroupVersion: "gateway.networking.k8s.io/v1",
		APIResources: []metav1.APIResource{
			{Name: "gateways", Kind: "Gateway", Namespaced: true, Verbs: []string{"get", "list", "watch"}},
			{Name: "httproutes", Kind: "HTTPRoute", Namespaced: true, Verbs: []string{"get", "list", "watch"}},
		},
	}, {
		GroupVersion: "gateway.solo.io/v1",
		APIResources: []metav1.APIResource{
			{Name: "gateways", Kind: "Gateway", Namespaced: true, Verbs: []string{"get", "list", "watch"}},
		},
	}}
	crds := []*unstructured.Unstructured{
		gatewayCRD("gateway.networking.k8s.io", "gateways", "Gateway"),
		gatewayCRD("gateway.networking.k8s.io", "httproutes", "HTTPRoute"),
		gatewayCRD("gateway.solo.io", "gateways", "Gateway"),
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{
			kube.CRDResource: "CustomResourceDefinitionList",
		})
	for _, crd := range crds {
		if err := dyn.Tracker().Create(kube.CRDResource, crd, ""); err != nil {
			t.Fatalf("seed crd: %v", err)
		}
	}
	found, err := kube.Discover(context.Background(), apiLists(lists), dyn)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	return found
}

type apiLists []*metav1.APIResourceList

func (a apiLists) ServerPreferredResources() ([]*metav1.APIResourceList, error) { return a, nil }

func gatewayCRD(group, plural, kind string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apiextensions.k8s.io/v1",
		"kind":       "CustomResourceDefinition",
		"metadata":   map[string]any{"name": plural + "." + group},
		"spec": map[string]any{
			"group": group,
			"names": map[string]any{"plural": plural, "kind": kind},
			"versions": []any{map[string]any{
				"name": "v1", "served": true, "storage": true,
			}},
		},
	}}
}

func groupNames(s *State) []string {
	names := make([]string, 0, len(s.groups))
	for _, group := range s.groups {
		names = append(names, group.name)
	}
	return names
}
