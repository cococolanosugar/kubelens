// Package store keeps what the window remembers between runs: the context and
// namespace it was left on, the hotbar, the columns each kind hides and the
// Prometheus its metrics read.
//
// It is a small JSON file rather than a database: the window has no records to
// query, and a JSON file costs neither a driver in the binary nor a dependency
// on cgo, which a native build would carry for SQLite alone. Writes happen on a
// goroutine of their own, atomically, so a window that is closed mid-write still
// leaves a readable file.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Version is the shape of the file this build writes. A file of another version
// is read for the parts it has, then rewritten to this one.
const Version = 1

// Pin is one hotbar shortcut: a kind in a namespace, empty for every namespace.
type Pin struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
}

// Config is what the window keeps between runs.
type Config struct {
	Version int `json:"version"`
	// LastContext is the context the window was looking at.
	LastContext string `json:"lastContext,omitempty"`
	// Namespaces maps a context to the namespace filter it was left on. A
	// context missing here was left on every namespace.
	Namespaces map[string]string `json:"namespaces,omitempty"`
	// Pins maps a context to its legacy resource hotbar, kept for backwards JSON compatibility.
	Pins map[string][]Pin `json:"pins,omitempty"`
	// HotbarClusters lists context names pinned to the left Cluster Hotbar rail, in display order.
	HotbarClusters []string `json:"hotbarClusters,omitempty"`
	// Hotbars stores named Hotbar profiles (e.g. Prod, Dev) so users can switch groups.
	Hotbars      []HotbarProfile `json:"hotbars,omitempty"`
	ActiveHotbar string          `json:"activeHotbar,omitempty"`
	// HiddenColumns maps a kind to the keys of the columns it hides, sorted.
	HiddenColumns map[string][]string `json:"hiddenColumns,omitempty"`
	// PrometheusURL is where the metrics read from, empty for none.
	PrometheusURL string `json:"prometheusUrl,omitempty"`
	// MetricsWindow is how far back the metric charts reach, as "15m", "1h",
	// "6h" or "24h"; empty is the default quarter hour.
	MetricsWindow string `json:"metricsWindow,omitempty"`
	// HelmBin is where helm is, when it is not the one on PATH: the window is
	// started from the desktop, where a toolchain manager's shims may be
	// missing.
	HelmBin string `json:"helmBin,omitempty"`
	// Onboarded says the window was opened before, and its first run's welcome
	// page was answered: a file without it is a first run.
	Onboarded bool `json:"onboarded,omitempty"`
	// Theme is the appearance the window draws in: "paper", "graphite",
	// "slate" or "midnight"; empty is paper, the light preset.
	Theme string `json:"theme,omitempty"`
	// DarkTheme is the dark preset used when FollowSystem matches a dark
	// desktop: "graphite", "slate" or "midnight".
	DarkTheme string `json:"darkTheme,omitempty"`
	// FollowSystem picks the dark or the light preset from the system's
	// appearance while it is true. A file without it follows the system.
	FollowSystem *bool `json:"followSystem,omitempty"`
	// Language is the UI language ("en", "zh-CN", "zh-TW"); empty defaults to English.
	Language string `json:"language,omitempty"`
	// SidebarCollapsed remembers whether the resource catalog sidebar is collapsed.
	SidebarCollapsed bool `json:"sidebarCollapsed,omitempty"`
	// Kubeconfigs are the kubeconfig files the window reads, in the order it
	// reads them, as kubectl reads KUBECONFIG: empty means the default of the
	// machine.
	Kubeconfigs []string `json:"kubeconfigs,omitempty"`
	// KubeconfigDirs lists directories scanned for kubeconfig files.
	KubeconfigDirs []string `json:"kubeconfigDirs,omitempty"`
	// RecentCommands are the palette commands run lately, newest first, as the
	// palette names them. A palette that opens on where a person goes all day
	// asks for less typing. It is bounded by the window, not by this file.
	RecentCommands []string `json:"recentCommands,omitempty"`
	// Split says the window shows two panes side by side, and SplitPct the
	// share of the room the first one takes, in percent.
	Split    bool    `json:"split,omitempty"`
	SplitPct float32 `json:"splitPct,omitempty"`
	// Panes is what each pane was left showing, left first: the kind and the
	// namespace filter. A window left split opens on them again.
	Panes []Pane `json:"panes,omitempty"`
	// ExpandedGroups are the catalog's headings a person opened, by name. A
	// heading it does not name starts folded: the catalog is long, and a
	// window that showed every kind of every group spent the sidebar on it.
	ExpandedGroups []string `json:"expandedGroups,omitempty"`
	// PortForwards stores saved port-forward rules per cluster context so
	// users can restart common forwards in one click from Network -> Port Forwarding.
	PortForwards []SavedForward `json:"portForwards,omitempty"`
	// ClusterPrefs stores per-context overrides such as alias, Prometheus URL,
	// default namespace, accessible namespace allowlist, and transport options.
	ClusterPrefs map[string]ClusterPrefs `json:"clusterPrefs,omitempty"`
}

