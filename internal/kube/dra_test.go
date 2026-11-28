package kube

import (
	"context"
	"errors"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/xushc/kubelens/internal/model"
)

func draResource(name, kind string, namespaced bool, verbs ...string) metav1.APIResource {
	if len(verbs) == 0 {
		verbs = []string{"get", "list", "watch"}
	}
	return metav1.APIResource{Name: name, Kind: kind, Namespaced: namespaced, Verbs: verbs}
}

func draLists(version string) []*metav1.APIResourceList {
	return []*metav1.APIResourceList{{
		GroupVersion: "resource.k8s.io/" + version,
		APIResources: []metav1.APIResource{
			draResource("resourceclaims", "ResourceClaim", true),
			draResource("resourceclaimtemplates", "ResourceClaimTemplate", true),
			draResource("deviceclasses", "DeviceClass", false),
			draResource("resourceslices", "ResourceSlice", false),
			draResource("resourceclaims/status", "ResourceClaim", true, "get", "patch"),
			draResource("resourceclaims", "ResourceClaim", true, "list"),
		},
	}}
}

func TestDiscoverPromotesStableDRA(t *testing.T) {
	lists := append(draLists("v1"), &metav1.APIResourceList{
		GroupVersion: "resource.k8s.io/v1beta1",
		APIResources: []metav1.APIResource{
			draResource("resourceclaims", "ResourceClaim", true),
		},
	}, &metav1.APIResourceList{
		GroupVersion: "resource.k8s.io/v1beta2",
		APIResources: []metav1.APIResource{
			draResource("resourceslices", "ResourceSlice", false),
		},
	})
	disco, dyn := draDiscovery(t, lists)
	found, err := Discover(context.Background(), disco, dyn)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	var dra []Kind
	for _, kind := range found {
		if kind.Group == GroupDeviceResources {
			dra = append(dra, kind)
		}
		if kind.Resource.Version != "" && kind.Resource.Version != "v1" && kind.Resource.Group == ResourceGroup {
			t.Errorf("beta kind leaked into the catalog: %s %s", kind.Name, kind.Resource.Version)
		}
	}
	want := []string{KindResourceClaims, KindResourceClaimTemplates, KindDeviceClasses, KindResourceSlices}
	if len(dra) != len(want) {
		t.Fatalf("Device Resources kinds %v, want %v", names(dra), want)
	}
	for i, name := range want {
		kind := dra[i]
		if kind.Name != name {
			t.Errorf("kind %d is %q, want %q", i, kind.Name, name)
		}
		if !kind.Dynamic {
			t.Errorf("%s should stay on the dynamic client", name)
		}
		if kind.Resource.Group != ResourceGroup || kind.Resource.Version != ResourceVersion {
			t.Errorf("%s resource: %s", name, kind.Resource)
		}
	}
	if dra[0].ClusterScoped || dra[1].ClusterScoped || !dra[2].ClusterScoped || !dra[3].ClusterScoped {
		t.Fatalf("scope claims=%v templates=%v classes=%v slices=%v",
			dra[0].ClusterScoped, dra[1].ClusterScoped, dra[2].ClusterScoped, dra[3].ClusterScoped)
	}
	titles := map[string][]string{}
	for _, kind := range dra {
		var got []string
		for _, column := range kind.Columns {
			got = append(got, column.Name)
		}
		titles[kind.Name] = got
	}
	if got := titles[KindResourceClaims]; !sameStrings(got, []string{"Status", "State", "Device Classes"}) {
		t.Errorf("claim columns %v", got)
	}
	if got := titles[KindResourceClaimTemplates]; !sameStrings(got, []string{"Device Classes"}) {
		t.Errorf("template columns %v", got)
	}
	if got := titles[KindDeviceClasses]; !sameStrings(got, []string{"Driver"}) {
		t.Errorf("class columns %v", got)
	}
	if got := titles[KindResourceSlices]; !sameStrings(got, []string{"Driver", "Pool", "Node", "Devices", "Allocated"}) {
		t.Errorf("slice columns %v", got)
	}
	if dra[0].Columns[0].Key() != model.KeyDeviceHealth || dra[0].Columns[1].Key() != model.KeyStatus {
		t.Fatalf("claim keys: health %q state %q", dra[0].Columns[0].Key(), dra[0].Columns[1].Key())
	}
}

