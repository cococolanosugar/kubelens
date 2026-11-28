package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// The window deletes an object, sets a workload's replicas and rolls it: these
// tests run those changes with a scripted cluster, and check that every one of
// them is asked about first.

// fakeActions is a cluster that changes: it records the calls and removes
// deleted rows, as the watch would.
type fakeActions struct {
	*fakeLogs

	mu        sync.Mutex
	err       error
	deleted   []string
	scaled    []scaleCall
	restarted []string
	cordoned  []cordonCall
	drained   []drainCall
	triggered []string
}

// cordonCall is one node and the state a cordon asked it to take.
type cordonCall struct {
	node          string
	unschedulable bool
}

type drainCall struct {
	node             string
	ignoreDaemonSets bool
}

type scaleCall struct {
	namespace, name string
	replicas        int32
}

func (f *fakeActions) Delete(_ context.Context, kind, namespace, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.deleted = append(f.deleted, namespace+"/"+name)
	rows := make([]model.Row, 0, len(f.fakeSource.rows))
	for _, row := range f.fakeSource.rows {
		if row.Namespace == namespace && row.Name == name {
			continue
		}
		rows = append(rows, row)
	}
	f.fakeSource.rows = rows
	f.fakeSource.sent = false
	return nil
}

func (f *fakeActions) Scale(_ context.Context, kind, namespace, name string, replicas int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.scaled = append(f.scaled, scaleCall{namespace: namespace, name: name, replicas: replicas})
	return nil
}

func (f *fakeActions) Restart(_ context.Context, kind, namespace, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.restarted = append(f.restarted, namespace+"/"+name)
	return nil
}

func (f *fakeActions) Replicas(_ context.Context, kind, namespace, name string) (int32, error) {
	return 0, nil
}

func (f *fakeActions) Cordon(_ context.Context, node string, unschedulable bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.cordoned = append(f.cordoned, cordonCall{node: node, unschedulable: unschedulable})
	return nil
}

func (f *fakeActions) Drain(_ context.Context, node string, ignoreDaemonSets bool) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	f.drained = append(f.drained, drainCall{node: node, ignoreDaemonSets: ignoreDaemonSets})
	return 2, nil
}

func (f *fakeActions) TriggerCronJob(_ context.Context, namespace, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.triggered = append(f.triggered, namespace+"/"+name)
	return name + "-manual-1", nil
}

// callsCordoned is what the window asked of which nodes.
func (f *fakeActions) callsCordoned() []cordonCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]cordonCall(nil), f.cordoned...)
}

func (f *fakeActions) callsDeleted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleted...)
}

func (f *fakeActions) calls() (deleted, restarted []string, scaled []scaleCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleted...), append([]string(nil), f.restarted...),
		append([]scaleCall(nil), f.scaled...)
}

func testActionState(t *testing.T) (*State, *fakeActions) {
	t.Helper()
	src := &fakeActions{fakeLogs: &fakeLogs{
		fakeSource: &fakeSource{rows: testPods(), namespaces: []string{"default", "kube-system"}},
	}}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Cluster: "dev"}}, "dev", nil
	}, (&logsDialer{src: src}).connect)
	s.Start()
	waitLive(t, s)
	return s, src
}

// waitActions flushes what the background brought until done answers true.
func waitActions(t *testing.T, s *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the change did not come back: dialog %v, error %q, status %q", s.confirm, s.actionErr, s.status)
}

// openPanel opens the detail panel on the chosen row.
func openPanel(t *testing.T, s *State) {
	t.Helper()
	if s.rowIdx < 0 {
		s.rowIdx = 0
		s.selectRow()
	}
	s.openDetail()
	if !s.detailOpen {
		t.Fatal("the panel did not open")
	}
}

func TestDeletingNeedsTheNameTyped(t *testing.T) {
	s, src := testActionState(t)
	openPanel(t, s)
	s.askDelete()
	if s.confirm != confirmDelete || !s.modalOpen {
		t.Fatalf("the dialog is %v open %v, want a delete question", s.confirm, s.modalOpen)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"cannot be undone", "Type the name to confirm"} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not say %q; texts %q", want, tt.Texts())
		}
	}

	// The name typed wrong leaves the change refused, whatever a click did.
	s.typed = "api-7d9f2c-2kx-typo"
	s.runDelete()
	if s.actionErr == "" || len(src.callsDeleted()) != 0 {
		t.Errorf("a wrong name deleted something: error %q", s.actionErr)
	}
	if s.confirm != confirmDelete {
		t.Error("the dialog closed on a name that did not match")
	}

	s.typed = "api-7d9f2c-2kx"
	s.runDelete()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	deleted, _, _ := src.calls()
	if len(deleted) != 1 || deleted[0] != "default/api-7d9f2c-2kx" {
		t.Errorf("deleted %v, want the chosen pod", deleted)
	}
	// The table follows the cluster: the row is gone once the watch brings it.
	waitActions(t, s, func() bool { return len(s.shown) == len(testPods())-1 })
	for _, row := range s.shown {
		if row.Name == "api-7d9f2c-2kx" {
			t.Errorf("the deleted pod is still in the table")
		}
	}
}

