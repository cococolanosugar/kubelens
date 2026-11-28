package app

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
	"github.com/xushc/kubelens/internal/store"
)

// settingsState is a state with a kubeconfig and no cluster: what the window
// keeps between runs needs neither.
func settingsState(t *testing.T) *State {
	t.Helper()
	return newState(func() ([]kube.Context, string, error) {
		return []kube.Context{
			{Name: "dev", Cluster: "dev", Server: "https://dev.example.com"},
			{Name: "prod", Cluster: "prod", Server: "https://prod.example.com", Current: true},
		}, "prod", nil
	}, func(context.Context, string) (Source, error) {
		return nil, errors.New("this test never dials a cluster")
	})
}

// keepSettings records the snapshots a state hands its store.
func keepSettings(s *State) *[]store.Config {
	kept := &[]store.Config{}
	s.saver = func(c store.Config) { *kept = append(*kept, c) }
	return kept
}

// The window a person runs twice finds its cluster hotbar, its hidden columns
// and its namespace where it left them.
func TestHotbarColumnsAndNamespaceSurviveARestart(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	s.nsValue = "kube-system"
	s.watchNamespace(true)
	s.dragHotbarCluster(1, 0)
	s.toggleColumn(model.KeyNode)

	if len(*kept) == 0 {
		t.Fatal("the window kept nothing after four changes")
	}
	last := (*kept)[len(*kept)-1]
	if last.LastContext != "prod" {
		t.Errorf("last context = %q, want prod", last.LastContext)
	}
	if ns := last.Namespaces["prod"]; ns != "kube-system" {
		t.Errorf("namespace = %q, want kube-system", ns)
	}
	if len(last.HotbarClusters) != 2 || last.HotbarClusters[0] != "dev" || last.HotbarClusters[1] != "prod" {
		t.Errorf("hotbarClusters = %v, want [dev prod]", last.HotbarClusters)
	}
	if keys := last.HiddenColumns[kube.KindPods]; len(keys) != 1 || keys[0] != model.KeyNode {
		t.Errorf("hidden columns = %v, want [node]", keys)
	}

	// The next run reads that file.
	next := settingsState(t)
	next.useSettings(last)
	if len(next.hotbar) != 2 || next.hotbar[0] != "dev" || next.hotbar[1] != "prod" {
		t.Errorf("hotbar %v after the restart, want [dev prod]", next.hotbar)
	}
	if !next.hiddenFor(kube.KindPods)[model.KeyNode] {
		t.Error("the Node column is shown again after the restart")
	}
	if next.nsValue != "kube-system" {
		t.Errorf("namespace filter %q after the restart, want kube-system", next.nsValue)
	}
}

// The context the window was left on is the one it reopens, rather than the
// kubeconfig's current one.
func TestTheContextLeftOnIsReopened(t *testing.T) {
	s := settingsState(t)
	if s.active != "prod" {
		t.Fatalf("active context %q before the settings, want the current one", s.active)
	}
	s.useSettings(store.Config{
		LastContext: "dev",
		Namespaces:  map[string]string{"dev": "zadig"},
	})
	if s.active != "dev" {
		t.Errorf("active context %q, want dev", s.active)
	}
	if s.contextIdx != 0 {
		t.Errorf("the context list chose %d, want dev at 0", s.contextIdx)
	}
	if s.nsValue != "zadig" {
		t.Errorf("namespace filter %q, want zadig", s.nsValue)
	}
}

// A context the kubeconfig no longer has is not reopened: the settings say what
// the window did last, the kubeconfig says what can be done now.
func TestAGoneContextIsNotReopened(t *testing.T) {
	s := settingsState(t)
	s.useSettings(store.Config{LastContext: "retired-cluster"})
	if s.active != "prod" {
		t.Errorf("active context %q, want the kubeconfig's current one", s.active)
	}
}

// Every namespace is the default, so leaving a context there clears what the
// file says rather than writing the default over the namespace it had.
func TestLeavingAContextOnEveryNamespaceClearsIt(t *testing.T) {
	s := settingsState(t)
	s.useSettings(store.Config{Namespaces: map[string]string{"prod": "zadig"}})
	s.nsValue = "zadig"
	s.watchNamespace(true)
	if s.savedNS["prod"] != "zadig" {
		t.Fatalf("saved namespace %q, want zadig", s.savedNS["prod"])
	}
	s.nsValue = allNamespaces
	s.watchNamespace(true)
	if ns, ok := s.savedNS["prod"]; ok {
		t.Errorf("saved namespace %q after every namespace, want none", ns)
	}
	if got := s.settings(); got.Namespaces != nil {
		t.Errorf("the snapshot still holds %v", got.Namespaces)
	}
}

// The hotbar order is preserved across settings loads, including inactive
// clusters.
func TestTheHotbarOfAnotherContextIsKept(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	s.useSettings(store.Config{HotbarClusters: []string{"dev", "prod"}})
	s.toggleColumn(model.KeyNode)
	if len(*kept) == 0 {
		t.Fatal("the window kept nothing")
	}
	last := (*kept)[len(*kept)-1]
	if len(last.HotbarClusters) != 2 || last.HotbarClusters[0] != "dev" || last.HotbarClusters[1] != "prod" {
		t.Errorf("hotbarClusters = %v, want [dev prod]", last.HotbarClusters)
	}
}

