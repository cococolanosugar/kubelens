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

func TestDeviceResourcesCatalogSitsAfterStorage(t *testing.T) {
	found := discoverDRA(t, "v1")
	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)

	storage, devices := -1, -1
	for i, group := range s.groups {
		switch group.name {
		case kube.GroupStorage:
			storage = i
		case kube.GroupDeviceResources:
			devices = i
			if group.dynamic {
				t.Errorf("Device Resources is filed under Custom Resources")
			}
		}
	}
	if storage < 0 || devices != storage+1 {
		t.Fatalf("Storage at %d, Device Resources at %d; groups %v", storage, devices, groupNames(s))
	}
	var got []string
	for _, kind := range s.groups[devices].kinds {
		got = append(got, kind.Name)
	}
	want := []string{
		kube.KindResourceClaims, kube.KindResourceClaimTemplates,
		kube.KindDeviceClasses, kube.KindResourceSlices,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Device Resources kinds %v, want %v", got, want)
	}

	expandCatalog(s)
	tt := ui.NewTester(s.View, 1440, 900)
	for _, text := range []string{
		"DEVICE RESOURCES", "Resource Claims", "Resource Claim Templates",
		"Device Classes", "Resource Slices",
	} {
		if !tt.HasText(text) {
			t.Errorf("catalog missing %q; texts %q", text, tt.Texts())
		}
	}
	if tt.HasText("CUSTOM RESOURCES") {
		t.Errorf("stable DRA was filed as a custom resource; texts %q", tt.Texts())
	}
}

func TestBetaDRAStaysOutOfTheCatalog(t *testing.T) {
	found := discoverDRA(t, "v1beta1")
	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	for _, group := range s.groups {
		if group.name == kube.GroupDeviceResources {
			t.Fatalf("beta cluster showed Device Resources: %+v", group.kinds)
		}
	}
	expandCatalog(s)
	tt := ui.NewTester(s.View, 1440, 900)
	if tt.HasText("DEVICE RESOURCES") || tt.HasText("Resource Claims") {
		t.Errorf("beta catalog shows DRA; texts %q", tt.Texts())
	}
}

func TestResourceClaimTableShowsLensColumns(t *testing.T) {
	found := discoverDRA(t, "v1")
	var claims kube.Kind
	for _, kind := range found {
		if kind.Name == kube.KindResourceClaims {
			claims = kind
		}
	}
	if claims.Row == nil {
		t.Fatal("discovered Resource Claims has no row reader")
	}
	object := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "resource.k8s.io/v1",
		"kind":       "ResourceClaim",
		"metadata":   map[string]any{"name": "gpu", "namespace": "prod"},
		"spec": map[string]any{"devices": map[string]any{"requests": []any{
			map[string]any{"exactly": map[string]any{"deviceClassName": "gpu.example.com"}},
		}}},
		"status": map[string]any{
			"allocation": map[string]any{},
			"devices": []any{map[string]any{
				"driver": "gpu.example.com", "pool": "pool-a", "device": "gpu-0",
				"conditions": []any{map[string]any{"type": "Ready", "status": "False", "message": "overheated"}},
			}},
		},
	}}
	object.SetCreationTimestamp(metav1.NewTime(time.Now().Add(-2 * time.Minute)))
	row := claims.Row(object)

	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	src := d.sources[0]
	src.byKind = map[string][]model.Row{kube.KindResourceClaims: {row}}
	s.setKind(kube.KindResourceClaims)
	src.sent = false
	s.flush()

	var titles []string
	for _, column := range s.columns() {
		titles = append(titles, column.Title)
	}
	want := []string{"Namespace", "Name", "Status", "State", "Device Classes", "Age"}
	if !slices.Equal(titles, want) {
		t.Fatalf("columns %v, want %v", titles, want)
	}
	if len(s.shown) != 1 || s.shown[0].Status != "Allocated" || s.shown[0].Value("col:device classes") != "gpu.example.com" {
		t.Fatalf("shown %+v", s.shown)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, text := range []string{"gpu", "gpu.example.com", "Allocated", "overheated"} {
		if !tt.HasText(text) {
			t.Errorf("claim table missing %q; texts %q", text, tt.Texts())
		}
	}
}

