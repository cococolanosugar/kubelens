package kube

import (
	"encoding/json"
	"strings"
	"testing"
)

// objOf reads an object the way the window does: from JSON, which is what YAML
// becomes, so its numbers are the same type the merge sees.
func objOf(t *testing.T, text string) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(text), &object); err != nil {
		t.Fatalf("the fixture is not JSON: %v\n%s", err, text)
	}
	return object
}

// deploymentOf is one deployment with the one container the merge tests change.
func deploymentOf(image string, env ...string) string {
	pairs := make([]string, 0, len(env))
	for _, pair := range env {
		name, value, _ := strings.Cut(pair, "=")
		pairs = append(pairs, `{"name":"`+name+`","value":"`+value+`"}`)
	}
	return `{
  "apiVersion": "apps/v1",
  "kind": "Deployment",
  "metadata": {"name": "web", "namespace": "default", "resourceVersion": "7"},
  "spec": {
    "replicas": 1,
    "selector": {"matchLabels": {"app": "web"}},
    "template": {
      "metadata": {"labels": {"app": "web"}},
      "spec": {"containers": [{"name": "web", "image": "` + image + `", "env": [` + strings.Join(pairs, ",") + `]}]}
    }
  }
}`
}

// valueAt reads a field of the merged object by its path in a test's terms.
func valueAt(t *testing.T, object map[string]any, path ...any) any {
	t.Helper()
	var current any = object
	for _, step := range path {
		switch key := step.(type) {
		case string:
			fields, ok := current.(map[string]any)
			if !ok {
				t.Fatalf("%q is not a map in %v", path, current)
			}
			current = fields[key]
		case int:
			list, ok := current.([]any)
			if !ok || key >= len(list) {
				t.Fatalf("%q is not item %d of a list", path, key)
			}
			current = list[key]
		}
	}
	return current
}

// containerField reads one field of the merged deployment's only container.
func containerField(t *testing.T, merged map[string]any, field string) any {
	t.Helper()
	return valueAt(t, merged, "spec", "template", "spec", "containers", 0, field)
}

// TestOnlyTheClusterChangedKeepsItsChange: an object the cluster changed and
// the person did not is the cluster's, field for field.
func TestOnlyTheClusterChangedKeepsItsChange(t *testing.T) {
	base := objOf(t, deploymentOf("nginx:1", "A=1"))
	ours := objOf(t, deploymentOf("nginx:1", "A=1"))
	theirs := objOf(t, deploymentOf("nginx:1", "A=1", "B=2"))

	merged, conflicts, err := MergeThreeWay(KindDeployments, base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("a change only the cluster made was a conflict: %+v", conflicts)
	}
	env, ok := containerField(t, merged, "env").([]any)
	if !ok || len(env) != 2 {
		t.Fatalf("the cluster's env did not survive: %v", containerField(t, merged, "env"))
	}
	if version := ResourceVersionOf(merged); version != "7" {
		t.Errorf("the merged object carries resourceVersion %q, want the cluster's", version)
	}
}

// TestOnlyTheEditChangedKeepsTheEditsChange: an object only the edit changed is
// the edit's, and merge keys keep the rest of the list.
func TestOnlyTheEditChangedKeepsTheEditsChange(t *testing.T) {
	base := objOf(t, deploymentOf("nginx:1", "A=1"))
	ours := objOf(t, deploymentOf("nginx:2", "A=1"))
	theirs := objOf(t, deploymentOf("nginx:1", "A=1"))

	merged, conflicts, err := MergeThreeWay(KindDeployments, base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("a change only the edit made was a conflict: %+v", conflicts)
	}
	if image := containerField(t, merged, "image"); image != "nginx:2" {
		t.Errorf("the edit's image is %v, want nginx:2", image)
	}
}

// TestBothSidesChangedOneFieldIsAConflict: the same field changed two ways is
// named by its path, with the two values, and neither is written.
func TestBothSidesChangedOneFieldIsAConflict(t *testing.T) {
	base := objOf(t, deploymentOf("nginx:1", "A=1"))
	ours := objOf(t, deploymentOf("nginx:2", "A=1"))
	theirs := objOf(t, deploymentOf("nginx:3", "A=1"))

	_, conflicts, err := MergeThreeWay(KindDeployments, base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("the same field changed twice is %d conflicts: %+v", len(conflicts), conflicts)
	}
	conflict := conflicts[0]
	want := "spec.template.spec.containers[name=web].image"
	if conflict.Path != want {
		t.Errorf("the conflict is at %q, want %q", conflict.Path, want)
	}
	if conflict.Ours != "nginx:2" || conflict.Theirs != "nginx:3" {
		t.Errorf("the conflict holds %v and %v, want nginx:2 and nginx:3", conflict.Ours, conflict.Theirs)
	}

	// Taking the cluster's side resolves it, and the merge then writes that.
	merged, left, err := ResolveThreeWay(KindDeployments, base, ours, theirs, map[string]string{want: "theirs"})
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("the decided conflict is still open: %+v", left)
	}
	if image := containerField(t, merged, "image"); image != "nginx:3" {
		t.Errorf("the cluster's image is %v after deciding, want nginx:3", image)
	}
}