func TestDiscoverHidesBetaDRA(t *testing.T) {
	for _, version := range []string{"v1beta1", "v1beta2"} {
		disco, dyn := discoveryFor(t, draLists(version))
		found, err := Discover(context.Background(), disco, dyn)
		if err != nil {
			t.Fatalf("%s discover: %v", version, err)
		}
		for _, kind := range found {
			if kind.Group == GroupDeviceResources || kind.Resource.Group == ResourceGroup {
				t.Errorf("%s showed %s", version, kind.Name)
			}
		}
	}
}

func TestDiscoverHidesForbiddenDRAKind(t *testing.T) {
	disco, dyn := draDiscovery(t, draLists("v1"))
	dyn.PrependReactor("list", "resourceclaims", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(
			schema.GroupResource{Group: ResourceGroup, Resource: "resourceclaims"},
			"", errors.New("no"),
		)
	})
	found, err := Discover(context.Background(), disco, dyn)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	var got []string
	for _, kind := range found {
		if kind.Group == GroupDeviceResources {
			got = append(got, kind.Name)
		}
	}
	want := []string{KindResourceClaimTemplates, KindDeviceClasses, KindResourceSlices}
	if !sameStrings(got, want) {
		t.Fatalf("kinds %v, want %v", got, want)
	}
}

