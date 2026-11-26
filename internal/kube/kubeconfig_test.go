package kube

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The window reads the kubeconfig files it is given the way kubectl reads them:
// in order, and the first file that names a context wins.

func writeKubeconfig(t *testing.T, dir, name, cluster, server string, contexts ...string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("apiVersion: v1\nkind: Config\nclusters:\n")
	b.WriteString("- name: " + cluster + "\n  cluster:\n    server: " + server + "\n")
	b.WriteString("contexts:\n")
	for _, ctx := range contexts {
		b.WriteString("- name: " + ctx + "\n  context:\n    cluster: " + cluster + "\n    user: u\n")
	}
	b.WriteString("current-context: " + contexts[0] + "\nusers:\n- name: u\n  user:\n    token: t\n")
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestTheFirstKubeconfigThatNamesAContextWins(t *testing.T) {
	dir := t.TempDir()
	first := writeKubeconfig(t, dir, "first.yaml", "cluster-a", "https://a.example.com", "alpha")
	second := writeKubeconfig(t, dir, "second.yaml", "cluster-b", "https://b.example.com", "beta", "alpha")

	UseKubeconfigs([]string{first, second})
	t.Cleanup(func() { UseKubeconfigs(nil) })

	contexts, current, err := LoadContexts()
	if err != nil {
		t.Fatalf("load the contexts: %v", err)
	}
	if current != "alpha" {
		t.Errorf("the current context is %q, want alpha", current)
	}
	byName := map[string]Context{}
	for _, ctx := range contexts {
		byName[ctx.Name] = ctx
	}
	if len(contexts) != 2 {
		t.Fatalf("read %d contexts (%v), want alpha and beta", len(contexts), targets(contexts))
	}
	if got := byName["alpha"].Server; got != "https://a.example.com" {
		t.Errorf("alpha reads %q, want the first file's server", got)
	}
	if got := byName["beta"].Server; got != "https://b.example.com" {
		t.Errorf("beta reads %q, want the second file's server", got)
	}
	// The order the files are read in decides the winner: the same two files
	// the other way round give alpha the other cluster.
	UseKubeconfigs([]string{second, first})
	contexts, _, err = LoadContexts()
	if err != nil {
		t.Fatalf("load the contexts again: %v", err)
	}
	for _, ctx := range contexts {
		if ctx.Name == "alpha" && ctx.Server != "https://b.example.com" {
			t.Errorf("with the order reversed alpha reads %q, want the second file's server", ctx.Server)
		}
	}
}

func TestKubeconfigProblemsNamesTheFilesItCannotRead(t *testing.T) {
	dir := t.TempDir()
	good := writeKubeconfig(t, dir, "good.yaml", "c", "https://c.example.com", "ctx")
	problems := KubeconfigProblems([]string{good, filepath.Join(dir, "missing.yaml"), dir})
	if len(problems) != 2 {
		t.Fatalf("%d problems (%v), want the missing file and the directory", len(problems), problems)
	}
	if !strings.Contains(problems[0], "missing.yaml") {
		t.Errorf("the first problem is %q, want the missing file", problems[0])
	}
	if !strings.Contains(problems[1], "is a directory") {
		t.Errorf("the second problem is %q, want the directory", problems[1])
	}
}

func TestAnEmptyListLeavesTheEnvironmentAlone(t *testing.T) {
	t.Setenv("KUBECONFIG", "/somewhere/of/the/users")
	UseKubeconfigs(nil)
	if got := os.Getenv("KUBECONFIG"); got != "/somewhere/of/the/users" {
		t.Errorf("KUBECONFIG is %q, want the one the user set", got)
	}
}

// targets names the contexts a test read, for its failures.
func targets(contexts []Context) []string {
	out := make([]string, len(contexts))
	for i, ctx := range contexts {
		out[i] = ctx.Name
	}
	return out
}