// HotbarProfile represents a named group of pinned clusters on the Hotbar.
type HotbarProfile struct {
	Name     string   `json:"name"`
	Clusters []string `json:"clusters,omitempty"`
}

// ClusterPrefs holds non-sensitive per-cluster preferences keyed by context name.
type ClusterPrefs struct {
	Alias                string   `json:"alias,omitempty"`
	Color                string   `json:"color,omitempty"`
	Icon                 string   `json:"icon,omitempty"`
	PrometheusURL        string   `json:"prometheusUrl,omitempty"`
	DefaultNamespace     string   `json:"defaultNamespace,omitempty"`
	AccessibleNamespaces []string `json:"accessibleNamespaces,omitempty"`
	InsecureSkipTLS      bool     `json:"insecureSkipTls,omitempty"`
	ProxyURL             string   `json:"proxyUrl,omitempty"`
	LocalShell           string   `json:"localShell,omitempty"`
}

// SavedForward describes a persisted port-forwarding rule.
type SavedForward struct {
	Context   string `json:"context"`
	Namespace string `json:"namespace"`
	Target    string `json:"target"` // pod name or "svc/<service>"
	Remote    string `json:"remote"`
	Local     int    `json:"local,omitempty"`
}

// Pane is what one pane of a split window shows: a kind, empty for none yet,
// and the namespace filter it was left on, empty for every namespace.
type Pane struct {
	Kind      string `json:"kind,omitempty"`
	Namespace string `json:"namespace,omitempty"`
}

// Path is where the window keeps its settings: %APPDATA%\Kubelens\config.json on
// Windows, $XDG_CONFIG_HOME/kubelens/config.json elsewhere. KUBELENS_CONFIG
// names another file, which a test points at a directory of its own so a test
// run cannot change what the person at this machine uses.
func Path() (string, error) {
	if path := os.Getenv("KUBELENS_CONFIG"); path != "" {
		return path, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Kubelens", "config.json"), nil
}

// Load reads the settings at path. A file that is missing is a window that never
// ran here, which is not an error. A file that is not JSON is moved aside as
// path.corrupt-<unix>, so a window that starts on defaults does not overwrite
// what a person may want back.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return Config{Version: Version}, nil
		}
		return Config{Version: Version}, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		aside := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
		if moveErr := os.Rename(path, aside); moveErr != nil {
			aside = path
		}
		return Config{Version: Version}, fmt.Errorf("settings at %s are not JSON, kept as %s: %w", path, aside, err)
	}
	if c.Version == 0 {
		c.Version = Version
	}
	return c, nil
}

// Store writes the settings in the background: the window hands it a snapshot
// and goes on drawing. A burst of changes collapses to the newest snapshot, and
// nothing the window does waits for the disk.
type Store struct {
	path string

	mu     sync.Mutex
	ch     chan Config
	closed bool
	err    error

	done chan struct{}
}

// Open reads the settings at path and returns them with the store that keeps
// them. The settings come back even when the file was unreadable, which the
// error explains and the window ignores past showing it. Close stops the store,
// writing the last snapshot first.
func Open(path string) (Config, *Store, error) {
	cfg, err := Load(path)
	s := &Store{path: path, ch: make(chan Config, 1), done: make(chan struct{})}
	go s.run()
	return cfg, s, err
}

// Save hands the store a snapshot to write. It never blocks: when the store is
// still writing the last one, the newer snapshot replaces it, because the newest
// state of the window is the only one worth keeping.
func (s *Store) Save(c Config) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	select {
	case s.ch <- c:
	default:
		select {
		case <-s.ch:
		default:
		}
		select {
		case s.ch <- c:
		default:
		}
	}
}

// Close stops the store after writing what is queued, and reports the last write
// that failed, if any.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.ch)
	s.mu.Unlock()
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Err is the last write that failed, for a window that wants to say so.
func (s *Store) Err() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// run writes the snapshots it is handed, one at a time, until Close.
func (s *Store) run() {
	defer close(s.done)
	for c := range s.ch {
		if err := write(s.path, c); err != nil {
			s.mu.Lock()
			s.err = err
			s.mu.Unlock()
		}
	}
}

// write writes c to path atomically: a reader sees the file as it was before or
// as it is now, never half of either.
func write(path string, c Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	c.Version = Version
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, "config-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	// Windows refuses to replace a file another process has open, which a
	// virus scanner or a backup tool may have for a moment: try again before
	// calling it a failure.
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		if renameErr = os.Rename(name, path); renameErr == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	os.Remove(name)
	return renameErr
}