func TestPodDetailShowsResourceClaims(t *testing.T) {
	found := discoverDRA(t, "v1")
	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	src := d.sources[0]
	src.podClaims = []model.PodClaim{{
		Name: "gpu", Source: "claim", Ref: "gpu-claim", Claim: "gpu-claim", Containers: "app",
	}}
	src.claimStates = map[string]string{"gpu-claim": "Allocated"}
	src.rows = []model.Row{model.NewRowOf("default", "talker", "Running", time.Now(), nil)}
	src.sent = false
	// The window opens on Pods without calling SetKind, so the fake still has
	// an empty kind and would describe the row as something other than a Pod.
	src.SetKind(kube.KindPods)
	s.flush()
	s.rowIdx = 0
	s.openDetail()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.draBusy && s.podClaimState["gpu-claim"] == "Allocated" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if s.podClaimState["gpu-claim"] != "Allocated" {
		t.Fatalf("claim state %+v err %q busy %v key %q", s.podClaimState, s.draErr, s.draBusy, s.draKey)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, text := range []string{"RESOURCE CLAIMS", "gpu", "claim", "gpu-claim", "app", "Allocated"} {
		if !tt.HasText(text) {
			t.Errorf("pod detail missing %q; texts %q", text, tt.Texts())
		}
	}
}

func TestNodeDetailShowsDevices(t *testing.T) {
	found := discoverDRA(t, "v1")
	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	src := d.sources[0]
	src.nodeDevices = []model.DRADevice{{
		Name: "gpu-0", Driver: "gpu.example.com", Pool: "pool-a",
		Claim: "held", ClaimNS: "default",
	}}
	src.rows = []model.Row{model.NewRowOf("", "worker-1", "Ready", time.Now(), nil)}
	src.sent = false
	s.setKind(kube.KindNodes)
	s.flush()
	s.rowIdx = 0
	s.openDetail()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.draBusy && s.nodeDevicesFor == "worker-1" && len(s.nodeDevices) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if s.nodeDevicesFor != "worker-1" || len(s.nodeDevices) != 1 {
		t.Fatalf("devices %+v err %q busy %v for %q", s.nodeDevices, s.draErr, s.draBusy, s.nodeDevicesFor)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, text := range []string{"DEVICES", "gpu-0", "gpu.example.com", "pool-a", "default/held"} {
		if !tt.HasText(text) {
			t.Errorf("node detail missing %q; texts %q", text, tt.Texts())
		}
	}
}

func TestResourceClaimDetailListsAllocation(t *testing.T) {
	found := discoverDRA(t, "v1")
	d := &dialer{kinds: found}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Current: true}}, "dev", nil
	}, d.connect)
	s.Start()
	waitLive(t, s)
	src := d.sources[0]
	src.detailKind = "ResourceClaim"
	src.draDevices = []model.DRADevice{{Name: "gpu-0", Driver: "gpu.example.com", Pool: "pool-a"}}
	src.rows = []model.Row{model.NewRowOf("default", "gpu", "Allocated", time.Now(), nil)}
	src.sent = false
	s.setKind(kube.KindResourceClaims)
	s.flush()
	s.rowIdx = 0
	s.openDetail()
	if s.detail == nil || s.detail.Kind != "ResourceClaim" {
		t.Fatalf("detail: %+v", s.detail)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, text := range []string{"ALLOCATION", "gpu-0", "gpu.example.com"} {
		if !tt.HasText(text) {
			t.Errorf("claim detail missing %q; texts %q", text, tt.Texts())
		}
	}
}

func discoverDRA(t *testing.T, version string) []kube.Kind {
	t.Helper()
	lists := []*metav1.APIResourceList{{
		GroupVersion: "resource.k8s.io/" + version,
		APIResources: []metav1.APIResource{
			{Name: "resourceclaims", Kind: "ResourceClaim", Namespaced: true, Verbs: []string{"get", "list", "watch"}},
			{Name: "resourceclaimtemplates", Kind: "ResourceClaimTemplate", Namespaced: true, Verbs: []string{"get", "list", "watch"}},
			{Name: "deviceclasses", Kind: "DeviceClass", Namespaced: false, Verbs: []string{"get", "list", "watch"}},
			{Name: "resourceslices", Kind: "ResourceSlice", Namespaced: false, Verbs: []string{"get", "list", "watch"}},
		},
	}}
	gv := schema.GroupVersion{Group: "resource.k8s.io", Version: "v1"}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		kube.CRDResource:                          "CustomResourceDefinitionList",
		gv.WithResource("resourceclaims"):         "ResourceClaimList",
		gv.WithResource("resourceclaimtemplates"): "ResourceClaimTemplateList",
		gv.WithResource("deviceclasses"):          "DeviceClassList",
		gv.WithResource("resourceslices"):         "ResourceSliceList",
	})
	found, err := kube.Discover(context.Background(), apiLists(lists), dyn)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	return found
}
