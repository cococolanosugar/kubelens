package kube

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestScanKubeconfigDirsAndImportYAML(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "subdir")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `apiVersion: v1
kind: Config
clusters:
- name: staging
  cluster:
    server: https://127.0.0.1:6443
contexts:
- name: staging
  context:
    cluster: staging
    user: admin
current-context: staging
`
	imported, err := ImportKubeconfigYAML(raw, dir, "staging-cluster")
	if err != nil {
		t.Fatalf("ImportKubeconfigYAML: %v", err)
	}
	if !strings.HasSuffix(imported, "staging-cluster.yaml") {
		t.Fatalf("unexpected imported path %q", imported)
	}

	files, probs := ScanKubeconfigDirs([]string{dir, filepath.Join(dir, "missing-dir")})
	if len(files) != 1 || files[0] != imported {
		t.Fatalf("ScanKubeconfigDirs files = %v, want [%s]", files, imported)
	}
	if len(probs) != 1 || !strings.Contains(probs[0], "missing-dir") {
		t.Fatalf("ScanKubeconfigDirs problems = %v", probs)
	}

	if _, err := ImportKubeconfigYAML("not: [valid", dir, "bad"); err == nil {
		t.Fatal("expected error for invalid kubeconfig YAML")
	}
}

func TestSingleFileTarRoundTrip(t *testing.T) {
	payload := []byte("hello container config\nline2\n")
	rawTar, err := BuildSingleFileTar("app.conf", payload)
	if err != nil {
		t.Fatalf("BuildSingleFileTar: %v", err)
	}
	got, name, err := ExtractSingleFileTar(bytes.NewReader(rawTar))
	if err != nil {
		t.Fatalf("ExtractSingleFileTar: %v", err)
	}
	if name != "app.conf" || !bytes.Equal(got, payload) {
		t.Fatalf("got name=%q data=%q", name, got)
	}
}

func TestSelfSubjectRulesReview(t *testing.T) {
	client := fake.NewClientset()
	client.PrependReactor("create", "selfsubjectrulesreviews", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, &authorizationv1.SelfSubjectRulesReview{
			Status: authorizationv1.SubjectRulesReviewStatus{
				ResourceRules: []authorizationv1.ResourceRule{
					{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get", "list", "watch"}},
					{APIGroups: []string{"apps"}, Resources: []string{"deployments"}, Verbs: []string{"get", "patch"}},
				},
			},
		}, nil
	})
	conn := &Connection{client: client}
	rules, incomplete, err := conn.SelfSubjectRules(context.Background(), "payments")
	if err != nil {
		t.Fatalf("SelfSubjectRules: %v", err)
	}
	if incomplete || len(rules) != 2 || rules[0].Resources != "deployments" || rules[1].Resources != "pods" {
		t.Fatalf("unexpected rules: %+v incomplete=%v", rules, incomplete)
	}
}
