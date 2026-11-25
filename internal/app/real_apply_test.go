package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterApply edits a real object's YAML, checks it with a dry run,
// reads the diff, and writes it with server-side apply: the whole path from the
// panel to the cluster. It then edits the object into something the cluster
// refuses, and checks that the refusal is what the diff shows.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real.png mise exec -- go test ./internal/app -run TestRealClusterApply -v

func TestRealClusterApply(t *testing.T) {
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

	// Edit the object's YAML: add a label, as a user would.
	object := map[string]any{}
	if err := yaml.Unmarshal([]byte(s.detail.YAML), &object); err != nil {
		t.Fatalf("the panel's YAML is not YAML: %v", err)
	}
	meta, ok := object["metadata"].(map[string]any)
	if !ok {
		t.Fatalf("the object has no metadata: %+v", object)
	}
	labels, _ := meta["labels"].(map[string]any)
	if labels == nil {
		labels = map[string]any{}
	}
	labels["kubelens.io/edited"] = "yes"
	meta["labels"] = labels
	edited, err := yaml.Marshal(object)
	if err != nil {
		t.Fatalf("writing the edit: %v", err)
	}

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
		t.Fatalf("the dry run did not come back: %q", s.yamlErr)
	}
	if s.diffErr != "" {
		t.Fatalf("the cluster refused the dry run: %s", s.diffErr)
	}
	if !s.commit {
		t.Fatal("a dry run that passed left nothing to apply")
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-diff.png", s)
	}

	s.applyChecked()
	deadline = time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.diffOpen && !s.applyBusy {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s.diffErr != "" {
		t.Fatalf("the apply was refused: %s", s.diffErr)
	}
	live, err := client.AppsV1().Deployments(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment: %v", err)
	}
	if live.Labels["kubelens.io/edited"] != "yes" {
		t.Errorf("the label did not reach the cluster: %v", live.Labels)
	}
	t.Logf("applied: labels %v", live.Labels)

	// A second edit the cluster must refuse: replicas is not a string.
	s.startEdit()
	bad := map[string]any{}
	if err := yaml.Unmarshal([]byte(s.detail.YAML), &bad); err != nil {
		t.Fatalf("the panel's YAML is not YAML: %v", err)
	}
	badSpec, _ := bad["spec"].(map[string]any)
	badSpec["replicas"] = "not-a-number"
	badYAML, err := yaml.Marshal(bad)
	if err != nil {
		t.Fatalf("writing the bad edit: %v", err)
	}
	s.yamlEdit.Buffer.Reset(string(badYAML))
	s.previewEdit()
	deadline = time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.diffOpen || s.yamlErr != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !s.diffOpen || s.diffErr == "" {
		t.Fatalf("the refused edit did not show on a diff: open %v, error %q", s.diffOpen, s.diffErr)
	}
	t.Logf("the cluster refused the edit: %s", s.diffErr)
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-diff-refused.png", s)
	}
	if s.commit {
		t.Error("a refused edit left something to apply")
	}
}

// TestRealClusterTakesTheFieldsOver makes the cluster refuse a write the way a
// real one does: kubectl applied the deployment, so it owns spec.replicas, and
// the window's change to it is a conflict. The diff then offers to take the
// fields over, and taking them over is what writes.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/conflict.png mise exec -- go test ./internal/app -run TestRealClusterTakesTheFieldsOver -v
func TestRealClusterTakesTheFieldsOver(t *testing.T) {
	realClusterSkip(t)

	namespace := fmt.Sprintf("kubelens-conflict-%d", time.Now().UnixNano())
	kubectlOut(t, "create", "namespace", namespace)
	t.Cleanup(func() { kubectlOut(t, "delete", "namespace", namespace, "--wait=false", "--ignore-not-found") })

	const name = "api"
	manifest := fmt.Sprintf(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: %s
  namespace: %s
spec:
  replicas: 1
  selector:
    matchLabels:
      app: conflict
  template:
    metadata:
      labels:
        app: conflict
    spec:
      containers:
      - name: app
        image: busybox
        command: ["sleep", "3600"]
`, name, namespace)
	file := filepath.Join(t.TempDir(), "deployment.yaml")
	if err := os.WriteFile(file, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	// kubectl writes it as a manager of its own, which is what a conflict needs.
	kubectlOut(t, "apply", "--server-side", "--field-manager=kubectl", "-f", file)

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

	// Change replicas, the field kubectl owns.
	object := map[string]any{}
	if err := yaml.Unmarshal([]byte(s.detail.YAML), &object); err != nil {
		t.Fatalf("the panel's YAML is not YAML: %v", err)
	}
	spec, _ := object["spec"].(map[string]any)
	spec["replicas"] = 2
	edited, err := yaml.Marshal(object)
	if err != nil {
		t.Fatalf("writing the edit: %v", err)
	}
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
		t.Fatalf("the dry run did not come back: %q", s.yamlErr)
	}
	t.Logf("the cluster said: %s", s.diffErr)
	if !s.conflict {
		t.Fatalf("kubectl's field did not read as a conflict: %q", s.diffErr)
	}
	if s.commit {
		t.Fatal("a conflict let the write through")
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-conflict.png", s)
	}

	// Taking the fields over checks again with force, and writes.
	s.takeOverFields()
	deadline = time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.commit || s.diffErr != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !s.commit || s.diffErr != "" {
		t.Fatalf("the forced check did not pass: %q", s.diffErr)
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-conflict-forced.png", s)
	}

	s.applyChecked()
	deadline = time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.diffOpen && !s.applyBusy {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s.diffErr != "" {
		t.Fatalf("the forced write was refused: %s", s.diffErr)
	}

	client := realClient(t)
	live, err := client.AppsV1().Deployments(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment: %v", err)
	}
	if live.Spec.Replicas == nil || *live.Spec.Replicas != 2 {
		t.Fatalf("replicas are %v after taking the field over, want 2", live.Spec.Replicas)
	}
	t.Logf("replicas %d, managed fields now: %d managers", *live.Spec.Replicas, len(live.ManagedFields))
}
