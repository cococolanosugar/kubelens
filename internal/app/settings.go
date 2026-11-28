package app

import (
	"maps"
	"os"
	"sort"
	"strings"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
	"github.com/xushc/kubelens/internal/store"
)

// useSettings takes what the window kept from its last run: the context it was
// looking at, the namespace that context was left on, the hotbar, the columns
// each kind hides and the Prometheus its metrics read.
//
// Nothing here may fail: a settings file that is old, partial or gone is a
// window that starts with less memory than it had, not one that cannot open.
func (s *State) useSettings(cfg store.Config) {
	// The appearance first: every page below is drawn in the theme it picks.
	s.themeChoice = themeNamed(cfg.Theme)
	s.darkChoice = darkThemeNamed(cfg.DarkTheme, s.themeChoice)
	if cfg.FollowSystem != nil {
		s.followSystem = *cfg.FollowSystem
	}
	s.lang = languageNamed(cfg.Language)
	s.sidebarCollapsed = cfg.SidebarCollapsed
	if len(cfg.PortForwards) > 0 {
		s.savedForwards = append([]store.SavedForward(nil), cfg.PortForwards...)
	}
	if len(cfg.ClusterPrefs) > 0 {
		s.clusterPrefs = make(map[string]store.ClusterPrefs, len(cfg.ClusterPrefs))
		for k, v := range cfg.ClusterPrefs {
			cp := v
			cp.AccessibleNamespaces = append([]string(nil), v.AccessibleNamespaces...)
			s.clusterPrefs[k] = cp
		}
	}
	// The kubeconfig files come first: every context below is read from them.
	// A list the window kept makes it read what it read last run, rather than
	// whatever the environment named.
	if len(cfg.Kubeconfigs) > 0 || len(cfg.KubeconfigDirs) > 0 {
		s.kubeconfigs = append([]string(nil), cfg.Kubeconfigs...)
		s.kubeDirs = append([]string(nil), cfg.KubeconfigDirs...)
		effective, probs := s.effectiveKubeconfigPaths()
		kube.UseKubeconfigs(effective)
		s.kubeProblems = probs
		if s.loader != nil {
			s.reload(s.loader)
		}
	}
	if len(cfg.Hotbars) > 0 {
		s.hotbarProfiles = make([]store.HotbarProfile, 0, len(cfg.Hotbars))
		for _, hp := range cfg.Hotbars {
			s.hotbarProfiles = append(s.hotbarProfiles, store.HotbarProfile{
				Name:     hp.Name,
				Clusters: append([]string(nil), hp.Clusters...),
			})
		}
		s.activeHotbar = cfg.ActiveHotbar
	}
	if len(cfg.HotbarClusters) > 0 {
		s.hotbar = append([]string(nil), cfg.HotbarClusters...)
	}
	s.syncHotbarProfileOnLoad()
	if len(cfg.HiddenColumns) > 0 {
		hidden := make(map[string]map[string]bool, len(cfg.HiddenColumns))
		for kind, keys := range cfg.HiddenColumns {
			set := make(map[string]bool, len(keys))
			for _, key := range keys {
				set[key] = true
			}
			if len(set) > 0 {
				hidden[kind] = set
			}
		}
		if len(hidden) > 0 {
			s.hidden = hidden
			s.hiddenGen++
		}
	}
	if len(cfg.Namespaces) > 0 {
		s.savedNS = maps.Clone(cfg.Namespaces)
	}
	s.prometheus = cfg.PrometheusURL
	// The environment wins over the file, so a shell can point one run at a
	// Prometheus without editing what the window keeps.
	if fromEnv := os.Getenv("KUBELENS_PROMETHEUS"); fromEnv != "" {
		s.prometheus = fromEnv
	}
	s.prom = metrics.New(s.prometheus)
	// The window the metric charts cover: a file written by a version that
	// offered another set of windows falls back to the quarter hour.
	s.metricsWindowIdx = windowIndexOf(cfg.MetricsWindow)
	// The helm the window runs: the one in Settings, or the one it finds.
	s.helmPath = cfg.HelmBin
	// A file the window wrote before was a window someone already answered the
	// welcome page of; one without the mark is a first run, which shows it.
	s.onboarded = cfg.Onboarded
	if len(cfg.RecentCommands) > 0 {
		// A file from a version that remembered more keeps the newest few: the
		// list is an opening for the palette, not a history of the window.
		recent := append([]string{}, cfg.RecentCommands...)
		if len(recent) > recentCommandsMax {
			recent = recent[:recentCommandsMax]
		}
		s.recentCommands = recent
	}
	s.onboarding = !cfg.Onboarded
	if s.onboarding {
		// The page starts on the context the window would open anyway.
		s.onboardCtx = s.active
	}
	// Reopen the context the window was left on, when the kubeconfig still
	// has it: a context that is gone is the kubeconfig's business, not the
	// settings'.
	if cfg.LastContext != "" && cfg.LastContext != s.active {
		for _, ctx := range s.contexts {
			if ctx.Name == cfg.LastContext {
				s.active = ctx.Name
				s.syncContextIndex()
				break
			}
		}
	}
	// Ensure the leftmost Cluster Hotbar holds valid clusters from kubeconfig.
	s.ensureHotbar()
	// The namespace the window was left on, in the tab it opens with. A
	// namespace the cluster no longer has is dropped when it lists.
	if ns := s.savedNS[s.active]; ns != "" {
		s.nsValue, s.nsApplied = ns, ns
	} else if defNS := strings.TrimSpace(s.clusterPref(s.active).DefaultNamespace); defNS != "" {
		s.nsValue, s.nsApplied = defNS, defNS
	}
	s.syncPrometheusClient()
	// The split the window was left with: each pane opens on the kind and
	// namespace it showed, or the second one on the window's kind when the
	// file does not say.
	if cfg.SplitPct > 0 {
		s.splitPct, s.lastSplitPct = cfg.SplitPct, cfg.SplitPct
	}
	if cfg.Split {
		s.restoredPanes = cfg.Panes
		s.split = true
		s.restoreSplit()
	}
	// The catalog's headings the window was left open on; the rest start
	// folded.
	s.expanded = make(map[string]bool, len(cfg.ExpandedGroups))
	for _, name := range cfg.ExpandedGroups {
		s.expanded[name] = true
	}
}

