package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
)

// conflictErr is what the cluster says when another manager owns a field.
var conflictErr = errors.New(`apply deployments default/api: Apply failed with 1 conflict: ` +
	`conflict with "kubectl": .metadata.labels`)

// TestAConflictOffersToTakeTheFieldsOver walks a refused apply: the diff keeps
// the cluster's words, the write stays disabled, and taking the fields over
// checks again with force and then writes with it.
func TestAConflictOffersToTakeTheFieldsOver(t *testing.T) {
	s, src := testApplyState(t)
	openPanel(t, s)
	s.detailTab = 1
	src.err = conflictErr

	s.startEdit()
	s.previewEdit()
	waitApplies(t, s, func() bool { return s.diffOpen })

	if !s.conflict {
		t.Fatal("a conflict did not offer a way out")
	}
	if s.commit {
		t.Error("the write is open on a conflict, which must wait for the user")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Take the fields over", "Another tool owns some of these fields"} {
		if !tt.HasText(want) {
			t.Errorf("the diff has no %q; texts %q", want, tt.Texts())
		}
	}

	// Taking them over checks again, with force, and passes.
	src.err = nil
	if err := tt.Click("Take the fields over"); err != nil {
		t.Fatal(err)
	}
	waitApplies(t, s, func() bool { return s.commit })
	asked := src.askedFor()
	last := asked[len(asked)-1]
	if !last.Force || !last.DryRun {
		t.Fatalf("took the fields over with %+v, want a forced dry run", last)
	}
	if !s.pending.Force {
		t.Error("the write that follows would not force")
	}

	// The write takes them over too, and closes the diff.
	s.applyChecked()
	waitApplies(t, s, func() bool { return !s.diffOpen })
	asked = src.askedFor()
	last = asked[len(asked)-1]
	if !last.Force || last.DryRun {
		t.Fatalf("wrote with %+v, want a forced write", last)
	}
	if s.conflict || s.pending.Force {
		t.Errorf("a finished write kept conflict %v and force %v", s.conflict, s.pending.Force)
	}
}

// TestAnOrdinaryRefusalOffersNoForce keeps force for what it is: a refusal that
// is not a conflict shows the cluster's words and no way to take fields over.
func TestAnOrdinaryRefusalOffersNoForce(t *testing.T) {
	s, src := testApplyState(t)
	openPanel(t, s)
	s.detailTab = 1
	src.err = errors.New(`apply deployments default/api: the server rejected our request: ` +
		`spec.replicas: Invalid value: "not-a-number": expected numeric (int or float), got string`)

	s.startEdit()
	s.previewEdit()
	waitApplies(t, s, func() bool { return s.diffOpen })

	if s.conflict {
		t.Error("a field the cluster cannot read was taken for a conflict")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if tt.HasText("Take the fields over") {
		t.Error("a refusal that is not a conflict offers to take fields over")
	}
	if s.commit {
		t.Error("a refusal lets the write through")
	}
}
