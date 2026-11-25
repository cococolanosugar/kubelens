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
	"k8s.io/client-go/kubernetes/fake"

	"github.com/xushc/kubelens/internal/model"
)

// fakeResources answers discovery with the resource lists a test wrote.
type fakeResources []*metav1.APIResourceList

func (f fakeResources) ServerPreferredResources() ([]*metav1.APIResourceList, error) {
	return f, nil
}

// crdObject writes the CustomResourceDefinition a cluster stores for one kind.
func crdObject(group, plural, kind string, columns []any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apiextensions.k8s.io/v1",
		"kind":       "CustomResourceDefinition",
		"metadata": map[string]any{
			"name": plural + "." + group,
		},
		"spec": map[string]any{
			"group": group,
			"names": map[string]any{"plural": plural, "kind": kind},
			"versions": []any{map[string]any{
				"name":                     "v1",
				"served":                   true,
				"storage":                  true,
				"additionalPrinterColumns": columns,
			}},
		},
	}}
}

// dynWith seeds a fake dynamic client with objects, each filed under the
// resource a test names: the fake guesses a resource name from the kind, which
// would file a Gateway under "gatewaies".
func dynWith(t *testing.T, listKinds map[schema.GroupVersionResource]string,
	objects map[schema.GroupVersionResource][]*unstructured.Unstructured) *dynamicfake.FakeDynamicClient {
	t.Helper()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds)
	for gvr, list := range objects {
		for _, object := range list {
			if err := dyn.Tracker().Create(gvr, object, object.GetNamespace()); err != nil {
				t.Fatalf("seed %s: %v", gvr, err)
			}
		}
	}
	return dyn
}

// discoveryFor is the cluster a test pretends to talk to: the resources it
// serves, and the CRDs that explain their columns.
func discoveryFor(t *testing.T, lists []*metav1.APIResourceList, crds ...*unstructured.Unstructured) (fakeResources, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	dyn := dynWith(t,
		map[schema.GroupVersionResource]string{CRDResource: "CustomResourceDefinitionList"},
		map[schema.GroupVersionResource][]*unstructured.Unstructured{CRDResource: crds},
	)
	return fakeResources(lists), dyn
}

