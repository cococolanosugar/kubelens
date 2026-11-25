package kube

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadContexts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	cfg := `apiVersion: v1
kind: Config
current-context: prod
contexts:
- name: prod
  context: {cluster: prod-cluster, user: alice}
- name: dev
  context: {cluster: dev-cluster, user: bob}
clusters:
- name: prod-cluster
  cluster: {server: https://prod.example.com}
- name: dev-cluster
  cluster: {server: https://dev.example.com}
users:
- name: alice
  user: {token: redacted}
- name: bob
  user: {token: redacted}
`
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)

	contexts, current, err := LoadContexts()
	if err != nil {
		t.Fatalf("LoadContexts: %v", err)
	}
	if current != "prod" {
		t.Errorf("current context %q, want prod", current)
	}
	if len(contexts) != 2 {
		t.Fatalf("%d contexts, want 2", len(contexts))
	}
	if contexts[0].Name != "dev" || contexts[1].Name != "prod" {
		t.Errorf("contexts %v, want dev then prod (sorted)", contexts)
	}
	if contexts[1].Server != "https://prod.example.com" || !contexts[1].Current {
		t.Errorf("prod context %+v, want its server and Current", contexts[1])
	}
}
