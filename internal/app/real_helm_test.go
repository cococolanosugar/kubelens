package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// TestRealClusterHelm walks the Helm tab on a real cluster with the real helm:
// install a chart of its own in a namespace of its own, read it in the table,
// check an upgrade against the cluster, write it, roll it back, and uninstall
// it. Only the release the test installs is ever touched.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-helm.png mise exec -- go test ./internal/app -run TestRealClusterHelm -v
func TestRealClusterHelm(t *testing.T) {
	realClusterSkip(t)
	bin, err := helm.Find("")
	if err != nil {
		t.Skipf("helm is not installed, so there is no Helm tab to test: %v", err)
	}
	_, current, err := kube.LoadContexts()
	if err != nil || current == "" {
		t.Fatalf("reading the kubeconfig: %v (current %q)", err, current)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client := realClient(t)

	namespace := fmt.Sprintf("kubelens-helm-%d", time.Now().UnixNano()%1000000)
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

	chart := writeProbeChart(t)
	// The values are given at install time, so the release really has
	// user-supplied values: the panel and the upgrade page start from them.
	valuesFile := filepath.Join(t.TempDir(), "values.yaml")
	if err := os.WriteFile(valuesFile, []byte("color: blue\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const release = "kubelens-probe"
	runHelm(t, ctx, bin, "install", release, chart, "-n", namespace, "-f", valuesFile,
		"--kube-context", current, "--timeout", "90s")
	t.Cleanup(func() {
		// A failed run still leaves the release behind; the namespace goes with
		// it, but helm's answer is worth having in the log.
		out, err := exec.Command(bin, "uninstall", release, "-n", namespace,
			"--kube-context", current).CombinedOutput()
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
	waitHelmRevision(t, s, 1, 90*time.Second)

	row := s.rows[0]
	if row.Name != release || row.Namespace != namespace {
		t.Fatalf("the table shows %s/%s, want %s/%s", row.Namespace, row.Name, namespace, release)
	}
	for key, want := range map[string]string{
		model.KeyStatus:     "deployed",
		model.KeyChart:      "kubelens-probe-0.1.0",
		model.KeyAppVersion: "1.0",
		model.KeyRevision:   "1",
	} {
		if got := row.Value(key); got != want {
			t.Errorf("%s cell = %q, want %q", key, got, want)
		}
	}
	// helm's own answer agrees with the table.
	if listings := runHelm(t, ctx, bin, "list", "-n", namespace, "-o", "json",
		"--kube-context", current); !strings.Contains(listings, `"revision":"1"`) {
		t.Errorf("helm lists %s, want revision 1", listings)
	}
	t.Logf("the tab reads %s at %s, chart %s", row.Name, row.Value(model.KeyRevision), row.Value(model.KeyChart))
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-tab.png", s)
	}

	// The panel: the values the release was given, and its fields.
	chooseRelease(t, s, release)
	s.openDetail()
	waitFor(t, 30*time.Second, "the values in the panel", func() bool {
		s.flush()
		return strings.Contains(s.yaml.Buffer.String(), "color: blue")
	})
	t.Logf("the panel holds %q", strings.TrimSpace(s.yaml.Buffer.String()))

	// Upgrade: a refused render keeps helm's words, a passing one may be
	// written, and the cluster really changes.
	releaseRow, _ := s.releaseOf(s.shown[s.rowIdx])
	s.openUpgrade(releaseRow)
	if !s.upgradeOpen {
		t.Fatal("the upgrade page did not open")
	}
	s.upgradeChart = chart
	waitFor(t, 30*time.Second, "the values in the editor", func() bool {
		s.flush()
		return s.upgradeValues.Buffer.Len() > 0
	})

	s.upgradeValues.Buffer.Reset("color: [unclosed\n")
	s.checkUpgrade()
	waitFor(t, 60*time.Second, "the refused check", func() bool {
		s.flush()
		return !s.upgradeChecking
	})
	if s.upgradeErr == "" || s.upgradePassed {
		t.Fatalf("a broken values file passed the dry run: %q", s.upgradeErr)
	}
	t.Logf("the dry run refused the values: %s", firstLine(s.upgradeErr))

	s.upgradeValues.Buffer.Reset("color: green\n")
	s.checkUpgrade()
	waitFor(t, 90*time.Second, "the dry run", func() bool {
		s.flush()
		return !s.upgradeChecking
	})
	if s.upgradeErr != "" {
		t.Fatalf("the dry run failed: %s", s.upgradeErr)
	}
	if !strings.Contains(s.upgradeResult.Manifest, "kind: ConfigMap") || !strings.Contains(s.upgradeResult.Manifest, "green") {
		t.Errorf("the dry run rendered %q, want the ConfigMap with the new color", s.upgradeResult.Manifest)
	}
	if !s.upgradeReady() {
		t.Fatal("the page does not offer to write what the cluster rendered")
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-upgrade.png", s)
	}

	s.runUpgrade()
	waitFor(t, 120*time.Second, "the upgrade", func() bool {
		s.flush()
		return !s.upgradeOpen && !s.upgradeBusy && s.status == "upgraded "+release
	})
	waitHelmRevision(t, s, 2, 120*time.Second)
	waitFor(t, 90*time.Second, "the upgraded config map", func() bool {
		return configMapColor(t, client, namespace, release+"-config") == "green"
	})
	t.Logf("revision 2 runs with color green, as the dry run rendered")

	// Rollback: the history offers revision 1, and the release goes back to it.
	chooseRelease(t, s, release)
	s.openHistory(releaseRow, true)
	waitFor(t, 60*time.Second, "the history", func() bool {
		s.flush()
		return !s.historyLoading
	})
	if s.historyErr != "" {
		t.Fatalf("the history failed: %s", s.historyErr)
	}
	if len(s.historyRevs) != 2 || s.historyRevs[1].Revision != 2 {
		t.Fatalf("history holds %+v, want revisions 1 and 2", s.historyRevs)
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-history.png", s)
	}
	s.historyConfirm = 1
	s.runRollback(1)
	waitFor(t, 120*time.Second, "the rollback", func() bool {
		s.flush()
		return !s.historyOpen && !s.historyBusy
	})
	waitHelmRevision(t, s, 3, 120*time.Second)
	waitFor(t, 90*time.Second, "the rolled back config map", func() bool {
		return configMapColor(t, client, namespace, release+"-config") == "blue"
	})
	t.Logf("revision 3 is the rollback to revision 1: color blue again")

	// Uninstall: the name typed, then the release gone from the table and from
	// helm.
	chooseRelease(t, s, release)
	s.openDetail()
	s.askUninstall()
	s.typed = "not-the-name"
	s.runUninstall()
	if s.actionErr == "" {
		t.Fatal("a mistyped release name went through")
	}
	s.typed = release
	s.runUninstall()
	waitFor(t, 120*time.Second, "the uninstall", func() bool {
		s.flush()
		return !s.modalOpen
	})
	waitFor(t, 90*time.Second, "the empty table", func() bool {
		s.flush()
		s.refresh()
		return s.helmReady && len(s.rows) == 0
	})
	if listings := runHelm(t, ctx, bin, "list", "-n", namespace, "-o", "json",
		"--kube-context", current); strings.Contains(listings, release) {
		t.Errorf("helm still lists the release: %s", listings)
	}
	t.Logf("the release is gone from the table and from helm")
}

// writeProbeChart writes a chart of the test's own: one ConfigMap whose color
// the test changes, and whose revision the release stamps.
func writeProbeChart(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"Chart.yaml": `apiVersion: v2
name: kubelens-probe
version: 0.1.0
appVersion: "1.0"
description: A chart the Kubelens tests install and change.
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

// runHelm runs helm for the test itself, to install the chart and to check what
// the table says against what helm says.
func runHelm(t *testing.T, ctx context.Context, bin string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("helm %v: %v\n%s", args, err, stderr.String())
	}
	return stdout.String()
}

// waitHelmRevision flushes until the Helm tab shows the release at a revision.
func waitHelmRevision(t *testing.T, s *State, revision int, timeout time.Duration) {
	t.Helper()
	want := strconv.Itoa(revision)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		s.refresh()
		if s.helmListErr != "" {
			t.Fatalf("helm could not list the releases: %s", s.helmListErr)
		}
		if len(s.rows) == 1 && s.rows[0].Value(model.KeyRevision) == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the tab did not show revision %d: %d rows, %+v", revision, len(s.rows), s.rows)
}

// waitFor flushes the window until what the background brought says done, or
// the timeout runs out.
func waitFor(t *testing.T, timeout time.Duration, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if done() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// configMapColor reads a color back from the cluster, empty while it is not
// there yet.
func configMapColor(t *testing.T, client kubernetes.Interface, namespace, name string) string {
	t.Helper()
	configMap, err := client.CoreV1().ConfigMaps(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		return ""
	}
	return configMap.Data["color"]
}

// firstLine is the first line of what helm said, for a log.
func firstLine(said string) string {
	if line, _, ok := strings.Cut(said, "\n"); ok {
		return line
	}
	return said
}
