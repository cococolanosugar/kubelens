package app

import (
	"context"
	"os"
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
	if !s.pendingApply {
		t.Fatal("a dry run that passed left nothing to apply")
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-diff.png", s)
	}

	s.applyEdit()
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
	if s.pendingApply {
		t.Error("a refused edit left something to apply")
	}
}
