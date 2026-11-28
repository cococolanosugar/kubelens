package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
	"github.com/xushc/kubelens/internal/store"
)

type fakePhase3Source struct {
	*fakeSource
	mu         sync.Mutex
	downloaded []string
	uploaded   []string
	rules      []kube.AccessRule
}

func (f *fakePhase3Source) DownloadPodFile(_ context.Context, ns, pod, container, remote string) ([]byte, string, error) {
	f.mu.Lock()
	f.downloaded = append(f.downloaded, ns+"/"+pod+"/"+container+":"+remote)
	f.mu.Unlock()
	return []byte("127.0.0.1 localhost\n"), "hosts", nil
}

func (f *fakePhase3Source) UploadPodFile(_ context.Context, ns, pod, container, remoteDir, fileName string, content []byte) error {
	f.mu.Lock()
	f.uploaded = append(f.uploaded, ns+"/"+pod+"/"+container+":"+remoteDir+"/"+fileName+":"+string(content))
	f.mu.Unlock()
	return nil
}

func (f *fakePhase3Source) SelfSubjectRules(_ context.Context, ns string) ([]kube.AccessRule, bool, error) {
	return f.rules, false, nil
}

type fakeDetachTab struct {
	label   string
	stopped bool
	drawn   bool
}

func (d *fakeDetachTab) tabLabel() string { return d.label }
func (d *fakeDetachTab) draw(c *ui.Context, _ *State) {
	d.drawn = true
	ui.Text(c, "Detached "+d.label)
}
func (d *fakeDetachTab) stop() { d.stopped = true }

func TestHotbarProfilesCustomColorAndDetachWindow(t *testing.T) {
	s, _ := testState(t)
	var saved store.Config
	s.saver = func(cfg store.Config) { saved = cfg }

	// Hotbar multi-group switching and persistence
	s.createHotbarProfile("Staging")
	if s.currentHotbarName() != "Staging" {
		t.Fatalf("expected active Hotbar Staging, got %q", s.currentHotbarName())
	}
	if len(saved.Hotbars) != 2 || saved.ActiveHotbar != "Staging" {
		t.Fatalf("expected 2 Hotbar profiles saved, got %+v active=%q", saved.Hotbars, saved.ActiveHotbar)
	}
	s.switchHotbarProfile("Default")
	if s.currentHotbarName() != "Default" {
		t.Fatalf("expected switched back to Default, got %q", s.currentHotbarName())
	}
	// Loading a named profile uses that profile's cluster list rather than HotbarClusters.
	s.useSettings(store.Config{
		HotbarClusters: []string{"prod"},
		Hotbars: []store.HotbarProfile{
			{Name: "Default", Clusters: []string{"prod"}},
			{Name: "DevGroup", Clusters: []string{"dev"}},
		},
		ActiveHotbar: "DevGroup",
	})
	if len(s.hotbar) != 1 || s.hotbar[0] != "dev" || s.currentHotbarName() != "DevGroup" {
		t.Fatalf("expected DevGroup to load [dev], got %v active=%q", s.hotbar, s.currentHotbarName())
	}

	// Custom cluster color + emoji inside Cluster Settings
	s.openClusterPrefs("prod")
	s.clusterPrefsDraft.color = "teal"
	s.clusterPrefsDraft.icon = "⚓"
	s.saveClusterPrefs()
	if s.clusterPref("prod").Color != "teal" || s.clusterPref("prod").Icon != "⚓" {
		t.Fatalf("expected cluster color teal + emoji ⚓ saved, got %+v", s.clusterPref("prod"))
	}
	s.setClusterBadgeIcon("prod", "🖥️")
	s.setClusterBadgeColor("prod", "red")
	if s.clusterPref("prod").Icon != "🖥️" || s.clusterPref("prod").Color != "red" {
		t.Fatalf("expected hotbar quick badge setters, got %+v", s.clusterPref("prod"))
	}
	if clusterBadgeEmoji("nodes") != "🖥️" || clusterBadgeEmoji("") != "" {
		t.Fatal("expected legacy SVG keys to map to emoji and Letters to stay monogram")
	}
	s.randomizeClusterBadgeColor("prod")
	s.randomizeClusterBadgeIcon("prod")
	if s.clusterPref("prod").Color == "" || s.clusterPref("prod").Icon == "" {
		t.Fatalf("expected random badge color/emoji to pick named values, got %+v", s.clusterPref("prod"))
	}
	if clusterBadgeEmoji(s.clusterPref("prod").Icon) == "" {
		t.Fatalf("random emoji %q did not resolve", s.clusterPref("prod").Icon)
	}

	// Dock tab detach to independent window
	var (
		detachedTitle  string
		detachedDraw   func(*ui.Context)
		detachedClose  func()
		detachedClosed bool
	)
	s.SetDetachWindow(func(title string, draw func(*ui.Context), onClose func()) func() {
		detachedTitle, detachedDraw, detachedClose = title, draw, onClose
		return func() { detachedClosed = true }
	})
	tab := &fakeDetachTab{label: "Logs · api"}
	s.tabs = []dockTab{tab}
	s.tab, s.dockOpen = 0, true

	s.detachTab(0)
	if len(s.tabs) != 0 || s.dockOpen {
		t.Fatalf("expected dock empty and closed after detach, len=%d open=%v", len(s.tabs), s.dockOpen)
	}
	if !s.hasTab(tab) {
		t.Fatal("expected hasTab to stay true while tab is detached")
	}
	if tab.stopped {
		t.Fatal("tab should not stop when detached")
	}
	if !strings.Contains(detachedTitle, "Logs · api") || detachedDraw == nil || detachedClose == nil {
		t.Fatalf("unexpected detach callback args: title=%q", detachedTitle)
	}
	tt := ui.NewTester(detachedDraw, 800, 500)
	tt.Frame()
	if !tab.drawn || !tt.HasText("Detached Logs · api") {
		t.Fatalf("expected detached window rendered tab content; drawn=%v texts=%q", tab.drawn, tt.Texts())
	}
	detachedClose()
	if !tab.stopped || len(s.detachedTabs) != 0 || s.hasTab(tab) {
		t.Fatalf("expected detached window close to stop tab and unregister")
	}

	// Detached logTab must still drain log batches via flushStreams.
	lt := &logTab{namespace: "default", pod: "api-1", chunks: make(chan logBatch, 2)}
	s.tabs = []dockTab{lt}
	s.detachTab(0)
	lt.chunks <- logBatch{lines: []string{"detached log line"}}
	s.flushStreams()
	if len(lt.lines) != 1 || lt.lines[0] != "detached log line" {
		t.Fatalf("expected detached logTab to drain batches, got %v", lt.lines)
	}
	s.closeAllTabs()
	if !detachedClosed || len(s.detachedTabs) != 0 {
		t.Fatalf("expected closeAllTabs to stop and close detached tab; closed=%v remaining=%d",
			detachedClosed, len(s.detachedTabs))
	}
}

