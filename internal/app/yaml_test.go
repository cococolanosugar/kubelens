package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/xushc/kubelens/internal/kube"
)

// The YAML tab edits the object, checks it with the cluster and writes it with
// server-side apply once the diff has been read: these tests run that chain
// with a scripted cluster.

// fakeApply is a cluster that writes objects, with a scripted answer.
type fakeApply struct {
	*fakeActions

	mu     sync.Mutex
	asked  []kube.ApplyOptions
	err    error
	failed bool
	// live is the object the cluster holds now, which the edit flow reads
	// before it checks or writes; nil answers that it cannot say, so a test
	// that does not care about the freshness check keeps its old flow.
	live    map[string]any
	liveErr error
}

// Object answers the object the cluster holds now, as the connection does.
func (f *fakeApply) Object(context.Context, schema.GroupVersionResource, string, string) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.liveErr != nil {
		return nil, f.liveErr
	}
	return f.live, nil
}

// held says what the cluster holds now: a newer version of the object under an
// open edit is what asks for the merge.
func (f *fakeApply) held(object map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.live = object
}

func (f *fakeApply) Apply(_ context.Context, o kube.ApplyOptions) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, o)
	if f.err != nil && (!f.failed || !o.DryRun) {
		// A test may fail only the write, to see a conflict after a good check.
		if !o.DryRun {
			f.failed = true
		}
		return nil, f.err
	}
	return o.Object, nil
}

func (f *fakeApply) askedFor() []kube.ApplyOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]kube.ApplyOptions(nil), f.asked...)
}

func testApplyState(t *testing.T) (*State, *fakeApply) {
	t.Helper()
	src := &fakeApply{fakeActions: &fakeActions{fakeLogs: &fakeLogs{
		fakeSource: &fakeSource{rows: testPods(), namespaces: []string{"default", "kube-system"}},
	}}}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Cluster: "dev"}}, "dev", nil
	}, (&logsDialer{src: src}).connect)
	s.Start()
	waitLive(t, s)
	return s, src
}

// waitApplies flushes what the background brought until done answers true.
func waitApplies(t *testing.T, s *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the write did not come back: busy %v, diff %v, error %q, yaml %q, create %q, changed %v, merge %v %q",
		s.applyBusy, s.diffOpen, s.diffErr, s.yamlErr, s.createErr, s.changedOpen, s.mergeOpen, s.mergeErr)
}

// editedYAML is the object's YAML with a label added, as a user would type it.
func editedYAML(s *State) string {
	return s.detail.YAML + "  labels:\n    edited: \"yes\"\n"
}

func TestEditingTheYAMLWritesItAfterTheDiff(t *testing.T) {
	s, src := testApplyState(t)
	openPanel(t, s)
	s.detailTab = 1

	s.startEdit()
	if !s.editing {
		t.Fatal("Edit did not make the YAML editable")
	}
	if got := s.yamlEdit.Buffer.String(); got != s.detail.YAML {
		t.Errorf("the editor starts from %q, want the object as it is", got)
	}
	s.yamlEdit.Buffer.Reset(editedYAML(s))

	s.previewEdit()

	waitApplies(t, s, func() bool { return s.diffOpen })
	asked := src.askedFor()
	if len(asked) != 1 || !asked[0].DryRun {
		t.Fatalf("asked %+v, want one dry run", asked)
	}
	if !strings.Contains(stringMap(t, asked[0].Object, "metadata", "labels", "edited"), "yes") {
		t.Errorf("the checked object lacks the edit: %+v", asked[0].Object)
	}
	if !s.commit {
		t.Error("a check that passed left nothing to apply")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Review the change", "Write"} {
		if !tt.HasText(want) {
			t.Errorf("the diff does not show %q; texts %q", want, tt.Texts())
		}
	}

	s.applyChecked()
	waitApplies(t, s, func() bool { return !s.diffOpen })
	asked = src.askedFor()
	if len(asked) != 2 || asked[1].DryRun {
		t.Fatalf("asked %+v, want a dry run and then a write", asked)
	}
	if s.editing {
		t.Error("the editor stayed open after the write")
	}
	if !strings.Contains(s.status, "applied") {
		t.Errorf("the status says %q, want the change", s.status)
	}
}

// stringMap reads a nested value out of the object, as a string.
func stringMap(t *testing.T, object map[string]any, path ...string) string {
	t.Helper()
	var current any = object
	for _, key := range path {
		next, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = next[key]
	}
	if text, ok := current.(string); ok {
		return text
	}
	return ""
}

func TestACheckTheClusterRefusesShowsOnTheDiff(t *testing.T) {
	s, src := testApplyState(t)
	src.err = errors.New(`Deployments.apps "api" is invalid: spec.replicas: Invalid value: "abc": must be an integer`)
	openPanel(t, s)
	s.detailTab = 1
	s.startEdit()
	s.yamlEdit.Buffer.Reset(editedYAML(s))
	s.previewEdit()
	waitApplies(t, s, func() bool { return s.diffOpen })

	if s.commit {
		t.Error("a check the cluster refused left something to apply")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("must be an integer") {
		t.Errorf("the diff does not show the cluster's refusal; texts %q", tt.Texts())
	}
	if !tt.HasText("Write") {
		t.Errorf("the diff has no Apply button; texts %q", tt.Texts())
	}
	// Nothing was written: only the check was asked for.
	for _, o := range src.askedFor() {
		if !o.DryRun {
			t.Errorf("a refused check wrote: %+v", o)
		}
	}
}

func TestAWriteRefusedAfterAGoodCheckKeepsTheDiff(t *testing.T) {
	s, src := testApplyState(t)
	src.err = errors.New(`Operation cannot be fulfilled on pods "api-7d9f2c-2kx": the object has been modified`)
	openPanel(t, s)
	s.detailTab = 1
	s.startEdit()
	s.yamlEdit.Buffer.Reset(editedYAML(s))
	s.previewEdit()
	waitApplies(t, s, func() bool { return s.diffOpen })
	// The check passes (the fake fails only writes), so the write goes ahead.
	s.applyChecked()
	waitApplies(t, s, func() bool { return s.diffErr != "" })

	if !s.diffOpen {
		t.Error("a refused write closed the diff")
	}
	if !strings.Contains(s.diffErr, "has been modified") {
		t.Errorf("the diff says %q, want the cluster's words", s.diffErr)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("has been modified") {
		t.Errorf("the diff does not show the refusal; texts %q", tt.Texts())
	}
}

func TestCancelDropsTheEditWithoutWriting(t *testing.T) {
	s, src := testApplyState(t)
	openPanel(t, s)
	s.detailTab = 1
	s.startEdit()
	s.yamlEdit.Buffer.Reset(editedYAML(s))
	s.cancelEdit()
	if s.editing {
		t.Error("Cancel left the editor open")
	}
	if len(src.askedFor()) != 0 {
		t.Errorf("Cancel wrote %+v", src.askedFor())
	}
}
