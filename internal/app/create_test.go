package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// The create dialog builds an object from a template, checks it with the
// cluster and writes it through the same diff the YAML edit goes through.

func TestCreatingAnObjectChecksItThenWritesIt(t *testing.T) {
	s, src := testApplyState(t)
	s.openCreate()
	if !s.creating {
		t.Fatal("Create did not open the dialog")
	}
	if s.createKind != kube.KindPods {
		t.Errorf("the dialog starts on %q, want the kind shown", s.createKind)
	}
	s.createName = "my-pod"
	s.createNS = "default"
	s.resetCreateYAML()
	if got := s.createEdit.Buffer.String(); !strings.Contains(got, "name: my-pod") || !strings.Contains(got, "namespace: default") {
		t.Fatalf("the template does not carry the form: %q", got)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"New Pod", "Use the form", "Preview"} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not show %q; texts %q", want, tt.Texts())
		}
	}

	s.previewCreate()
	waitApplies(t, s, func() bool { return s.diffOpen })
	asked := src.askedFor()
	if len(asked) != 1 || !asked[0].DryRun {
		t.Fatalf("asked %+v, want one dry run", asked)
	}
	if asked[0].Resource.Resource != "pods" || asked[0].Namespace != "default" {
		t.Errorf("the check goes to %v in %q", asked[0].Resource, asked[0].Namespace)
	}
	if !s.commit {
		t.Fatal("a check that passed left nothing to write")
	}

	s.applyChecked()
	waitApplies(t, s, func() bool { return !s.diffOpen })
	asked = src.askedFor()
	if len(asked) != 2 || asked[1].DryRun {
		t.Fatalf("asked %+v, want a dry run and then a write", asked)
	}
	if s.creating {
		t.Error("the dialog stayed open after the write")
	}
	if !strings.Contains(s.status, "created Pod my-pod") {
		t.Errorf("the status says %q, want what was created", s.status)
	}
}

func TestChoosingAnotherKindWritesAnotherTemplate(t *testing.T) {
	s, _ := testApplyState(t)
	s.openCreate()
	s.createKind = "Services"
	s.resetCreateYAML()
	got := s.createEdit.Buffer.String()
	if !strings.Contains(got, "kind: Service") {
		t.Errorf("the template for a service is %q", got)
	}
	if !strings.Contains(got, "name: example") {
		t.Errorf("the template keeps the example name: %q", got)
	}
}

func TestANamespaceTemplateHasNoNamespace(t *testing.T) {
	s, src := testApplyState(t)
	s.openCreate()
	s.createKind = "Namespaces"
	s.createName = "scratch"
	s.resetCreateYAML()
	if got := s.createEdit.Buffer.String(); strings.Contains(got, "namespace:") {
		t.Errorf("a namespace template sets a namespace: %q", got)
	}
	s.previewCreate()
	waitApplies(t, s, func() bool { return s.diffOpen })
	asked := src.askedFor()
	if len(asked) != 1 || asked[0].Namespace != "" || asked[0].Resource.Resource != "namespaces" {
		t.Errorf("the check goes to %+v, want the cluster-scoped namespaces", asked)
	}
}

func TestACreateTheClusterRefusesShowsOnTheDiff(t *testing.T) {
	s, src := testApplyState(t)
	src.err = errors.New(`pods "my-pod" is forbidden: exceeded quota: compute-resources`)
	s.openCreate()
	s.createName = "my-pod"
	s.resetCreateYAML()
	s.previewCreate()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.diffOpen {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !s.diffOpen {
		t.Fatal("a refused create showed no diff")
	}
	if s.commit {
		t.Error("a refused create left something to write")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("exceeded quota") {
		t.Errorf("the diff does not carry the refusal; texts %q", tt.Texts())
	}
}

func TestCancelDropsTheCreate(t *testing.T) {
	s, src := testApplyState(t)
	s.openCreate()
	s.createName = "my-pod"
	s.resetCreateYAML()
	s.closeCreate()
	if s.creating {
		t.Error("Cancel left the dialog open")
	}
	if len(src.askedFor()) != 0 {
		t.Errorf("Cancel wrote %+v", src.askedFor())
	}
}

func TestCreateTabLivesInDockAndAllowsMainTabSwitch(t *testing.T) {
	s, _ := testApplyState(t)
	s.openCreate()
	if !s.dockOpen || !s.creating {
		t.Fatalf("expected create tab open in dock: dockOpen=%v creating=%v", s.dockOpen, s.creating)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Create resource", "Select Template", "New Pod", "Preview", "Close"} {
		if !tt.HasText(want) {
			t.Errorf("dock create view missing %q; texts %q", want, tt.Texts())
		}
	}

	// Users can switch main-pane resource tabs while keeping Create open in Dock.
	s.openView(kube.KindDeployments, allNamespaces)
	if s.kind != kube.KindDeployments {
		t.Errorf("switching tab while create dock open left kind=%q, want Deployments", s.kind)
	}
	if !s.dockOpen || !s.creating {
		t.Errorf("switching main tab closed dock create tab")
	}

	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	if s.creating || s.dockOpen {
		t.Errorf("Close left create tab open: creating=%v dockOpen=%v", s.creating, s.dockOpen)
	}
}