func TestKubeconfigDirSyncPasteYAMLPodCopyAndRBAC(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	base := d.last()
	base.byKind = map[string][]model.Row{
		kube.KindPods:  {model.NewRowOf("default", "api-1", "Running", now, nil)},
		kube.KindRoles: {model.NewRowOf("default", "reader", "Active", now, nil)},
	}
	src := &fakePhase3Source{
		fakeSource: base,
		rules: []kube.AccessRule{
			{APIGroups: "core", Resources: "pods", Verbs: "get, list, watch"},
		},
	}
	s.src = src

	// Kubeconfig directory sync & Paste YAML import
	syncDir := t.TempDir()
	importDir := t.TempDir()
	s.pasteKubeDir = importDir
	s.openPasteKubeconfig()
	s.pasteKubeName = "stage"
	s.pasteKubeYAML = "apiVersion: v1\nkind: Config\nclusters:\n- name: stg\n  cluster:\n    server: https://10.0.0.1:6443\ncontexts:\n- name: stg\n  context:\n    cluster: stg\n    user: u\n"
	s.importKubeconfigYAML()
	if s.pasteKubeOpen || s.pasteKubeErr != "" {
		t.Fatalf("expected paste kubeconfig succeeded, err=%q", s.pasteKubeErr)
	}
	t.Cleanup(func() { kube.UseKubeconfigs(nil) })

	if err := os.WriteFile(filepath.Join(syncDir, "team.yaml"), []byte(s.pasteKubeYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	s.kubeDirNew = syncDir
	s.addKubeconfigDir()
	eff, _ := s.effectiveKubeconfigPaths()
	if !strings.Contains(strings.Join(eff, ","), filepath.Join(syncDir, "team.yaml")) {
		t.Fatalf("expected synced dir kubeconfig in effective paths: %v", eff)
	}
	waitState(t, s, "reconnected after kubeconfig dir sync", func() bool { return s.phase == phaseLive })
	s.src = src

	// Pod Download & Upload
	s.setKind(kube.KindPods)
	base.sent = false
	s.flush()
	tt := ui.NewTester(s.View, 1440, 900)
	s.openRow(0)
	tt.Frame()
	tt.Frame()
	if s.detail == nil {
		t.Fatalf("detail nil; phase=%v shown=%d kind=%q texts=%q", s.phase, len(s.shown), s.kind, tt.Texts())
	}
	b, ok := tt.Find("Files…")
	if !ok {
		t.Fatalf("Files… button not found; detail=%+v texts=%q", s.detail.Kind, tt.Texts())
	}
	if err := tt.Click("Files…"); err != nil {
		t.Fatalf("click Files…: %v", err)
	}
	tt.Frame()
	if !s.cpOpen {
		db, _ := tt.Find("Debug")
		eb, _ := tt.Find("Evict")
		dlb, _ := tt.Find("Delete")
		ov, _ := tt.Find("Overview")
		t.Fatalf("expected Pod Copy modal open; cpPod=%q debug=%+v evict=%+v copy=%+v del=%+v ov=%+v status=%q",
			s.cpPod, db, eb, b, dlb, ov, s.status)
	}
	destFile := filepath.Join(t.TempDir(), "hosts.txt")
	s.cpRemotePath = "/etc/hosts"
	s.cpLocalPath = destFile
	s.runPodDownload()
	waitState(t, s, "pod file downloaded", func() bool {
		_, err := os.Stat(destFile)
		return err == nil
	})
	s.cpUploadMode = true
	s.cpRemotePath = "/tmp"
	s.runPodUpload()
	waitState(t, s, "pod file uploaded", func() bool {
		src.mu.Lock()
		defer src.mu.Unlock()
		return len(src.uploaded) == 1
	})
	s.closePodCopy()

	// RBAC SelfSubjectRulesReview modal from Access Control page
	s.setKind(kube.KindRoles)
	base.sent = false
	s.flush()
	tt.Frame()
	tt.Click("My RBAC…")
	waitState(t, s, "rbac rules loaded", func() bool { return s.rbacOpen && len(s.rbacRules) == 1 })
	tt.Frame()
	if !tt.HasText("get, list, watch") || !tt.HasText("core / pods") {
		t.Fatalf("expected RBAC rules rendered; texts %q", tt.Texts())
	}
}
