package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// TestRealClusterHelmRepo walks the chart repositories and the install page on a
// real cluster with the real helm: a repository of the test's own is served from
// this process, added to an isolated helm configuration, and the release it
// offers is installed at one version, upgraded to the next one through the
// page's repository picker, and uninstalled.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-helm-repo.png mise exec -- go test ./internal/app -run TestRealClusterHelmRepo -v
func TestRealClusterHelmRepo(t *testing.T) {
	realClusterSkip(t)
	bin, err := helm.Find("")
	if err != nil {
		t.Skipf("helm is not installed, so there is no repository to add: %v", err)
	}
	_, current, err := kube.LoadContexts()
	if err != nil || current == "" {
		t.Fatalf("reading the kubeconfig: %v (current %q)", err, current)
	}
	// helm keeps the repositories in its own configuration: a test must not
	// add one to the helm a person uses.
	work := t.TempDir()
	t.Setenv("HELM_REPOSITORY_CONFIG", filepath.Join(work, "repositories.yaml"))
	t.Setenv("HELM_REPOSITORY_CACHE", filepath.Join(work, "cache"))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client := realClient(t)

	// A chart repository of the test's own, with two versions of one chart,
	// served from this process: no network beyond the loopback.
	repoDir := buildChartRepo(t, ctx, bin, work)
	server := httptest.NewServer(http.FileServer(http.Dir(repoDir)))
	defer server.Close()
	runHelmIn(t, ctx, bin, "", "repo", "index", repoDir, "--url", server.URL)
	t.Cleanup(func() {
		// The test removes the repository itself; this only makes a failed run
		// leave an isolated helm as it was.
		if out, err := runHelmOut(context.Background(), bin, "", "repo", "remove", "kubelens-repo"); err != nil {
			t.Logf("remove the repository at cleanup: %v: %s", err, out)
		}
	})

	namespace := fmt.Sprintf("kubelens-repo-%d", time.Now().UnixNano()%1000000)
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: namespace},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	t.Cleanup(func() {
		police := metav1.DeletePropagationForeground
		if err := client.CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{PropagationPolicy: &police}); err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})
	const release = "probe"
	t.Cleanup(func() {
		// A failed run still leaves the release behind; the namespace goes with
		// it, but helm's answer is worth having in the log.
		out, err := runHelmOut(context.Background(), bin, "", "uninstall", release, "-n", namespace,
			"--kube-context", current)
		if err != nil {
			t.Logf("uninstall at cleanup: %v: %s", err, out)
		}
	})

	// The window, on the cluster the kubeconfig marks current.
	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 60*time.Second)
	s.openView(kindHelm, namespace)

	// The repositories page: helm has none until the test adds this one.
	s.openRepos()
	waitFlushedFor(t, s, 60*time.Second, "the repositories", func() bool { return s.helmReposReady })
	if len(s.helmRepos) != 0 {
		t.Fatalf("the isolated helm already has repositories: %+v", s.helmRepos)
	}
	s.repoNewName, s.repoNewURL = "kubelens-repo", server.URL
	s.addRepo()
	waitFlushedFor(t, s, 90*time.Second, "the added repository", func() bool {
		return !s.repoBusy && len(s.helmRepos) == 1
	})
	if s.repoErr != "" {
		t.Fatalf("adding the repository failed: %s", s.repoErr)
	}
	t.Logf("the page added %s at %s", s.helmRepos[0].Name, s.helmRepos[0].URL)
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-repos.png", s)
	}

	// The install page: the repository, its chart and the versions helm lists.
	s.closeRepos()
	s.openInstall()
	if !s.installOpen {
		t.Fatal("the install page did not open")
	}
	waitFlushedFor(t, s, 90*time.Second, "the chart and its versions", func() bool {
		return s.installRepo == "kubelens-repo" && len(s.installCharts) == 1 && len(s.installVersions) == 2
	})
	if s.installChart != "kubelens-probe" {
		t.Fatalf("the page chose chart %q, want the one the repository offers", s.installChart)
	}
	if got := s.installVersion; got != "0.2.0" {
		t.Errorf("the page chose version %q, want the newest helm listed", got)
	}
	// helm's own answer agrees with what the page offers.
	searched := runHelm(t, ctx, bin, "search", "repo", "kubelens-repo/kubelens-probe", "-o", "json", "--versions")
	for _, version := range []string{"0.1.0", "0.2.0"} {
		if !strings.Contains(searched, `"version":"`+version+`"`) {
			t.Errorf("helm does not list version %s: %s", version, searched)
		}
	}

	// Install the older version through the page, checked against the cluster
	// first: what the dry run renders is what the write makes.
	s.installName, s.installNamespace = release, namespace
	s.installVersion = "0.1.0"
	s.installValues.Buffer.Reset("color: green\n")
	s.checkInstall()
	waitFlushedFor(t, s, 90*time.Second, "the install check", func() bool { return !s.installChecking })
	if s.installErr != "" {
		t.Fatalf("the install check failed: %s", s.installErr)
	}
	if !strings.Contains(s.installResult.Manifest, "kind: ConfigMap") || !strings.Contains(s.installResult.Manifest, "green") {
		t.Errorf("the dry run rendered %q, want the ConfigMap with the values", s.installResult.Manifest)
	}
	if !s.installReady() {
		t.Fatal("the page does not offer to install what the cluster rendered")
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-install.png", s)
	}
	s.runInstall()
	waitFlushedFor(t, s, 120*time.Second, "the install", func() bool { return !s.installOpen && !s.installBusy })
	waitHelmRelease(t, s, release, namespace, 90*time.Second)
	waitFlushedFor(t, s, 90*time.Second, "the installed config map", func() bool {
		return configMapColor(t, client, namespace, release+"-config") == "green"
	})
	listings := runHelm(t, ctx, bin, "list", "-n", namespace, "-o", "json", "--kube-context", current)
	if !strings.Contains(listings, `"chart":"kubelens-probe-0.1.0"`) || !strings.Contains(listings, `"revision":"1"`) {
		t.Errorf("helm lists %s, want version 0.1.0 at revision 1", listings)
	}
	t.Logf("the page installed %s at chart version 0.1.0, color green", release)
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-installed.png", s)
	}

	// Upgrade to the next version of the chart, chosen from the repository.
	chooseRelease(t, s, release)
	releaseRow, ok := s.releaseOf(s.shown[s.rowIdx])
	if !ok {
		t.Fatalf("the table does not hold %s in %s", release, namespace)
	}
	s.openUpgrade(releaseRow)
	if !s.upgradeOpen {
		t.Fatal("the upgrade page did not open")
	}
	waitFlushedFor(t, s, 90*time.Second, "the repository's versions", func() bool {
		return s.upgradeRepo == "kubelens-repo" && len(s.upgradeVersions) == 2
	})
	waitFlushedFor(t, s, 60*time.Second, "the values in the editor", func() bool {
		return s.upgradeValues.Buffer.Len() > 0
	})
	s.upgradeVersion = "0.2.0"
	s.useUpgradeVersion()
	if got, want := s.upgradeChart, "kubelens-repo/kubelens-probe"; got != want {
		t.Fatalf("the page renders %q, want %q", got, want)
	}
	s.checkUpgrade()
	waitFlushedFor(t, s, 90*time.Second, "the upgrade check", func() bool { return !s.upgradeChecking })
	if s.upgradeErr != "" {
		t.Fatalf("the upgrade check failed: %s", s.upgradeErr)
	}
	s.runUpgrade()
	waitFlushedFor(t, s, 120*time.Second, "the upgrade", func() bool {
		return !s.upgradeOpen && !s.upgradeBusy && s.status == "upgraded "+release
	})
	waitFlushedFor(t, s, 90*time.Second, "revision 2 of the newer chart", func() bool {
		s.refresh()
		return len(s.rows) == 1 && s.rows[0].Value(model.KeyRevision) == "2" &&
			strings.Contains(s.rows[0].Value(model.KeyChart), "0.2.0")
	})
	listings = runHelm(t, ctx, bin, "list", "-n", namespace, "-o", "json", "--kube-context", current)
	if !strings.Contains(listings, `"chart":"kubelens-probe-0.2.0"`) {
		t.Errorf("helm lists %s, want the newer chart", listings)
	}
	t.Logf("the page upgraded %s to chart version 0.2.0 from the repository", release)

	// Uninstall, then remove the repository: the table empties, and helm
	// forgets where the chart came from.
	chooseRelease(t, s, release)
	s.openDetail()
	s.askUninstall()
	s.typed = release
	s.runUninstall()
	waitFlushedFor(t, s, 120*time.Second, "the uninstall", func() bool { return !s.modalOpen })
	waitFlushedFor(t, s, 90*time.Second, "the empty table", func() bool {
		s.refresh()
		return s.helmReady && len(s.rows) == 0
	})
	s.openRepos()
	waitFlushedFor(t, s, 60*time.Second, "the repositories", func() bool { return s.helmReposReady })
	s.repoConfirm = "kubelens-repo"
	s.removeRepo()
	waitFlushedFor(t, s, 90*time.Second, "the removed repository", func() bool {
		return !s.repoBusy && len(s.helmRepos) == 0
	})
	if listings := runHelm(t, ctx, bin, "repo", "list", "-o", "json"); strings.Contains(listings, "kubelens-repo") {
		t.Errorf("helm still lists the repository: %s", listings)
	}
	t.Logf("the release and the repository are gone, and the cluster keeps nothing")
}