func TestDiscoverReadsTheClustersOwnKinds(t *testing.T) {
	lists := []*metav1.APIResourceList{
		{
			GroupVersion: "gateway.solo.io/v1",
			APIResources: []metav1.APIResource{
				{Name: "gateways", Kind: "Gateway", Namespaced: true, Verbs: []string{"get", "list", "watch"}},
				{Name: "gateways/status", Kind: "Gateway", Namespaced: true, Verbs: []string{"get", "patch"}},
				{Name: "referencegrants", Kind: "ReferenceGrant", Namespaced: true, Verbs: []string{"list"}},
				{Name: "routepolicies", Kind: "RoutePolicy", Namespaced: true, Verbs: []string{"get", "list", "watch"}},
			},
		},
		{
			GroupVersion: "v1",
			APIResources: []metav1.APIResource{
				{Name: "pods", Kind: "Pod", Namespaced: true, Verbs: []string{"list", "watch"}},
				{Name: "secrets", Kind: "Secret", Namespaced: true, Verbs: []string{"list", "watch"}},
				{Name: "configmaps", Kind: "ConfigMap", Namespaced: true, Verbs: []string{"list", "watch"}},
				{Name: "componentstatuses", Kind: "ComponentStatus", Verbs: []string{"get"}},
			},
		},
	}
	columns := []any{
		map[string]any{"name": "Name", "type": "string", "jsonPath": ".metadata.name"},
		map[string]any{"name": "Age", "type": "date", "jsonPath": ".metadata.creationTimestamp"},
		map[string]any{"name": "Status", "type": "string", "jsonPath": ".status.status"},
		map[string]any{"name": "Listeners", "type": "integer", "jsonPath": ".spec.listeners", "priority": int64(1)},
	}
	disco, dyn := discoveryFor(t, lists,
		crdObject("gateway.solo.io", "gateways", "Gateway", columns),
		crdObject("gateway.solo.io", "routepolicies", "RoutePolicy", nil),
	)

	found, err := Discover(context.Background(), disco, dyn)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	byName := map[string]Kind{}
	for _, kind := range found {
		byName[kind.Name] = kind
	}
	// The route policy declares no columns and still browses.
	for _, want := range []string{"Gateways", "RoutePolicies"} {
		if _, ok := byName[want]; !ok {
			t.Fatalf("the catalog lacks %s: %v", want, names(found))
		}
	}
	// What Kubelens ships a typed kind for, the secret, what cannot be
	// watched, and what no CRD backs stay out.
	for _, gone := range []string{"Pods", "Secrets", "ReferenceGrants", "ComponentStatuses", "Gateways/status", "ConfigMaps"} {
		if _, ok := byName[gone]; ok {
			t.Fatalf("the catalog should not show %s", gone)
		}
	}

	gateways := byName["Gateways"]
	if gateways.Group != "gateway.solo.io" || gateways.Resource.Resource != "gateways" || gateways.Resource.Version != "v1" {
		t.Fatalf("gateway kind is misdescribed: %+v", gateways)
	}
	if !gateways.Dynamic || gateways.ClusterScoped {
		t.Fatalf("gateways are a namespaced kind of the cluster: %+v", gateways)
	}
	wantColumns := []struct {
		key      string
		title    string
		priority int32
	}{
		{model.KeyName, "Name", 0},
		{model.KeyStatus, "Status", 0},
		{"col:listeners", "Listeners", 1},
	}
	if len(gateways.Columns) != len(wantColumns) {
		t.Fatalf("gateway columns: %+v", gateways.Columns)
	}
	for i, want := range wantColumns {
		column := gateways.Columns[i]
		if column.Key() != want.key || column.Name != want.title || column.Priority != want.priority {
			t.Fatalf("column %d is %+v, want %s/%s/%d", i, column, want.key, want.title, want.priority)
		}
	}
	// A kind that declares nothing keeps name and age, which every table has.
	route := byName["RoutePolicies"]
	if len(route.Columns) != 1 || route.Columns[0].Key() != model.KeyName {
		t.Fatalf("a kind without columns starts from its name: %+v", route.Columns)
	}
	// The sidebar headings are the API groups.
	if byName["RoutePolicies"].Group != "gateway.solo.io" {
		t.Fatalf("the sidebar heading of a cluster-defined kind is its API group: %+v", byName["RoutePolicies"])
	}
}

func names(kinds []Kind) []string {
	out := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, kind.Name)
	}
	return out
}

func TestDynamicRowsReadTheDeclaredColumns(t *testing.T) {
	columns := []Column{
		{Name: "Name", Type: ColumnString, JSONPath: ".metadata.name"},
		{Name: "Status", Type: ColumnString, JSONPath: ".status.status"},
		{Name: "Listeners", Type: ColumnInteger, JSONPath: ".spec.listeners"},
		{Name: "Address", Type: ColumnString, JSONPath: `.status.conditions[?(@.type=="Programmed")].message`},
	}
	kind := dynamicKind(schema.GroupVersion{Group: "gateway.solo.io", Version: "v1"},
		metav1.APIResource{Name: "gateways", Kind: "Gateway", Namespaced: true}, columns)

	object := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.solo.io/v1",
		"kind":       "Gateway",
		"metadata": map[string]any{
			"name": "gw", "namespace": "gateway",
			"creationTimestamp": time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339),
		},
		"spec":   map[string]any{"listeners": int64(2)},
		"status": map[string]any{"status": "Accepted"},
	}}
	object.SetCreationTimestamp(metav1.NewTime(time.Now().Add(-3 * time.Minute)))

	row := kind.Row(object)
	if row.Name != "gw" || row.Namespace != "gateway" {
		t.Fatalf("row: %+v", row)
	}
	if got := row.Value(model.KeyStatus); got != "Accepted" {
		t.Fatalf("status cell: %q", got)
	}
	if row.Status != "Accepted" {
		t.Fatalf("the row's status is the status column: %q", row.Status)
	}
	if got := row.Value("col:listeners"); got != "2" {
		t.Fatalf("integer cell: %q", got)
	}
	if got := row.Value(model.KeyAge); got != "3m" {
		t.Fatalf("age cell: %q", got)
	}
	// A value the object does not carry reads as kubectl writes it.
	if got := row.Value("col:address"); got != "<none>" {
		t.Fatalf("missing cell: %q", got)
	}

	detail := kind.Detail(object)
	if detail.Kind != "Gateway" || detail.Name != "gw" || detail.Namespace != "gateway" {
		t.Fatalf("detail: %+v", detail)
	}
	if detail.Status != "Accepted" {
		t.Fatalf("detail status: %q", detail.Status)
	}
	if !containsLabel(detail.Fields, "API version", "gateway.solo.io/v1") {
		t.Fatalf("detail fields: %+v", detail.Fields)
	}
	if !containsText(detail.YAML, "kind: Gateway") || !containsText(detail.YAML, "listeners: 2") {
		t.Fatalf("yaml:\n%s", detail.YAML)
	}
}

