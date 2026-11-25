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

// The window a person runs twice finds its hotbar, its hidden columns and its
// namespace where it left them.
func TestHotbarColumnsAndNamespaceSurviveARestart(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	s.nsValue = "kube-system"
	s.watchNamespace(true)
	s.pinCurrent()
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
	if pins := last.Pins["prod"]; len(pins) != 2 || pins[1] != (store.Pin{Kind: kube.KindPods, Namespace: "kube-system"}) {
		t.Errorf("pins = %+v, want the default and the pinned namespace", pins)
	}
	if keys := last.HiddenColumns[kube.KindPods]; len(keys) != 1 || keys[0] != model.KeyNode {
		t.Errorf("hidden columns = %v, want [node]", keys)
	}

	// The next run reads that file.
	next := settingsState(t)
	next.useSettings(last)
	if got, want := len(next.currentPins()), 2; got != want {
		t.Errorf("%d pins after the restart, want %d", got, want)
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

// The hotbar of every context is kept, not only the one shown: switching back
// and forth must not lose the pins of the cluster left behind.
func TestTheHotbarOfAnotherContextIsKept(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	s.useSettings(store.Config{Pins: map[string][]store.Pin{
		"dev": {{Kind: kube.KindDeployments, Namespace: "zadig"}},
	}})
	s.toggleColumn(model.KeyNode)
	if len(*kept) == 0 {
		t.Fatal("the window kept nothing")
	}
	last := (*kept)[len(*kept)-1]
	dev := last.Pins["dev"]
	if len(dev) != 1 || dev[0] != (store.Pin{Kind: kube.KindDeployments, Namespace: "zadig"}) {
		t.Errorf("dev's pins = %+v, want the one the file had", dev)
	}
	if len(last.Pins["prod"]) == 0 {
		t.Error("prod has no pins, want the default one")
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
	if pins := s.currentPins(); len(pins) != 1 || pins[0].Kind != kube.KindPods {
		t.Errorf("pins = %+v, want the default one", pins)
	}
	s.persist()
	if len(*kept) != 1 {
		t.Fatalf("kept %d snapshots, want one", len(*kept))
	}
}

// A half-written file, or one a person edited, cannot leave a pin with no kind
// or a column list with no columns: they are dropped as it is read.
func TestJunkInTheSettingsIsDropped(t *testing.T) {
	s := settingsState(t)
	s.useSettings(store.Config{
		Pins:          map[string][]store.Pin{"prod": {{Namespace: "zadig"}, {Kind: kube.KindPods}}},
		HiddenColumns: map[string][]string{"Pods": {}},
	})
	pins := s.currentPins()
	if len(pins) != 1 || pins[0].Kind != kube.KindPods {
		t.Errorf("pins = %+v, want the one with a kind", pins)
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
	s.pinCurrent()
	s.toggleColumn(model.KeyNode)
	s.persist()
	if got := len(s.currentPins()); got != 2 {
		t.Errorf("%d pins, want 2", got)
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
	if pins := second.currentPins(); len(pins) != 1 || pins[0].Kind != kube.KindPods {
		t.Errorf("pins = %+v after the restart, want the default one", pins)
	}
}
