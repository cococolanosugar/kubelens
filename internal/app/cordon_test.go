package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// A cordon is a small, reversible change to one field of a node. It asks once,
// says which of its two directions it is, and shows the cluster's answer.

func nodeDetail(status string) *model.Detail {
	return &model.Detail{Kind: "Node", Name: "desktop-control-plane", Status: status}
}

func TestCordonAsksBeforeKeepingPodsOff(t *testing.T) {
	s, src := testActionState(t)
	s.kind = kube.KindNodes
	s.detail = nodeDetail("Ready")

	s.askCordon()
	if s.confirm != confirmCordon || !s.modalOpen {
		t.Fatalf("the dialog is %v open %v, want a cordon question", s.confirm, s.modalOpen)
	}
	if !s.target.Unschedulable {
		t.Error("a node that takes pods asks to cordon it")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Cordon node desktop-control-plane?", "will not be scheduled", "reversible"} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not say %q; texts %q", want, tt.Texts())
		}
	}

	s.runCordon()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	calls := src.callsCordoned()
	if len(calls) != 1 || calls[0].node != "desktop-control-plane" || !calls[0].unschedulable {
		t.Errorf("asked %+v, want the node cordoned", calls)
	}
	if !strings.Contains(s.status, "cordoned node desktop-control-plane") {
		t.Errorf("the status says %q, want it to say what changed", s.status)
	}
}

func TestCordonOfACordonedNodeLetsPodsOnAgain(t *testing.T) {
	s, src := testActionState(t)
	s.kind = kube.KindNodes
	s.detail = nodeDetail("Ready,SchedulingDisabled")

	s.askCordon()
	if s.target.Unschedulable {
		t.Error("a node that takes no pods asks to uncordon it")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Uncordon node desktop-control-plane?", "may be scheduled"} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not say %q; texts %q", want, tt.Texts())
		}
	}

	s.runCordon()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	calls := src.callsCordoned()
	if len(calls) != 1 || calls[0].unschedulable {
		t.Errorf("asked %+v, want the node uncordoned", calls)
	}
	if !strings.Contains(s.status, "uncordoned") {
		t.Errorf("the status says %q, want it to say the node is uncordoned", s.status)
	}
}

func TestACordonTheClusterRefusedSaysWhy(t *testing.T) {
	s, src := testActionState(t)
	s.kind = kube.KindNodes
	s.detail = nodeDetail("Ready")
	src.err = &cordonRefusal{"nodes \"desktop-control-plane\" is forbidden: cannot modify"}

	s.askCordon()
	s.runCordon()
	waitActions(t, s, func() bool { return s.actionErr != "" })
	if !strings.Contains(s.actionErr, "forbidden") {
		t.Errorf("the dialog says %q, want the cluster's words", s.actionErr)
	}
	if s.confirm != confirmCordon {
		t.Error("the dialog closed on a refusal")
	}
}

// cordonRefusal is the cluster refusing a change to a node.
type cordonRefusal struct{ said string }

func (c *cordonRefusal) Error() string { return c.said }

func TestNodeIsCordonedReadsTheStatus(t *testing.T) {
	if nodeIsCordoned("Ready") {
		t.Error("a ready node reads as cordoned")
	}
	if !nodeIsCordoned("Ready,SchedulingDisabled") {
		t.Error("a cordoned node does not read as cordoned")
	}
}

func TestDrainDialogAsksAndEvicts(t *testing.T) {
	s, src := testActionState(t)
	s.kind = kube.KindNodes
	s.detail = nodeDetail("Ready")

	s.askDrain()
	if s.confirm != confirmDrain || !s.modalOpen || !s.target.DrainIgnoreDaemonSets {
		t.Fatalf("drain dialog state unexpected: confirm=%v open=%v ignoreDS=%v", s.confirm, s.modalOpen, s.target.DrainIgnoreDaemonSets)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Drain node desktop-control-plane?", "Ignore DaemonSet pods", "Eviction API"} {
		if !tt.HasText(want) {
			t.Errorf("drain dialog missing %q; texts %q", want, tt.Texts())
		}
	}

	s.runDrain()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	src.mu.Lock()
	calls := append([]drainCall(nil), src.drained...)
	src.mu.Unlock()
	if len(calls) != 1 || calls[0].node != "desktop-control-plane" || !calls[0].ignoreDaemonSets {
		t.Fatalf("drain calls=%+v, want desktop-control-plane ignoreDaemonSets=true", calls)
	}
	if !strings.Contains(s.status, "2 pods evicted") {
		t.Errorf("status %q does not mention evicted count", s.status)
	}
}
