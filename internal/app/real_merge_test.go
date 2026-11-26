package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterMergesAChangeThatArrivedDuringTheEdit runs the merge against a
// real cluster: an edit that adds a label, a label another kubectl writes while
// the editor is open, and the merge that keeps both. It then has both sides add
// the same label with different values, and checks that the conflict is a
// question whose answer is what reaches the cluster.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-merge.png mise exec -- go test ./internal/app -run TestRealClusterMerges -v

func TestRealClusterMergesAChangeThatArrivedDuringTheEdit(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	namespace, name := startDeployment(t, client)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.setKind(kube.KindDeployments)
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 1, 60*time.Second)
	s.rowIdx = 0
	s.selectRow()
	s.openDetail()
	if !s.detailOpen {
		t.Fatal("the panel did not open on the deployment")
	}

	// The edit adds a label of its own.
	object := objectOfYAML(s.detail.YAML)
	if object == nil {
		t.Fatalf("the panel's YAML is not an object:\n%s", s.detail.YAML)
	}
	labels := objectLabels(object)
	labels["kubelens.io/edit"] = "yes"
	s.detailTab = 1
	s.startEdit()
	editTo(t, s, object)

	// Another tool adds another label while the editor is open.
	kubectlOut(t, "label", "deployment", name, "-n", namespace, "team=a", "--overwrite")

	// The check stops on the object that changed, not on the edit alone.
	s.previewEdit()
	waitMerge(t, s, 60*time.Second, "the change the cluster made", func() bool { return s.changedOpen })
	if s.diffOpen {
		t.Error("the change went straight to a diff")
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-changed.png", s)
	}

	// Merging keeps both labels, and the merge is what the cluster checks.
	s.reFetchAndMerge()
	if s.mergeOpen {
		t.Fatalf("two labels of different names were a conflict: %+v", s.mergeConflicts)
	}
	waitMerge(t, s, 60*time.Second, "the merged check", func() bool { return s.diffOpen })
	if s.diffErr != "" {
		t.Fatalf("the cluster refused the merged object: %s", s.diffErr)
	}
	if !s.commit {
		t.Fatal("the merged object did not pass its check")
	}
	merged := objectOfYAML(s.yamlEdit.Buffer.String())
	held := objectLabels(merged)
	if held["kubelens.io/edit"] != "yes" {
		t.Errorf("the edit's label is missing from the merged object: %v", held)
	}
	if held["team"] != "a" {
		t.Errorf("the label kubectl wrote is missing from the merged object: %v", held)
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-diff.png", s)
	}

	s.applyChecked()
	waitMerge(t, s, 60*time.Second, "the merged write", func() bool { return !s.diffOpen && !s.applyBusy })
	if s.diffErr != "" {
		t.Fatalf("the merged write was refused: %s", s.diffErr)
	}
	live, err := client.AppsV1().Deployments(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment: %v", err)
	}
	if live.Labels["kubelens.io/edit"] != "yes" || live.Labels["team"] != "a" {
		t.Fatalf("the cluster holds %v, want both labels", live.Labels)
	}
	t.Logf("merged: labels %v", live.Labels)

	// The panel follows the object to the version the write made; the next edit
	// begins from it.
	waitMerge(t, s, 60*time.Second, "the panel to follow the write", func() bool {
		s.flush()
		return objectLabels(objectOfYAML(s.detail.YAML))["team"] == "a"
	})

	// Both sides add the same label, differently: that is a question, not a
	// merge.
	object = objectOfYAML(s.detail.YAML)
	labels = objectLabels(object)
	labels["stage"] = "beta"
	s.startEdit()
	editTo(t, s, object)
	kubectlOut(t, "label", "deployment", name, "-n", namespace, "stage=prod", "--overwrite")

	s.previewEdit()
	waitMerge(t, s, 60*time.Second, "the change the cluster made", func() bool { return s.changedOpen })
	s.reFetchAndMerge()
	waitMerge(t, s, 60*time.Second, "the conflict", func() bool { return s.mergeOpen })
	if len(s.mergeConflicts) != 1 {
		t.Fatalf("the same label added twice is %d conflicts: %+v", len(s.mergeConflicts), s.mergeConflicts)
	}
	conflict := s.mergeConflicts[0]
	if conflict.Path != "metadata.labels.stage" {
		t.Errorf("the conflict is at %q, want metadata.labels.stage", conflict.Path)
	}
	if conflict.Ours != "beta" || conflict.Theirs != "prod" {
		t.Errorf("the conflict holds %v and %v, want beta and prod", conflict.Ours, conflict.Theirs)
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-conflict.png", s)
	}

	// The cluster's value wins, and that is what it writes.
	s.chooseConflict(conflict.Path, "theirs")
	s.finishMerge()
	waitMerge(t, s, 60*time.Second, "the decided check", func() bool { return s.diffOpen })
	if s.diffErr != "" {
		t.Fatalf("the cluster refused the decided object: %s", s.diffErr)
	}
	s.applyChecked()
	waitMerge(t, s, 60*time.Second, "the decided write", func() bool { return !s.diffOpen && !s.applyBusy })
	if s.diffErr != "" {
		t.Fatalf("the decided write was refused: %s", s.diffErr)
	}
	live, err = client.AppsV1().Deployments(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment: %v", err)
	}
	if live.Labels["stage"] != "prod" {
		t.Errorf("the cluster holds stage=%q, want the cluster's prod", live.Labels["stage"])
	}
	if live.Labels["kubelens.io/edit"] != "yes" {
		t.Errorf("the earlier merged label is gone: %v", live.Labels)
	}
	t.Logf("decided: labels %v", live.Labels)
}

// objectLabels reads an object's labels, adding the map when it has none.
func objectLabels(object map[string]any) map[string]any {
	meta, _ := object["metadata"].(map[string]any)
	labels, _ := meta["labels"].(map[string]any)
	if labels == nil {
		labels = map[string]any{}
		meta["labels"] = labels
	}
	return labels
}

// waitMerge drives the state until done answers true, or fails with what the
// window was showing.
func waitMerge(t *testing.T, s *State, timeout time.Duration, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("waited %s for %s: diff %v %q, yaml %q, changed %v %q, merge %v %q",
		timeout, what, s.diffOpen, s.diffErr, s.yamlErr, s.changedOpen, s.changedFields, s.mergeOpen, s.mergeErr)
}
