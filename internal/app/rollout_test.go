package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// A deployment keeps the ReplicaSets of the revisions it went through. The
// window shows them, rolls the deployment back to one, and stops or resumes the
// rollout between them: each is asked about first, and each says what the
// cluster answered.

// deploymentDetail is the panel of the deployment these tests change.
func deploymentDetail(paused bool, revision int) *model.Detail {
	return &model.Detail{
		Kind:      "Deployment",
		Namespace: "default",
		Name:      "web",
		Status:    "Available",
		Paused:    paused,
		Revision:  revision,
	}
}

// deploymentRows is a table of one deployment, as the watch would bring it.
func deploymentRows(paused bool) []model.Row {
	row := model.NewRowOf("default", "web", "Available", time.Now().Add(-48*time.Hour),
		map[string]string{
			model.KeyAge:           "2d",
			model.KeyReadyReplicas: "2/2",
			model.KeyUpToDate:      "2",
			model.KeyAvailable:     "2",
			model.KeyImages:        "web:v3",
		})
	row.Paused = paused
	return []model.Row{row}
}

// testRolloutState is the window on a deployment, and the cluster behind it.
func testRolloutState(t *testing.T, paused bool) (*State, *fakeSource) {
	t.Helper()
	s, d := testState(t)
	s.setKind(kube.KindDeployments)
	src := d.last()
	src.rows, src.sent = deploymentRows(paused), false
	s.detail = deploymentDetail(paused, 3)
	return s, src
}

// rolloutHistory is the three revisions the controller kept.
func rolloutHistory() kube.Rollout {
	base := time.Now().Add(-3 * time.Hour)
	return kube.Rollout{
		Deployment:   "web",
		Current:      3,
		HistoryLimit: 2,
		Revisions: []kube.Revision{
			{Revision: 1, ReplicaSet: "web-1", Images: "web:v1", ChangeCause: "first deploy", Created: base},
			{Revision: 2, ReplicaSet: "web-2", Images: "web:v2", ChangeCause: "second deploy", Created: base.Add(time.Hour)},
			{Revision: 3, ReplicaSet: "web-3", Images: "web:v3", ChangeCause: "third deploy", Created: base.Add(2 * time.Hour), Current: true},
		},
	}
}

func TestRolloutHistoryShowsTheRevisionsAndTheLimit(t *testing.T) {
	s, src := testRolloutState(t, false)
	src.rollout = rolloutHistory()

	s.openRollout()
	if !s.rolloutOpen || !s.rolloutLoading {
		t.Fatalf("the dialog is open %v loading %v, want a read under way", s.rolloutOpen, s.rolloutLoading)
	}
	waitActions(t, s, func() bool { return !s.rolloutLoading })
	if s.rolloutErr != "" {
		t.Fatalf("the history read failed: %s", s.rolloutErr)
	}

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{
		"Rollout history · web", "r1", "r2", "r3", "current",
		"web:v1", "first deploy", "keeps the last 2 revisions",
	} {
		if !tt.HasText(want) {
			t.Errorf("the history does not say %q; texts %q", want, tt.Texts())
		}
	}
	if len(s.rollout.Revisions) != 3 {
		t.Errorf("%d revisions on the page, want three", len(s.rollout.Revisions))
	}
}

func TestRollbackAsksWithTheRevisionAndItsImages(t *testing.T) {
	s, src := testRolloutState(t, false)
	src.rollout = rolloutHistory()
	s.openRollout()
	waitActions(t, s, func() bool { return !s.rolloutLoading })

	s.askRollback(s.rollout.Revisions[0])
	if s.rolloutOpen {
		t.Error("the history page stayed open behind the rollback question")
	}
	if s.confirm != confirmRollback || !s.modalOpen {
		t.Fatalf("the dialog is %v open %v, want a rollback question", s.confirm, s.modalOpen)
	}
	if s.target.Revision != 1 || s.target.Images != "web:v1" {
		t.Errorf("the question is about revision %d running %q", s.target.Revision, s.target.Images)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{
		"Roll Deployment web back to revision 1?", "on revision 3 now",
		"web:v1", "counts this as a new revision",
	} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not say %q; texts %q", want, tt.Texts())
		}
	}

	s.runRolloutUndo()
	waitActions(t, s, func() bool { return s.confirm != confirmRollback })
	rolledBack, _ := src.rolloutCalls()
	if !slices.Equal(rolledBack, []int{1}) {
		t.Errorf("asked to roll back %v, want revision 1", rolledBack)
	}
	if !strings.Contains(s.status, "rolled Deployment web back to revision 1") {
		t.Errorf("the status says %q, want it to say what rolled back", s.status)
	}
}