// TestAListMergesPerElement: two sides changing different parts of the same
// list — an image and an environment variable — both keep their change, because
// containers merge by name.
func TestAListMergesPerElement(t *testing.T) {
	base := objOf(t, deploymentOf("nginx:1", "A=1"))
	ours := objOf(t, deploymentOf("nginx:2", "A=1"))
	theirs := objOf(t, deploymentOf("nginx:1", "A=1", "B=2"))

	merged, conflicts, err := MergeThreeWay(KindDeployments, base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("two changes to one list were a conflict: %+v", conflicts)
	}
	if image := containerField(t, merged, "image"); image != "nginx:2" {
		t.Errorf("the edit's image is %v, want nginx:2", image)
	}
	env, _ := containerField(t, merged, "env").([]any)
	if len(env) != 2 {
		t.Fatalf("the cluster's env did not survive the list merge: %v", env)
	}
}

// TestBothAddedAKeyIsOneConflictPerKey: a key both sides added is a conflict,
// and a key only one side added is not.
func TestBothAddedAKeyIsOneConflictPerKey(t *testing.T) {
	base := objOf(t, deploymentOf("nginx:1"))
	ours := objOf(t, deploymentOf("nginx:1", "A=ours"))
	theirs := objOf(t, deploymentOf("nginx:1", "A=theirs"))

	_, conflicts, err := MergeThreeWay(KindDeployments, base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("the same env changed twice is %d conflicts: %+v", len(conflicts), conflicts)
	}
	path := conflicts[0].Path
	if !strings.Contains(path, "containers[name=web].env[name=A]") {
		t.Errorf("the conflict is at %q, want the env entry A of the web container", path)
	}
}

// TestAKindWithoutSchemaMergesMaps: a CRD has no schema here, so its maps merge
// per key and a list both sides changed is one conflict at the list.
func TestAKindWithoutSchemaMergesMaps(t *testing.T) {
	base := objOf(t, `{"apiVersion":"kubelens.test/v1","kind":"Widget","metadata":{"name":"w"},
  "spec":{"color":"blue","size":"small","items":["a"]}}`)
	ours := objOf(t, `{"apiVersion":"kubelens.test/v1","kind":"Widget","metadata":{"name":"w"},
  "spec":{"color":"green","size":"small","items":["a","b"]}}`)
	theirs := objOf(t, `{"apiVersion":"kubelens.test/v1","kind":"Widget","metadata":{"name":"w"},
  "spec":{"color":"blue","size":"big","items":["a","c"]}}`)

	merged, conflicts, err := MergeThreeWay("Widgets", base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("one list changed twice is %d conflicts: %+v", len(conflicts), conflicts)
	}
	if conflicts[0].Path != "spec.items" {
		t.Errorf("the conflict is at %q, want spec.items", conflicts[0].Path)
	}
	spec, _ := merged["spec"].(map[string]any)
	if spec["color"] != "green" {
		t.Errorf("the edit's color is %v after the merge, want green", spec["color"])
	}
	if spec["size"] != "big" {
		t.Errorf("the cluster's size is %v after the merge, want big", spec["size"])
	}

	// The list is the cluster's once the person says so.
	merged, left, err := ResolveThreeWay("Widgets", base, ours, theirs, map[string]string{"spec.items": "theirs"})
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("the decided conflict is still open: %+v", left)
	}
	spec, _ = merged["spec"].(map[string]any)
	items, _ := spec["items"].([]any)
	if len(items) != 2 || items[0] != "a" || items[1] != "c" {
		t.Errorf("the cluster's list is %v after deciding, want [a c]", spec["items"])
	}
}

// TestADeletionBothSidesMadeIsShared: a field both sides removed is removed.
func TestADeletionBothSidesMadeIsShared(t *testing.T) {
	base := objOf(t, deploymentOf("nginx:1", "A=1"))
	ours := objOf(t, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web"},
  "spec":{"replicas":1}}`)
	theirs := objOf(t, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web"},
  "spec":{"replicas":2}}`)

	merged, conflicts, err := MergeThreeWay(KindDeployments, base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("two removals of one field were a conflict: %+v", conflicts)
	}
	spec, _ := merged["spec"].(map[string]any)
	if spec["replicas"] != float64(2) {
		t.Errorf("the cluster's replicas is %v, want 2", spec["replicas"])
	}
	if _, ok := spec["template"]; ok {
		t.Error("the edit removed the template and the merge brought it back")
	}
}

// TestSameObjectIgnoresTheBookkeeping: a status write, a resourceVersion bump
// and a managed-fields change are not the object changing.
func TestSameObjectIgnoresTheBookkeeping(t *testing.T) {
	first := objOf(t, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"p","resourceVersion":"1",
  "managedFields":[{"manager":"kubectl"}]},"status":{"phase":"Running"}}`)
	second := objOf(t, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"p","resourceVersion":"9",
  "managedFields":[{"manager":"kubelet"}]},"status":{"phase":"Pending"}}`)
	if !SameObject(first, second) {
		t.Error("a status write read as the object changing")
	}

	third := objOf(t, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"p","labels":{"a":"b"}}}`)
	if SameObject(first, third) {
		t.Error("a label added did not read as the object changing")
	}
}

// TestChangedFieldsNamesWhatArrived: the page that says what the cluster
// changed names the fields, per merge key.
func TestChangedFieldsNamesWhatArrived(t *testing.T) {
	base := objOf(t, deploymentOf("nginx:1", "A=1"))
	newer := objOf(t, deploymentOf("nginx:9", "A=2", "B=2"))
	fields := ChangedFields(KindDeployments, base, newer)
	joined := strings.Join(fields, " ")
	for _, want := range []string{"containers[name=web].image", "containers[name=web].env[name=A]"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the changed fields %q lack %q", joined, want)
		}
	}
	if len(fields) == 0 {
		t.Fatal("two changes read as no change")
	}
}