func containsLabel(labels []model.Label, name, value string) bool {
	for _, label := range labels {
		if label.Name == name && label.Value == value {
			return true
		}
	}
	return false
}

func containsText(text, want string) bool {
	return len(text) >= len(want) && (text == want || indexOf(text, want) >= 0)
}

func indexOf(text, want string) int {
	for i := 0; i+len(want) <= len(text); i++ {
		if text[i:i+len(want)] == want {
			return i
		}
	}
	return -1
}

func TestLookupPathReadsWhatAPrinterColumnDeclares(t *testing.T) {
	object := map[string]any{
		"metadata": map[string]any{"name": "gw"},
		"spec":     map[string]any{"replicas": int64(3), "nodes": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}}},
		"status": map[string]any{"conditions": []any{
			map[string]any{"type": "Accepted", "status": "False"},
			map[string]any{"type": "Programmed", "status": "True"},
		}},
	}
	cases := []struct {
		path string
		want string
		ok   bool
	}{
		{".metadata.name", "gw", true},
		{"$.spec.replicas", "3", true},
		{".spec.nodes[1].name", "b", true},
		{`.status.conditions[?(@.type=="Programmed")].status`, "True", true},
		{`.status.conditions[?(@.type=="Missing")].status`, "", false},
		{".spec.missing", "", false},
		{".spec.nodes[9].name", "", false},
	}
	for _, c := range cases {
		value, ok := lookupPath(object, c.path)
		if ok != c.ok {
			t.Fatalf("%s: found %v, want %v", c.path, ok, c.ok)
		}
		if ok && cellText(value) != c.want {
			t.Fatalf("%s: %q, want %q", c.path, cellText(value), c.want)
		}
	}
}

func cellText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case int64:
		return "3"
	}
	return ""
}

func TestDynamicKindWatchesItsResource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	typed := fake.NewSimpleClientset()
	gateways := schema.GroupVersionResource{Group: "gateway.solo.io", Version: "v1", Resource: "gateways"}
	dyn := dynWith(t,
		map[schema.GroupVersionResource]string{gateways: "GatewayList"},
		map[schema.GroupVersionResource][]*unstructured.Unstructured{gateways: {{
			Object: map[string]any{
				"apiVersion": "gateway.solo.io/v1",
				"kind":       "Gateway",
				"metadata":   map[string]any{"name": "gw", "namespace": "default"},
			},
		}}},
	)
	kind := dynamicKind(schema.GroupVersion{Group: "gateway.solo.io", Version: "v1"},
		metav1.APIResource{Name: "gateways", Kind: "Gateway", Namespaced: true}, nil)

	conn, err := newConnection(ctx, typed)
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	defer conn.Close()
	conn.dyn = dyn
	conn.kinds = append(conn.kinds, kind)
	conn.SetKind(kind.Name)

	deadline := time.Now().Add(2 * time.Second)
	for !conn.Synced() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !conn.Synced() {
		t.Fatal("the watch of a cluster-defined kind never listed")
	}
	rows, changed := conn.Take()
	if !changed || len(rows) != 1 || rows[0].Name != "gw" {
		t.Fatalf("rows: %+v (changed %v)", rows, changed)
	}
	if _, ok := conn.Detail("default", "gw"); !ok {
		t.Fatal("the panel cannot read an object of a cluster-defined kind")
	}
}