func TestDRARowsMatchLens(t *testing.T) {
	disco, dyn := draDiscovery(t, draLists("v1"))
	found, err := Discover(context.Background(), disco, dyn)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	byName := map[string]Kind{}
	for _, kind := range found {
		byName[kind.Name] = kind
	}
	created := time.Now().Add(-3 * time.Minute)

	pending := unstructuredObject("resource.k8s.io/v1", "ResourceClaim", "default", "gpu", map[string]any{
		"spec": map[string]any{"devices": map[string]any{"requests": []any{
			map[string]any{"exactly": map[string]any{"deviceClassName": "gpu.example.com"}},
		}}},
	})
	pending.SetCreationTimestamp(metav1.NewTime(created))
	row := byName[KindResourceClaims].Row(pending)
	if row.Status != "Pending" || row.Value(model.KeyDeviceHealth) != "" {
		t.Fatalf("pending: status %q health %q", row.Status, row.Value(model.KeyDeviceHealth))
	}
	if row.Value("col:device classes") != "gpu.example.com" {
		t.Fatalf("classes: %q", row.Value("col:device classes"))
	}

	allocated := unstructuredObject("resource.k8s.io/v1", "ResourceClaim", "default", "held", map[string]any{
		"spec": map[string]any{"devices": map[string]any{"requests": []any{
			map[string]any{"exactly": map[string]any{"deviceClassName": "gpu.example.com"}},
			map[string]any{"firstAvailable": []any{
				map[string]any{"deviceClassName": "fallback.example.com"},
			}},
		}}},
		"status": map[string]any{
			"allocation": map[string]any{"devices": map[string]any{"results": []any{
				map[string]any{"driver": "gpu.example.com", "pool": "pool-a", "device": "gpu-0"},
				map[string]any{"driver": "gpu.example.com", "pool": "pool-a", "device": "gpu-0"},
			}}},
			"reservedFor": []any{
				map[string]any{"name": "pod-a", "resource": "pods"},
				map[string]any{"name": "pod-b", "resource": "pods"},
			},
			"devices": []any{map[string]any{
				"driver": "gpu.example.com", "pool": "pool-a", "device": "gpu-0",
				"conditions": []any{map[string]any{
					"type": "Ready", "status": "False", "message": "overheated",
				}},
			}},
		},
	})
	row = byName[KindResourceClaims].Row(allocated)
	if row.Status != "Allocated (reserved: 2)" {
		t.Fatalf("state: %q", row.Status)
	}
	health := row.Value(model.KeyDeviceHealth)
	if health != "Device gpu-0 (gpu.example.com) reports Ready=False: overheated" {
		t.Fatalf("health: %q", health)
	}
	if row.Value("col:device classes") != "fallback.example.com, gpu.example.com" &&
		row.Value("col:device classes") != "gpu.example.com, fallback.example.com" {
		t.Fatalf("classes: %q", row.Value("col:device classes"))
	}
	detail := byName[KindResourceClaims].Detail(allocated)
	if !containsLabel(detail.Fields, "Reserved for", "pod-a, pod-b") {
		t.Fatalf("reserved: %+v", detail.Fields)
	}
	if len(detail.DRADevices) != 1 || detail.DRADevices[0].Name != "gpu-0" {
		t.Fatalf("allocation devices: %+v", detail.DRADevices)
	}
	healthy := unstructuredObject("resource.k8s.io/v1", "ResourceClaim", "default", "ok", map[string]any{
		"status": map[string]any{"allocation": map[string]any{}},
	})
	if byName[KindResourceClaims].Row(healthy).Status != "Allocated" {
		t.Fatalf("allocated: %q", byName[KindResourceClaims].Row(healthy).Status)
	}
	if got := byName[KindResourceClaims].Detail(healthy); containsLabel(got.Fields, "Status", "<none>") {
		t.Fatalf("healthy detail should omit an empty Status field: %+v", got.Fields)
	}

	template := unstructuredObject("resource.k8s.io/v1", "ResourceClaimTemplate", "default", "gpu-template", map[string]any{
		"spec": map[string]any{"spec": map[string]any{"devices": map[string]any{"requests": []any{
			map[string]any{"exactly": map[string]any{"deviceClassName": "gpu.example.com"}},
		}}}},
	})
	if got := byName[KindResourceClaimTemplates].Row(template).Value("col:device classes"); got != "gpu.example.com" {
		t.Fatalf("template classes: %q", got)
	}

	class := unstructuredObject("resource.k8s.io/v1", "DeviceClass", "", "gpu.example.com", map[string]any{
		"spec": map[string]any{
			"selectors": []any{map[string]any{"cel": map[string]any{
				"expression": `device.driver == "other.example.com"`,
			}}},
			"config":               []any{map[string]any{"opaque": map[string]any{"driver": "gpu.example.com"}}},
			"extendedResourceName": "example.com/gpu",
		},
	})
	classRow := byName[KindDeviceClasses].Row(class)
	if got := classRow.Value("col:driver"); got != "gpu.example.com, other.example.com" && got != "other.example.com, gpu.example.com" {
		t.Fatalf("drivers: %q", got)
	}
	classDetail := byName[KindDeviceClasses].Detail(class)
	if !containsLabel(classDetail.Fields, "Extended resource", "example.com/gpu") {
		t.Fatalf("class detail: %+v", classDetail.Fields)
	}
	if !containsText(classDetail.YAML, "kind: DeviceClass") {
		t.Fatalf("yaml:\n%s", classDetail.YAML)
	}

	slice := unstructuredObject("resource.k8s.io/v1", "ResourceSlice", "", "slice-a", map[string]any{
		"spec": map[string]any{
			"driver":   "gpu.example.com",
			"pool":     map[string]any{"name": "pool-a", "generation": int64(2), "resourceSliceCount": int64(1)},
			"nodeName": "worker-1",
			"devices": []any{
				map[string]any{"name": "gpu-0"},
				map[string]any{"name": "gpu-1"},
			},
		},
	})
	sliceKind := byName[KindResourceSlices]
	if sliceKind.sliceAlloc == nil {
		t.Fatal("slice kind has no allocation index")
	}
	before := sliceKind.Row(slice)
	if before.Value("col:driver") != "gpu.example.com" || before.Value("col:pool") != "pool-a" ||
		before.Value("col:node") != "worker-1" || before.Value("col:devices") != "2" || before.Value("col:allocated") != "0" {
		t.Fatalf("slice before index: driver %q pool %q node %q devices %q allocated %q",
			before.Value("col:driver"), before.Value("col:pool"), before.Value("col:node"),
			before.Value("col:devices"), before.Value("col:allocated"))
	}
	sliceKind.sliceAlloc.Store(indexClaims([]unstructured.Unstructured{*allocated}))
	after := sliceKind.Row(slice)
	if after.Value("col:allocated") != "1" {
		t.Fatalf("allocated count: %q", after.Value("col:allocated"))
	}
	sliceDetail := sliceKind.Detail(slice)
	var held model.DRADevice
	for _, dev := range sliceDetail.DRADevices {
		if dev.Name == "gpu-0" {
			held = dev
		}
	}
	if held.ClaimNS != "default" || held.Claim != "held" {
		t.Fatalf("slice device holder: %+v", held)
	}
}

