package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
	sigyaml "sigs.k8s.io/yaml"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// This file tests the window against a cluster that is really there, as
// real_test.go does, with a checkpoint of its own: a CRD installed just before
// the window connects, so a kind Kubelens has never heard of must join the
// catalog on its own, with the columns the definition declares.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real.png mise exec -- go test ./internal/app -run TestRealClusterDiscovery -v

const widgetCRD = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.kubelens.test
spec:
  group: kubelens.test
  scope: Namespaced
  names:
    plural: widgets
    singular: widget
    kind: Widget
    shortNames: [wdg]
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                color:
                  type: string
                size:
                  type: integer
                wide:
                  type: string
            status:
              type: object
              properties:
                conditions:
                  type: array
                  items:
                    type: object
                    properties:
                      type:
                        type: string
                      status:
                        type: string
      additionalPrinterColumns:
        - name: Name
          type: string
          jsonPath: .metadata.name
        - name: Age
          type: date
          jsonPath: .metadata.creationTimestamp
        - name: Color
          type: string
          jsonPath: .spec.color
        - name: Size
          type: integer
          jsonPath: .spec.size
        - name: Ready
          type: string
          jsonPath: .status.conditions[?(@.type=="Ready")].status
        - name: Wide
          type: string
          jsonPath: .spec.wide
          priority: 1
