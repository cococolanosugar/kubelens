package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The edit flow asks the cluster for the object before it checks or writes it.
// An object that changed meanwhile is merged, field by field, instead of being
// written over: these tests run that with a scripted cluster holding a newer
// version.

// configMap is one configmap of the fake cluster: its color, its
// resourceVersion, and any labels the test says it carries.
func configMap(color, version string, labels map[string]string) map[string]any {
	meta := map[string]any{"name": "settings", "namespace": "default"}
	if version != "" {
		meta["resourceVersion"] = version
	}
	if len(labels) > 0 {
		held := map[string]any{}
		for key, value := range labels {
			held[key] = value
		}
		meta["labels"] = held
	}
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata":   meta,
		"data":       map[string]any{"color": color},
	}
}

// editPanelOn points the panel at a configmap and opens the YAML editor on the
// given YAML text.
func editPanelOn(t *testing.T, s *State, text string) {
	t.Helper()
	openPanel(t, s)
	s.detail.Kind, s.detail.Name, s.detail.Namespace = "ConfigMap", "settings", "default"
	s.detail.YAML = text
	s.detailTab = 1
	s.startEdit()
}

// editTo replaces what the editor holds with an object.
func editTo(t *testing.T, s *State, object map[string]any) {
	t.Helper()
	text, err := yamlOfObject(object)
	if err != nil {
		t.Fatal(err)
	}
	s.yamlEdit.Buffer.Reset(text)
}

// mergedObject reads what the editor holds after a merge.
func mergedObject(t *testing.T, s *State) map[string]any {
	t.Helper()
	object := objectOfYAML(s.yamlEdit.Buffer.String())
	if object == nil {
		t.Fatalf("the editor holds no object after the merge:\n%s", s.yamlEdit.Buffer.String())
	}
	return object
}

func dataOf(t *testing.T, object map[string]any) map[string]any {
	t.Helper()
	data, _ := object["data"].(map[string]any)
	return data
}

// TestAnEditWhoseObjectChangedAsksBeforeWriting: the cluster wrote the object
// while the edit was open, so the check stops and asks — nothing is written,
// and merging keeps both changes.
func TestAnEditWhoseObjectChangedAsksBeforeWriting(t *testing.T) {
	s, src := testApplyState(t)
	base := configMap("blue", "1", nil)
	baseText, err := yamlOfObject(base)
	if err != nil {
		t.Fatal(err)
	}
	editPanelOn(t, s, baseText)

	// The cluster added a label after the editor opened.
	src.held(configMap("blue", "2", map[string]string{"team": "a"}))
	ours := configMap("green", "1", nil)
	editTo(t, s, ours)
	s.previewEdit()
	waitApplies(t, s, func() bool { return s.changedOpen })

	if asked := src.askedFor(); len(asked) != 0 {
		t.Fatalf("the cluster was asked to write before the change was shown: %+v", asked)
	}
	if !strings.Contains(strings.Join(s.changedFields, " "), "metadata.labels") {
		t.Errorf("the change the cluster made is %q, want the label named", s.changedFields)
	}

	// Merging keeps both: the edit's color and the cluster's label.
	s.reFetchAndMerge()
	waitApplies(t, s, func() bool { return s.diffOpen })
	merged := mergedObject(t, s)
	if color := dataOf(t, merged)["color"]; color != "green" {
		t.Errorf("the edit's color is %v after the merge, want green", color)
	}
	meta, _ := merged["metadata"].(map[string]any)
	labels, _ := meta["labels"].(map[string]any)
	if labels["team"] != "a" {
		t.Errorf("the cluster's label is missing after the merge: %v", labels)
	}
	asked := src.askedFor()
	last := asked[len(asked)-1]
	if !last.DryRun {
		t.Fatalf("the merge did not lead to a check: %+v", last)
	}
	if color := dataOf(t, last.Object)["color"]; color != "green" {
		t.Errorf("the checked object holds %v, want the merged color", color)
	}
}