func TestPodResourceClaims(t *testing.T) {
	direct, template := "existing", "gpu-template"
	generated := "gpu-template-pod"
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "talker", Namespace: "default"},
		Spec: corev1.PodSpec{
			ResourceClaims: []corev1.PodResourceClaim{
				{Name: "gpu", ResourceClaimName: &direct},
				{Name: "tmpl", ResourceClaimTemplateName: &template},
			},
			InitContainers: []corev1.Container{{
				Name:      "init",
				Resources: corev1.ResourceRequirements{Claims: []corev1.ResourceClaim{{Name: "gpu"}}},
			}},
			Containers: []corev1.Container{{
				Name: "app",
				Resources: corev1.ResourceRequirements{Claims: []corev1.ResourceClaim{
					{Name: "gpu"}, {Name: "tmpl"},
				}},
			}},
			EphemeralContainers: []corev1.EphemeralContainer{{
				EphemeralContainerCommon: corev1.EphemeralContainerCommon{
					Name:      "debug",
					Resources: corev1.ResourceRequirements{Claims: []corev1.ResourceClaim{{Name: "tmpl"}}},
				},
			}},
		},
		Status: corev1.PodStatus{
			ResourceClaimStatuses: []corev1.PodResourceClaimStatus{{
				Name: "tmpl", ResourceClaimName: &generated,
			}},
		},
	}
	claims := podResourceClaims(pod)
	if len(claims) != 2 {
		t.Fatalf("claims: %+v", claims)
	}
	if claims[0].Source != "claim" || claims[0].Ref != "existing" || claims[0].Claim != "existing" {
		t.Fatalf("direct: %+v", claims[0])
	}
	if claims[0].Containers != "init, app" {
		t.Fatalf("direct containers: %q", claims[0].Containers)
	}
	if claims[1].Source != "template" || claims[1].Ref != "gpu-template" || claims[1].Claim != generated {
		t.Fatalf("template: %+v", claims[1])
	}
	if claims[1].Containers != "app, debug" {
		t.Fatalf("template containers: %q", claims[1].Containers)
	}
	if len(podResourceClaims(&corev1.Pod{})) != 0 {
		t.Fatal("a pod without claims reported some")
	}
}