func TestAScaleDialogSetsTheReplicas(t *testing.T) {
	s, src := testActionState(t)
	s.kind = kube.KindDeployments
	src.fakeSource.kind = kube.KindDeployments
	src.fakeSource.rows = []model.Row{model.NewRowOf("default", "api", "Available", time.Now(),
		map[string]string{model.KeyReadyReplicas: "2"})}
	s.rows = src.fakeSource.rows
	s.shown, s.rowsDirty = s.rows, false
	s.rowIdx = 0
	s.selectRow()
	openPanel(t, s)

	s.askScale()
	if s.target.Replicas != "2" {
		t.Errorf("the form starts at %q, want the replicas it runs", s.target.Replicas)
	}
	s.target.Replicas = "3"
	s.runScale()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	_, _, scaled := src.calls()
	if len(scaled) != 1 || scaled[0].replicas != 3 || scaled[0].name != "api" {
		t.Errorf("scaled %+v, want api to 3", scaled)
	}
	if !strings.Contains(s.status, "scaled") {
		t.Errorf("the status says %q, want the change", s.status)
	}
}

func TestARestartIsAskedAboutFirst(t *testing.T) {
	s, src := testActionState(t)
	openPanel(t, s)
	s.askRestart()
	if s.confirm != confirmRestart {
		t.Fatalf("the dialog is %v, want a restart question", s.confirm)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("replaced one by one") {
		t.Errorf("the dialog does not explain the restart; texts %q", tt.Texts())
	}
	s.runRestart()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	_, restarted, _ := src.calls()
	if len(restarted) != 1 || restarted[0] != "default/api-7d9f2c-2kx" {
		t.Errorf("restarted %v, want the chosen pod", restarted)
	}
}

func TestAFailedChangeKeepsItsReason(t *testing.T) {
	s, src := testActionState(t)
	src.err = errors.New(`pods "api-7d9f2c-2kx" is forbidden: User "xushc" cannot delete resource "pods"`)
	openPanel(t, s)
	s.askDelete()
	s.typed = "api-7d9f2c-2kx"
	s.runDelete()
	waitActions(t, s, func() bool { return s.actionErr != "" })

	if s.confirm != confirmDelete {
		t.Error("the dialog closed on a change that failed")
	}
	if !strings.Contains(s.actionErr, "forbidden") {
		t.Errorf("the dialog says %q, want the cluster's words", s.actionErr)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("is forbidden") {
		t.Errorf("the dialog does not show the refusal; texts %q", tt.Texts())
	}
}

func TestEscapeDropsTheDialogWithoutChangingAnything(t *testing.T) {
	s, src := testActionState(t)
	openPanel(t, s)
	s.askDelete()
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(0, ui.KeyEscape)
	tt = ui.NewTester(s.View, 1440, 900)
	if s.confirm != confirmNone || s.modalOpen {
		t.Errorf("Escape left the dialog open: %v %v", s.confirm, s.modalOpen)
	}
	deleted, _, _ := src.calls()
	if len(deleted) != 0 {
		t.Errorf("Escape deleted %v", deleted)
	}
}

func TestCronJobTriggerDialogCreatesJob(t *testing.T) {
	s, src := testActionState(t)
	s.kind = kube.KindCronJobs
	s.detail = &model.Detail{Kind: "CronJob", Namespace: "default", Name: "nightly"}

	s.askTrigger()
	if s.confirm != confirmTrigger || !s.modalOpen {
		t.Fatalf("confirm=%v open=%v, want confirmTrigger", s.confirm, s.modalOpen)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("Trigger CronJob nightly now?") {
		t.Errorf("trigger dialog missing prompt; texts %q", tt.Texts())
	}

	s.runTrigger()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	src.mu.Lock()
	triggered := append([]string(nil), src.triggered...)
	src.mu.Unlock()
	if len(triggered) != 1 || triggered[0] != "default/nightly" {
		t.Fatalf("triggered=%v, want default/nightly", triggered)
	}
	if !strings.Contains(s.status, "nightly-manual-1") {
		t.Errorf("status=%q, want job name", s.status)
	}
}