`

// TestRealClusterDiscovery checks that the cluster's own kinds join the
// catalog with their declared columns, and that their tables match what
// kubectl says.
func TestRealClusterDiscovery(t *testing.T) {
	realClusterSkip(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dyn := realDynamic(t)
	// A CRD standing in for the kind an operator installs tomorrow.
	if err := applyYAML(ctx, dyn, kube.CRDResource, "", widgetCRD); err != nil {
		t.Fatalf("install the widget CRD: %v", err)
	}
	t.Cleanup(func() {
		if err := dyn.Resource(kube.CRDResource).Delete(context.Background(), "widgets.kubelens.test",
			metav1.DeleteOptions{}); err != nil {
			t.Logf("remove the widget CRD: %v", err)
		}
	})

	namespace := fmt.Sprintf("kubelens-widgets-%d", time.Now().UnixNano()%1000000)
	if _, err := realClient(t).CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: namespace},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	t.Cleanup(func() {
		if err := realClient(t).CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{}); err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})

	widgets := schema.GroupVersionResource{Group: "kubelens.test", Version: "v1", Resource: "widgets"}
	for _, widget := range []struct {
		name    string
		color   string
		size    int64
		wide    string
		ready   string
		display string
	}{
		{"red", "red", 3, "wide-red", "True", "the red one"},
		{"blue", "blue", 7, "wide-blue", "False", "the blue one"},
	} {
		object := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "kubelens.test/v1",
			"kind":       "Widget",
			"metadata": map[string]any{
				"name": widget.name, "namespace": namespace,
				"labels": map[string]any{"color": widget.color},
			},
			"spec": map[string]any{"color": widget.color, "size": widget.size, "wide": widget.wide},
			"status": map[string]any{"conditions": []any{
				map[string]any{"type": "Ready", "status": widget.ready},
				map[string]any{"type": "Other", "status": "Unknown"},
			}},
		}}
		if _, err := dyn.Resource(widgets).Namespace(namespace).Create(ctx, object, metav1.CreateOptions{}); err != nil {
			t.Fatalf("create widget %s: %v", widget.name, err)
		}
	}

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	waitForKinds(t, s, "Widgets", 30*time.Second)

	kind, ok := s.kindInfo("Widgets")
	if !ok {
		t.Fatalf("the catalog has no Widgets: %v", kindNames(s))
	}
	if kind.Group != "kubelens.test" || kind.Resource.Resource != "widgets" {
		t.Fatalf("the widget kind is misdescribed: %+v", kind)
	}
	columns := map[string]kube.Column{}
	for _, column := range kind.Columns {
		columns[column.Key()] = column
	}
	for _, want := range []string{model.KeyName, "col:color", "col:size", "col:ready", "col:wide"} {
		if _, ok := columns[want]; !ok {
			t.Fatalf("the widget kind has no column %q: %+v", want, kind.Columns)
		}
	}
	if columns["col:wide"].Priority != 1 {
		t.Fatalf("the wide column is not marked as wide: %+v", columns["col:wide"])
	}
	// A Gateway kind comes along when the cluster has one: Gloo's
	// gateway.solo.io, or Gateway API when those CRDs are installed.
	// Gateway API keeps the name "Gateways"; another group's Gateway is qualified.
	if _, ok := s.kindInfo("Gateways"); !ok {
		t.Fatalf("the cluster's own kinds are missing: %v", kindNames(s))
	}

	s.setKind("Widgets")
	waitSynced(t, s, 30*time.Second)
	waitQuiet(t, s, 30*time.Second)
	if len(s.shown) != 2 {
		t.Fatalf("the widget table shows %d of %d rows (tab %q, namespace %q, status %q)",
			len(s.shown), len(s.rows), s.kind, s.ns, s.status)
	}
	rows := map[string]model.Row{}
	for _, row := range s.shown {
		rows[row.Name] = row
	}
	if got := rows["red"].Value("col:color"); got != "red" {
		t.Errorf("red's color cell: %q", got)
	}
	if got := rows["blue"].Value("col:size"); got != "7" {
		t.Errorf("blue's size cell: %q", got)
	}
	if got := rows["red"].Value("col:ready"); got != "True" {
		t.Errorf("red's ready cell: %q", got)
	}
	if got := rows["blue"].Value("col:ready"); got != "False" {
		t.Errorf("blue's ready cell: %q", got)
	}
	if got := rows["red"].Namespace; got != namespace {
		t.Errorf("red's namespace: %q", got)
	}

	// kubectl reads the same cells from the same definition.
	kubectl := kubectlOut(t, "get", "widgets", "-A", "-o", "wide")
	for _, want := range []string{"red", "blue", "wide-red", "wide-blue"} {
		if !strings.Contains(kubectl, want) {
			t.Errorf("kubectl does not show %q:\n%s", want, kubectl)
		}
	}
	t.Logf("kubectl get widgets -A -o wide:\n%s", kubectl)

	// The column the definition marks as wide stays out of the default table.
	ids := make([]string, 0, len(s.columns()))
	for _, column := range s.columns() {
		ids = append(ids, column.ID)
	}
	for _, id := range ids {
		if id == "col:wide" {
			t.Fatalf("the wide column shows by default: %v", ids)
		}
	}

	// A cluster-defined object's panel reads its YAML through the dynamic
	// client too, and writing it back goes through the same dry run and apply.
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, base+"-widgets.png", s)
		s.toggleColumn("col:wide")
		shot(t, base+"-widgets-wide.png", s)
		s.toggleColumn("col:wide")
	}
	s.rowIdx = 0
	s.selectRow()
	s.openDetail()
	if !s.detailOpen {
		t.Fatal("the panel did not open on a widget")
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, base+"-widgets-detail.png", s)
	}
	object := map[string]any{}
	if err := sigyaml.Unmarshal([]byte(s.detail.YAML), &object); err != nil {
		t.Fatalf("the panel's YAML is not YAML: %v", err)
	}
	meta, ok := object["metadata"].(map[string]any)
	if !ok {
		t.Fatalf("the widget has no metadata: %+v", object)
	}
	labels, _ := meta["labels"].(map[string]any)
	if labels == nil {
		labels = map[string]any{}
	}
	labels["kubelens.io/edited"] = "yes"
	meta["labels"] = labels
	edited, err := sigyaml.Marshal(object)
	if err != nil {
		t.Fatalf("writing the edit: %v", err)
	}
	name := s.shown[0].Name
	s.detailTab = 1
	s.startEdit()
	s.yamlEdit.Buffer.Reset(string(edited))
	s.previewEdit()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.diffOpen {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !s.diffOpen {
		t.Fatalf("the dry run of a widget did not come back: %q", s.yamlErr)
	}
	if s.diffErr != "" {
		t.Fatalf("the cluster refused the widget dry run: %s", s.diffErr)
	}
	s.applyChecked()
	deadline = time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		live, err := dyn.Resource(widgets).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
		if err == nil && live.GetLabels()["kubelens.io/edited"] == "yes" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the widget %s never got the edit", name)
}

// realDynamic opens the kubeconfig's current context as a dynamic client.
func realDynamic(t *testing.T) dynamic.Interface {
	t.Helper()
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{},
	).ClientConfig()
	if err != nil {
		t.Fatalf("kubeconfig: %v", err)
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("dynamic client: %v", err)
	}
	return dyn
}

// applyYAML creates an object written as YAML.
func applyYAML(ctx context.Context, dyn dynamic.Interface, resource schema.GroupVersionResource, namespace, manifest string) error {
	var object map[string]any
	if err := sigyaml.Unmarshal([]byte(manifest), &object); err != nil {
		return err
	}
	unstructuredObject := &unstructured.Unstructured{Object: object}
	var target dynamic.ResourceInterface = dyn.Resource(resource)
	if namespace != "" {
		target = dyn.Resource(resource).Namespace(namespace)
	}
	_, err := target.Create(ctx, unstructuredObject, metav1.CreateOptions{})
	return err
}

// waitForKinds flushes the window until discovery has brought a kind in.
func waitForKinds(t *testing.T, s *State, name string, wait time.Duration) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		s.flush()
		if _, ok := s.kindInfo(name); ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the catalog never learned %q: %v", name, kindNames(s))
}

// kindNames lists the kinds the window shows now.
func kindNames(s *State) []string {
	names := make([]string, 0, len(s.kinds))
	for _, kind := range s.kinds {
		names = append(names, kind.Name)
	}
	return names
}

// kubectlOut runs kubectl and returns what it printed, so a test can compare
// the table with the tool it is measured against.
func kubectlOut(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("kubectl", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}