func TestDevicesForNode(t *testing.T) {
	current := unstructuredObject("resource.k8s.io/v1", "ResourceSlice", "", "new", map[string]any{
		"spec": map[string]any{
			"driver":   "gpu.example.com",
			"pool":     map[string]any{"name": "pool-a", "generation": int64(2)},
			"nodeName": "worker-1",
			"devices": []any{map[string]any{
				"name":       "gpu-0",
				"attributes": map[string]any{"model": map[string]any{"string": "A100"}},
			}},
		},
	})
	stale := unstructuredObject("resource.k8s.io/v1", "ResourceSlice", "", "old", map[string]any{
		"spec": map[string]any{
			"driver":   "gpu.example.com",
			"pool":     map[string]any{"name": "pool-a", "generation": int64(1)},
			"nodeName": "worker-1",
			"devices":  []any{map[string]any{"name": "retired"}},
		},
	})
	other := unstructuredObject("resource.k8s.io/v1", "ResourceSlice", "", "other", map[string]any{
		"spec": map[string]any{
			"driver": "gpu.example.com", "pool": map[string]any{"name": "pool-b", "generation": int64(1)},
			"nodeName": "worker-2",
			"devices":  []any{map[string]any{"name": "elsewhere"}},
		},
	})
	shared := unstructuredObject("resource.k8s.io/v1", "ResourceSlice", "", "all", map[string]any{
		"spec": map[string]any{
			"driver": "net.example.com", "pool": map[string]any{"name": "pool-c", "generation": int64(1)},
			"allNodes": true,
			"devices":  []any{map[string]any{"name": "nic-0"}},
		},
	})
	selected := unstructuredObject("resource.k8s.io/v1", "ResourceSlice", "", "sel", map[string]any{
		"spec": map[string]any{
			"driver": "fpga.example.com", "pool": map[string]any{"name": "pool-d", "generation": int64(1)},
			"nodeSelector": map[string]any{"nodeSelectorTerms": []any{map[string]any{
				"matchExpressions": []any{map[string]any{
					"key": "kubernetes.io/hostname", "operator": "In", "values": []any{"worker-1"},
				}},
			}}},
			"devices": []any{map[string]any{"name": "fpga-0"}},
		},
	})
	claim := unstructuredObject("resource.k8s.io/v1", "ResourceClaim", "default", "held", map[string]any{
		"status": map[string]any{"allocation": map[string]any{"devices": map[string]any{"results": []any{
			map[string]any{"driver": "gpu.example.com", "pool": "pool-a", "device": "gpu-0"},
		}}}},
	})
	devices := DevicesForNode("worker-1", nil, []unstructured.Unstructured{
		*current, *stale, *other, *shared, *selected,
	}, []unstructured.Unstructured{*claim})
	got := map[string]model.DRADevice{}
	for _, dev := range devices {
		got[dev.Name] = dev
	}
	for _, name := range []string{"retired", "elsewhere"} {
		if _, ok := got[name]; ok {
			t.Errorf("included %s: %+v", name, got[name])
		}
	}
	for _, name := range []string{"gpu-0", "nic-0", "fpga-0"} {
		if _, ok := got[name]; !ok {
			t.Errorf("missing %s; have %v", name, got)
		}
	}
	if got["gpu-0"].ClaimNS != "default" || got["gpu-0"].Claim != "held" || got["gpu-0"].Attributes == "" {
		t.Fatalf("gpu-0: %+v", got["gpu-0"])
	}
}

// draDiscovery is discoveryFor with the stable DRA list kinds registered.
// The fake dynamic client panics on List unless the list kind was named up front.
func draDiscovery(t *testing.T, lists []*metav1.APIResourceList) (fakeResources, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	gv := schema.GroupVersion{Group: ResourceGroup, Version: ResourceVersion}
	kinds := map[schema.GroupVersionResource]string{
		CRDResource:                               "CustomResourceDefinitionList",
		gv.WithResource("resourceclaims"):         "ResourceClaimList",
		gv.WithResource("resourceclaimtemplates"): "ResourceClaimTemplateList",
		gv.WithResource("deviceclasses"):          "DeviceClassList",
		gv.WithResource("resourceslices"):         "ResourceSliceList",
	}
	return fakeResources(lists), dynWith(t, kinds, nil)
}

func unstructuredObject(apiVersion, kind, namespace, name string, fields map[string]any) *unstructured.Unstructured {
	object := map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": map[string]any{"name": name}}
	if namespace != "" {
		object["metadata"].(map[string]any)["namespace"] = namespace
	}
	for key, value := range fields {
		object[key] = value
	}
	return &unstructured.Unstructured{Object: object}
}