// A settings file with nothing in it leaves the window as a first run does.
func TestEmptySettingsLeaveTheDefaults(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	s.useSettings(store.Config{})
	if s.prometheus != "" {
		t.Errorf("prometheus %q, want none", s.prometheus)
	}
	if len(s.hotbar) != 2 || s.hotbar[0] != "prod" || s.hotbar[1] != "dev" {
		t.Errorf("hotbar = %v, want [prod dev]", s.hotbar)
	}
	s.persist()
	if len(*kept) != 1 {
		t.Fatalf("kept %d snapshots, want one", len(*kept))
	}
}

// Unknown or duplicate cluster names in hotbarClusters and empty column lists
// are dropped when settings are loaded.
func TestJunkInTheSettingsIsDropped(t *testing.T) {
	s := settingsState(t)
	s.useSettings(store.Config{
		HotbarClusters: []string{"gone-cluster", "dev", "dev"},
		HiddenColumns:  map[string][]string{"Pods": {}},
	})
	if len(s.hotbar) != 1 || s.hotbar[0] != "dev" {
		t.Errorf("hotbar = %v, want [dev]", s.hotbar)
	}
	if s.hiddenFor(kube.KindPods)[model.KeyNode] {
		t.Error("a column is hidden that the file did not hide")
	}
}

// A window that never got a store keeps its settings in memory and goes on
// working: every test builds one.
func TestAWindowWithoutAStoreKeepsWorking(t *testing.T) {
	s := settingsState(t)
	s.nsValue = "zadig"
	s.watchNamespace(true)
	s.unpinCluster("dev")
	s.toggleColumn(model.KeyNode)
	s.persist()
	if len(s.hotbar) != 1 || s.hotbar[0] != "prod" {
		t.Errorf("hotbar = %v, want [prod]", s.hotbar)
	}
	if !s.hiddenFor(kube.KindPods)[model.KeyNode] {
		t.Error("the column is not hidden in memory")
	}
}

// configDir points the store at a directory of the test's own, so the run reads
// and writes the file it would on the machine, without touching the real one.
func configDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// os.UserConfigDir reads these on the platforms the project ships for;
	// TestMain points KUBELENS_CONFIG elsewhere, which this test does not want.
	t.Setenv("KUBELENS_CONFIG", "")
	t.Setenv("AppData", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	return dir
}

// Two runs of the window, through the file on disk: what the first one changed,
// the second one opens with.
func TestTheWindowRemembersThroughItsFile(t *testing.T) {
	configDir(t)
	first := settingsState(t)
	first.loadSettings()
	first.nsValue = "zadig"
	first.watchNamespace(true)
	first.toggleColumn(model.KeyNode)
	first.Close()

	path, err := store.Path()
	if err != nil {
		t.Fatalf("store.Path: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the window wrote no settings at %s: %v", path, err)
	}
	for _, want := range []string{`"lastContext": "prod"`, `"prod": "zadig"`, `"node"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("settings at %s lack %s:\n%s", path, want, data)
		}
	}

	second := settingsState(t)
	second.loadSettings()
	defer second.Close()
	if second.nsValue != "zadig" {
		t.Errorf("namespace filter %q after the restart, want zadig", second.nsValue)
	}
	if !second.hiddenFor(kube.KindPods)[model.KeyNode] {
		t.Error("the Node column is shown again after the restart")
	}
	if len(second.hotbar) != 2 || second.hotbar[0] != "prod" || second.hotbar[1] != "dev" {
		t.Errorf("hotbar = %v after the restart, want [prod dev]", second.hotbar)
	}
}

func TestLanguagePersistsAcrossRestartAndResetsToEnglish(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)

	s := settingsState(t)
	s.loadSettings()
	if s.currentLang() != langEN {
		t.Fatalf("initial lang = %q, want %q", s.currentLang(), langEN)
	}
	s.setLanguage(langZH)
	s.Close()

	reloaded := settingsState(t)
	reloaded.loadSettings()
	if reloaded.currentLang() != langZH {
		reloaded.Close()
		t.Fatalf("reloaded lang = %q, want %q", reloaded.currentLang(), langZH)
	}

	reloaded.setLanguage(langTW)
	reloaded.Close()

	third := settingsState(t)
	third.loadSettings()
	defer third.Close()
	if third.currentLang() != langTW {
		t.Fatalf("third lang = %q, want %q", third.currentLang(), langTW)
	}

	third.resetSettings()
	if third.currentLang() != langEN {
		t.Fatalf("after resetSettings lang = %q, want %q", third.currentLang(), langEN)
	}
}

func TestSidebarCollapsePersistsAcrossRestartAndResets(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)

	s := settingsState(t)
	s.loadSettings()
	if s.sidebarCollapsed {
		t.Fatal("initial sidebarCollapsed = true, want false")
	}
	s.toggleSidebar()
	s.Close()

	reloaded := settingsState(t)
	reloaded.loadSettings()
	defer reloaded.Close()
	if !reloaded.sidebarCollapsed {
		t.Fatal("reloaded sidebarCollapsed = false, want true")
	}

	reloaded.resetSettings()
	if reloaded.sidebarCollapsed {
		t.Fatal("after resetSettings sidebarCollapsed = true, want false")
	}
}