// settings is what the window hands the store after a change worth keeping.
func (s *State) settings() store.Config {
	cfg := store.Config{
		Version:          store.Version,
		LastContext:      s.active,
		PrometheusURL:    s.prometheus,
		MetricsWindow:    windowAt(s.metricsWindowIdx).label,
		HelmBin:          s.helmPath,
		Onboarded:        s.onboarded,
		Kubeconfigs:      append([]string(nil), s.kubeconfigs...),
		KubeconfigDirs:   append([]string(nil), s.kubeDirs...),
		RecentCommands:   append([]string(nil), s.recentCommands...),
		Split:            s.split,
		SplitPct:         s.splitPct,
		Theme:            string(s.themeChoice),
		DarkTheme:        string(s.darkChoice),
		FollowSystem:     &s.followSystem,
		SidebarCollapsed: s.sidebarCollapsed,
	}
	if s.lang != "" && s.lang != langEN {
		cfg.Language = string(s.lang)
	}
	if len(s.expanded) > 0 {
		names := make([]string, 0, len(s.expanded))
		for name, open := range s.expanded {
			if open {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		cfg.ExpandedGroups = names
	}
	if len(s.hotbar) > 0 {
		cfg.HotbarClusters = append([]string(nil), s.hotbar...)
	}
	s.syncActiveHotbarToProfiles()
	if len(s.hotbarProfiles) > 0 {
		cfg.Hotbars = make([]store.HotbarProfile, 0, len(s.hotbarProfiles))
		for _, hp := range s.hotbarProfiles {
			cfg.Hotbars = append(cfg.Hotbars, store.HotbarProfile{
				Name:     hp.Name,
				Clusters: append([]string(nil), hp.Clusters...),
			})
		}
		cfg.ActiveHotbar = s.activeHotbar
	}
	if len(s.savedForwards) > 0 {
		cfg.PortForwards = append([]store.SavedForward(nil), s.savedForwards...)
	}
	if len(s.clusterPrefs) > 0 {
		cfg.ClusterPrefs = make(map[string]store.ClusterPrefs, len(s.clusterPrefs))
		for k, v := range s.clusterPrefs {
			cp := v
			cp.AccessibleNamespaces = append([]string(nil), v.AccessibleNamespaces...)
			cfg.ClusterPrefs[k] = cp
		}
	}
	if len(s.savedNS) > 0 {
		cfg.Namespaces = maps.Clone(s.savedNS)
	}
	if s.split {
		// What each pane shows, left first: the window opens split on the same
		// two kinds in the same two namespaces.
		panes := make([]store.Pane, 0, 2)
		for i := 0; i < 2; i++ {
			views, idx := s.views, s.tabIdx
			if i != s.paneActive {
				views, idx = s.panes[i].views, s.panes[i].tabIdx
			}
			if idx < 0 || idx >= len(views) || views[idx].kind == "" {
				break
			}
			panes = append(panes, store.Pane{
				Kind:      views[idx].kind,
				Namespace: watchedNamespace(views[idx].nsValue),
			})
		}
		if len(panes) == 2 {
			cfg.Panes = panes
		}
	}
	if len(s.hidden) > 0 {
		hidden := make(map[string][]string, len(s.hidden))
		for kind, set := range s.hidden {
			keys := make([]string, 0, len(set))
			for key, off := range set {
				if off {
					keys = append(keys, key)
				}
			}
			if len(keys) > 0 {
				sort.Strings(keys)
				hidden[kind] = keys
			}
		}
		if len(hidden) > 0 {
			cfg.HiddenColumns = hidden
		}
	}
	return cfg
}

// persist hands the store a snapshot of what the window keeps. The store writes
// it in the background, so nothing waits for the disk; a window without one, as
// every test builds, keeps the same state in memory alone.
func (s *State) persist() {
	if s.saver != nil {
		s.saver(s.settings())
	}
}

// rememberNamespace notes the namespace the active context was left on, which
// the next run opens with.
func (s *State) rememberNamespace() {
	if s.savedNS == nil {
		s.savedNS = map[string]string{}
	}
	if s.nsValue == allNamespaces || s.nsValue == "" {
		delete(s.savedNS, s.active)
	} else {
		s.savedNS[s.active] = s.nsValue
	}
	s.persist()
}

// closeSettings writes what the window changed last and stops the writer. It
// runs as the window goes, so the last change of a session is not lost.
func (s *State) closeSettings() {
	s.persist()
	if s.storer != nil {
		s.storer.Close()
		s.storer = nil
		s.saver = nil
	}
}

// settingsPathHint names the settings file in a message, so a person can find
// the one line that points the metrics page at a Prometheus.
func settingsPathHint() string {
	path, err := store.Path()
	if err != nil || path == "" {
		return "the settings file"
	}
	return path
}