// TestAFieldBothSidesChangedAsksWhichToKeep: a field changed two ways is a
// question, and the answer is what the merged object carries.
func TestAFieldBothSidesChangedAsksWhichToKeep(t *testing.T) {
	s, src := testApplyState(t)
	base := configMap("blue", "1", nil)
	baseText, _ := yamlOfObject(base)
	editPanelOn(t, s, baseText)

	// Both sides changed the color, and the cluster added a label as well.
	src.held(configMap("red", "2", map[string]string{"team": "a"}))
	editTo(t, s, configMap("green", "1", nil))
	s.previewEdit()
	waitApplies(t, s, func() bool { return s.changedOpen })

	s.reFetchAndMerge()
	waitApplies(t, s, func() bool { return s.mergeOpen })
	if len(s.mergeConflicts) != 1 {
		t.Fatalf("the same field changed twice is %d conflicts: %+v", len(s.mergeConflicts), s.mergeConflicts)
	}
	conflict := s.mergeConflicts[0]
	if conflict.Path != "data.color" {
		t.Errorf("the conflict is at %q, want data.color", conflict.Path)
	}
	if conflict.Ours != "green" || conflict.Theirs != "red" {
		t.Errorf("the conflict holds %v and %v, want green and red", conflict.Ours, conflict.Theirs)
	}
	tt := ui.NewTester(s.View, 1200, 800)
	for _, want := range []string{"Both sides changed these fields", "data.color", "Keep mine", "Take the cluster's"} {
		if !tt.HasText(want) {
			t.Errorf("the merge page has no %q; texts %q", want, tt.Texts())
		}
	}

	// An undecided conflict writes nothing, and does not merge either.
	before := len(src.askedFor())
	s.finishMerge()
	if len(src.askedFor()) != before {
		t.Fatal("an undecided conflict went ahead with the merge")
	}

	// Keeping mine writes the edit's color, and the cluster's label survives.
	s.chooseConflict("data.color", "mine")
	s.finishMerge()
	waitApplies(t, s, func() bool { return s.diffOpen })
	merged := mergedObject(t, s)
	if color := dataOf(t, merged)["color"]; color != "green" {
		t.Errorf("the color is %v after keeping mine, want green", color)
	}
	meta, _ := merged["metadata"].(map[string]any)
	if labels, _ := meta["labels"].(map[string]any); labels["team"] != "a" {
		t.Errorf("the cluster's label is gone after the merge: %v", labels)
	}
}

// TestTakingTheClustersValueIsWhatTheMergedObjectCarries: the other answer to
// the same question writes the cluster's value.
func TestTakingTheClustersValueIsWhatTheMergedObjectCarries(t *testing.T) {
	s, src := testApplyState(t)
	base := configMap("blue", "1", nil)
	baseText, _ := yamlOfObject(base)
	editPanelOn(t, s, baseText)

	src.held(configMap("red", "2", nil))
	editTo(t, s, configMap("green", "1", nil))
	s.previewEdit()
	waitApplies(t, s, func() bool { return s.changedOpen })
	s.reFetchAndMerge()
	waitApplies(t, s, func() bool { return s.mergeOpen })

	s.chooseConflict("data.color", "theirs")
	s.finishMerge()
	waitApplies(t, s, func() bool { return s.diffOpen })
	if color := dataOf(t, mergedObject(t, s))["color"]; color != "red" {
		t.Errorf("the color is %v after taking the cluster's, want red", color)
	}
}

// TestAnObjectChangedAfterTheCheckAsksAgain: the check passed on one version,
// and the write must not overwrite a change that arrived after it.
func TestAnObjectChangedAfterTheCheckAsksAgain(t *testing.T) {
	s, src := testApplyState(t)
	base := configMap("blue", "1", nil)
	baseText, _ := yamlOfObject(base)
	editPanelOn(t, s, baseText)

	// The cluster holds what the edit began from, so the check passes.
	src.held(configMap("blue", "1", nil))
	editTo(t, s, configMap("green", "1", nil))
	s.previewEdit()
	waitApplies(t, s, func() bool { return s.diffOpen })
	if !s.commit {
		t.Fatalf("the check did not pass: %q", s.diffErr)
	}

	// It changes before the write: the write stops and asks.
	src.held(configMap("blue", "2", map[string]string{"team": "a"}))
	before := len(src.askedFor())
	s.applyChecked()
	waitApplies(t, s, func() bool { return s.changedOpen })
	if s.diffOpen {
		t.Error("the diff stayed open on a write that did not happen")
	}
	if asked := src.askedFor(); len(asked) != before {
		t.Fatalf("the write went ahead on a changed object: %+v", asked[before:])
	}

	// Merging it checks the merged object, and that check is what the write
	// would confirm.
	s.reFetchAndMerge()
	waitApplies(t, s, func() bool { return s.diffOpen })
	asked := src.askedFor()
	if last := asked[len(asked)-1]; !last.DryRun {
		t.Fatalf("the merge did not lead to a check: %+v", last)
	}
	merged := mergedObject(t, s)
	if color := dataOf(t, merged)["color"]; color != "green" {
		t.Errorf("the merged color is %v, want the edit's", color)
	}
}