func TestPauseAndResumeAskAndPatchTheOtherDirection(t *testing.T) {
	s, src := testRolloutState(t, false)

	s.askPause()
	if s.confirm != confirmPause || !s.modalOpen {
		t.Fatalf("the dialog is %v open %v, want a pause question", s.confirm, s.modalOpen)
	}
	if !s.target.Paused {
		t.Error("a running deployment asks to pause it")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Pause the rollout of Deployment web?", "makes no new pods", "reversible"} {
		if !tt.HasText(want) {
			t.Errorf("the dialog does not say %q; texts %q", want, tt.Texts())
		}
	}

	s.runPause()
	waitActions(t, s, func() bool { return s.confirm != confirmPause })
	_, paused := src.rolloutCalls()
	if !slices.Equal(paused, []bool{true}) {
		t.Errorf("asked to pause %v, want it paused", paused)
	}
	if !strings.Contains(s.status, "paused Deployment web") {
		t.Errorf("the status says %q, want it to say the pause", s.status)
	}

	// A paused deployment asks to resume it, and patches the other way.
	s.detail = deploymentDetail(true, 3)
	s.askPause()
	if s.target.Paused {
		t.Error("a paused deployment asks to pause it again")
	}
	texts := ui.NewTester(s.View, 1440, 900).Texts()
	if !slices.Contains(texts, "Resume the rollout of Deployment web?") {
		t.Errorf("the dialog asks %q, want it to resume", texts)
	}
	s.runPause()
	waitActions(t, s, func() bool { return s.confirm != confirmPause })
	_, paused = src.rolloutCalls()
	if !slices.Equal(paused, []bool{true, false}) {
		t.Errorf("asked %v, want the pause then the resume", paused)
	}
}

func TestRolloutHistorySaysWhatTheClusterSaid(t *testing.T) {
	s, src := testRolloutState(t, false)
	src.rolloutErr = errors.New(`replicasets.apps is forbidden: User "dev" cannot list`)

	s.openRollout()
	waitActions(t, s, func() bool { return !s.rolloutLoading })
	if !strings.Contains(s.rolloutErr, "forbidden") {
		t.Fatalf("the history error is %q, want the cluster's words", s.rolloutErr)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("forbidden") {
		t.Errorf("the dialog does not show the cluster's words; texts %q", tt.Texts())
	}

	// The cluster may answer the next read: Try again asks it.
	src.mu.Lock()
	src.rolloutErr = nil
	src.mu.Unlock()
	src.rollout = rolloutHistory()
	if err := tt.Click("Try again"); err != nil {
		t.Fatalf("clicking Try again: %v", err)
	}
	tt.Frame()
	waitActions(t, s, func() bool { return !s.rolloutLoading })
	if s.rolloutErr != "" {
		t.Errorf("the retry says %q, want the history", s.rolloutErr)
	}
	if len(s.rollout.Revisions) != 3 {
		t.Errorf("%d revisions after the retry, want three", len(s.rollout.Revisions))
	}
}

func TestDeploymentMenuOffersTheRolloutActions(t *testing.T) {
	s, _ := testRolloutState(t, false)
	tt := ui.NewTester(s.View, 1440, 900)

	if err := tt.RightClick("web"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, want := range []string{"Rollout history…", "Pause rollout…", "Scale…", "Restart…"} {
		if !slices.Contains(menu, want) {
			t.Errorf("the deployment's menu has no %q: %v", want, menu)
		}
	}
	if slices.Contains(menu, "Resume rollout…") {
		t.Errorf("a running deployment's menu offers a resume: %v", menu)
	}

	// A paused deployment's menu says the other direction.
	s2, d2 := testState(t)
	s2.setKind(kube.KindDeployments)
	src := d2.last()
	src.rows, src.sent = deploymentRows(true), false
	tt2 := ui.NewTester(s2.View, 1440, 900)
	if err := tt2.RightClick("web"); err != nil {
		t.Fatal(err)
	}
	menu = tt2.Menu()
	if !slices.Contains(menu, "Resume rollout…") {
		t.Errorf("a paused deployment's menu has no resume: %v", menu)
	}
}

func TestRolloutActionsAreOnlyOfferedForDeployments(t *testing.T) {
	s, d := testState(t)
	s.setKind(kube.KindStatefulSets)
	src := d.last()
	src.rows = []model.Row{model.NewRowOf("default", "db", "Ready", time.Now(),
		map[string]string{model.KeyAge: "1d", model.KeyReadyReplicas: "1/1"})}
	src.sent = false
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.RightClick("db"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, unwanted := range []string{"Rollout history…", "Pause rollout…", "Resume rollout…"} {
		if slices.Contains(menu, unwanted) {
			t.Errorf("a stateful set's menu offers %q: %v", unwanted, menu)
		}
	}
}
