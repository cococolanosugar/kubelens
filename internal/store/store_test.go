package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tempPath is a settings file in a directory of the test's own: the real
// %APPDATA% is never touched.
func tempPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "Kubelens", "config.json")
}

// read loads the file and fails the test when it is unreadable.
func read(t *testing.T, path string) Config {
	t.Helper()
	c, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q): %v", path, err)
	}
	return c
}

// readWhileWriting loads the file while another goroutine replaces it. Windows
// refuses to open a file that is being replaced at that instant, which a reader
// of the settings only ever does at startup; the test waits that moment out.
func readWhileWriting(t *testing.T, path string) Config {
	t.Helper()
	var err error
	for attempt := 0; attempt < 20; attempt++ {
		var c Config
		if c, err = Load(path); err == nil {
			return c
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("Load(%q): %v", path, err)
	return Config{}
}

func TestLoadOfAWindowThatNeverRan(t *testing.T) {
	path := tempPath(t)
	c, err := Load(path)
	if err != nil {
		t.Fatalf("Load of a missing file: %v", err)
	}
	if c.Version != Version || c.LastContext != "" || len(c.Pins) != 0 {
		t.Errorf("Load of a missing file = %+v, want the defaults", c)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Load created %s: %v", path, err)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := tempPath(t)
	_, st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	want := Config{
		LastContext:    "docker-desktop",
		Namespaces:     map[string]string{"docker-desktop": "zadig"},
		HotbarClusters: []string{"docker-desktop", "prod-us-east"},
		Pins: map[string][]Pin{
			"docker-desktop": {{Kind: "Pods"}, {Kind: "Deployments", Namespace: "zadig"}},
		},
		HiddenColumns:    map[string][]string{"Pods": {"node", "restarts"}},
		PrometheusURL:    "http://127.0.0.1:9090",
		Language:         "zh-CN",
		SidebarCollapsed: true,
		PortForwards: []SavedForward{
			{Context: "docker-desktop", Namespace: "default", Target: "svc/api", Remote: "8080", Local: 18080},
		},
	}
	st.Save(want)
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got := read(t, path)
	if got.Version != Version {
		t.Errorf("version = %d, want %d", got.Version, Version)
	}
	if got.LastContext != want.LastContext || got.PrometheusURL != want.PrometheusURL {
		t.Errorf("scalars = %q, %q, want %q, %q", got.LastContext, got.PrometheusURL, want.LastContext, want.PrometheusURL)
	}
	if got.Namespaces["docker-desktop"] != "zadig" {
		t.Errorf("namespace = %q, want zadig", got.Namespaces["docker-desktop"])
	}
	pins := got.Pins["docker-desktop"]
	if len(pins) != 2 || pins[0] != (Pin{Kind: "Pods"}) || pins[1] != (Pin{Kind: "Deployments", Namespace: "zadig"}) {
		t.Errorf("pins = %+v, want the two the window saved", pins)
	}
	if len(got.HotbarClusters) != 2 || got.HotbarClusters[0] != "docker-desktop" || got.HotbarClusters[1] != "prod-us-east" {
		t.Errorf("hotbarClusters = %v, want [docker-desktop prod-us-east]", got.HotbarClusters)
	}
	if keys := got.HiddenColumns["Pods"]; len(keys) != 2 || keys[0] != "node" || keys[1] != "restarts" {
		t.Errorf("hidden columns = %v, want [node restarts]", keys)
	}
	if got.Language != "zh-CN" {
		t.Errorf("language = %q, want zh-CN", got.Language)
	}
	if !got.SidebarCollapsed {
		t.Error("sidebarCollapsed = false, want true")
	}
	if len(got.PortForwards) != 1 || got.PortForwards[0].Target != "svc/api" || got.PortForwards[0].Local != 18080 {
		t.Errorf("portForwards = %+v, want saved svc/api forward", got.PortForwards)
	}
}

// The file is written whole: a reader that runs while the store writes finds
// either the old settings or the new ones.
func TestWriteIsAtomic(t *testing.T) {
	path := tempPath(t)
	if err := write(path, Config{LastContext: "one"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 50; i++ {
			_ = write(path, Config{LastContext: "two", PrometheusURL: strings.Repeat("x", 1000)})
		}
	}()
	for i := 0; i < 200; i++ {
		c := readWhileWriting(t, path)
		if c.LastContext != "one" && c.LastContext != "two" {
			t.Fatalf("read %q, want one of the two settings written", c.LastContext)
		}
	}
	<-done
}

func TestCorruptFileIsKeptAside(t *testing.T) {
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err == nil {
		t.Fatal("Load of a corrupt file reported no error")
	}
	if c.Version != Version {
		t.Errorf("version = %d, want the defaults", c.Version)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("the corrupt file is still at %s: %v", path, statErr)
	}
	aside, globErr := filepath.Glob(path + ".corrupt-*")
	if globErr != nil || len(aside) != 1 {
		t.Fatalf("copies kept aside = %v (%v), want one", aside, globErr)
	}
	kept, readErr := os.ReadFile(aside[0])
	if readErr != nil || string(kept) != "{not json" {
		t.Errorf("the copy kept = %q (%v), want the file as it was", kept, readErr)
	}
	// A window that starts on defaults writes a fresh file over the one that
	// could not be read.
	_, st, _ := Open(path)
	st.Save(Config{LastContext: "dev"})
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := read(t, path); got.LastContext != "dev" {
		t.Errorf("last context = %q, want dev", got.LastContext)
	}
}

// A settings file that cannot be written costs the window its memory of the
// last run, not its start: Save never blocks or panics, and Close reports why.
func TestUnwritableFileDoesNotStopTheWindow(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(blocker, "Kubelens", "config.json")
	c, st, err := Open(path)
	if err != nil {
		t.Fatalf("Open of an unwritable path: %v", err)
	}
	if c.Version != Version {
		t.Errorf("Open returned %+v, want the defaults", c)
	}
	st.Save(Config{LastContext: "dev"})
	if err := st.Close(); err == nil {
		t.Error("Close reported no error for a file it could not write")
	}
}

// The window changes several settings in a row; the file ends up with the last
// one, not with whichever write finished first.
func TestBurstOfSavesKeepsTheNewest(t *testing.T) {
	path := tempPath(t)
	_, st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for i := 0; i < 500; i++ {
		st.Save(Config{LastContext: "ctx", Namespaces: map[string]string{"ctx": string(rune('a' + i%26))}})
	}
	want := Config{LastContext: "last", Namespaces: map[string]string{"last": "zadig"}}
	st.Save(want)
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got := read(t, path)
	if got.LastContext != "last" || got.Namespaces["last"] != "zadig" {
		t.Errorf("settings = %+v, want the last snapshot", got)
	}
}

// Saving after Close is a no-op rather than a send on a closed channel: the
// window may hand a snapshot while it shuts down.
func TestSaveAfterCloseIsIgnored(t *testing.T) {
	path := tempPath(t)
	_, st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	st.Save(Config{LastContext: "dev"})
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st.Save(Config{LastContext: "gone"})
	if got := read(t, path); got.LastContext != "dev" {
		t.Errorf("last context = %q, want dev", got.LastContext)
	}
}

func TestPathIsInTheUsersConfigDirectory(t *testing.T) {
	path, err := Path()
	if err != nil {
		t.Skipf("no user config directory here: %v", err)
	}
	if filepath.Base(path) != "config.json" || !strings.Contains(strings.ToLower(filepath.ToSlash(path)), "kubelens") {
		t.Errorf("Path() = %q, want .../Kubelens/config.json", path)
	}
}

// The file says what it is, so a person can read it and a later version can
// migrate it.
func TestFileIsIndentedJSONWithAVersion(t *testing.T) {
	path := tempPath(t)
	if err := write(path, Config{}); err != nil {
		t.Fatalf("write: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("the file is not JSON: %v", err)
	}
	if raw["version"] != float64(Version) {
		t.Errorf("version in the file = %v, want %d", raw["version"], Version)
	}
	if !strings.Contains(string(data), "\n  \"version\"") {
		t.Errorf("the file is not indented:\n%s", data)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Error("the file does not end with a newline")
	}
}

// A file of an older version, which has no number, reads as this one.
func TestFileWithoutAVersionReadsAsThisOne(t *testing.T) {
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"lastContext":"dev"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := read(t, path)
	if c.LastContext != "dev" || c.Version != Version {
		t.Errorf("settings = %+v, want dev at version %d", c, Version)
	}
}

// The store's writer is the only goroutine touching the file; a burst from many
// callers must not lose the last snapshot or race the file.
func TestConcurrentSaves(t *testing.T) {
	path := tempPath(t)
	_, st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func(i int) {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 50; j++ {
				st.Save(Config{LastContext: "ctx", Namespaces: map[string]string{"ctx": "ns"}})
			}
		}(i)
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	st.Save(Config{LastContext: "final"})
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got := read(t, path)
	if got.LastContext != "final" {
		t.Errorf("last context = %q, want final", got.LastContext)
	}
	// No temporary file is left behind.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "config.json" {
			t.Errorf("left %s behind", entry.Name())
		}
	}
}

// A test, or a person keeping one profile apart, can point the settings
// elsewhere; nothing else about the file changes.
func TestConfigPathCanBePointedElsewhere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "elsewhere", "config.json")
	t.Setenv("KUBELENS_CONFIG", path)
	got, err := Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if got != path {
		t.Errorf("Path() = %q, want %q", got, path)
	}
	t.Setenv("KUBELENS_CONFIG", "")
	got, err = Path()
	if err != nil {
		t.Fatalf("Path without the variable: %v", err)
	}
	if got == path {
		t.Error("Path still answers with the variable's file after it was cleared")
	}
}

func TestClusterPrefsRoundTrip(t *testing.T) {
	path := tempPath(t)
	_, st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	want := Config{
		ClusterPrefs: map[string]ClusterPrefs{
			"prod": {
				Alias:                "Prod East",
				PrometheusURL:        "https://prom.prod.internal",
				DefaultNamespace:     "payments",
				AccessibleNamespaces: []string{"payments", "shared"},
				InsecureSkipTLS:      true,
				ProxyURL:             "http://127.0.0.1:8888",
			},
		},
	}
	st.Save(want)
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got := read(t, path)
	p := got.ClusterPrefs["prod"]
	if p.Alias != "Prod East" || p.PrometheusURL != "https://prom.prod.internal" ||
		p.DefaultNamespace != "payments" || len(p.AccessibleNamespaces) != 2 ||
		!p.InsecureSkipTLS || p.ProxyURL != "http://127.0.0.1:8888" {
		t.Fatalf("ClusterPrefs round-trip mismatch: %+v", p)
	}
}