// buildChartRepo writes two versions of the probe chart and packages them into
// a repository directory, newest first.
func buildChartRepo(t *testing.T, ctx context.Context, bin, work string) string {
	t.Helper()
	repoDir := filepath.Join(work, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"0.1.0", "0.2.0"} {
		chart := writeProbeChartVersion(t, version)
		runHelm(t, ctx, bin, "package", chart, "--destination", repoDir)
	}
	return repoDir
}

// writeProbeChartVersion writes the probe chart at one version: a ConfigMap
// whose color the values set.
func writeProbeChartVersion(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"Chart.yaml": `apiVersion: v2
name: kubelens-probe
version: ` + version + `
appVersion: "1.0"
description: A chart the Kubelens tests install from a repository.
`,
		"values.yaml": `color: blue
`,
		"templates/configmap.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .Release.Name }}-config
data:
  color: {{ default "blue" .Values.color | quote }}
  revision: {{ .Release.Revision | quote }}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// runHelmIn runs helm for the test itself against a context, and keeps its
// answer without failing: a cleanup step has nothing to report to.
func runHelmIn(t *testing.T, ctx context.Context, bin, kubeContext string, args ...string) string {
	t.Helper()
	out, err := runHelmOut(ctx, bin, kubeContext, args...)
	if err != nil {
		t.Fatalf("helm %v: %v\n%s", args, err, out)
	}
	return out
}

// runHelmOut runs helm and answers what it said, error and all.
func runHelmOut(ctx context.Context, bin, kubeContext string, args ...string) (string, error) {
	full := append([]string(nil), args...)
	if kubeContext != "" {
		full = append(full, "--kube-context", kubeContext)
	}
	cmd := exec.CommandContext(ctx, bin, full...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// waitFlushedFor flushes what the background brought until done answers true.
func waitFlushedFor(t *testing.T, s *State, timeout time.Duration, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// waitHelmRelease flushes until the Helm tab shows the release in the namespace.
func waitHelmRelease(t *testing.T, s *State, name, namespace string, timeout time.Duration) {
	t.Helper()
	waitFlushedFor(t, s, timeout, "the release in the table", func() bool {
		s.refresh()
		if s.helmListErr != "" {
			t.Fatalf("helm could not list the releases: %s", s.helmListErr)
		}
		for _, row := range s.rows {
			if row.Name == name && row.Namespace == namespace {
				return true
			}
		}
		return false
	})
}
