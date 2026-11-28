package app

import (
	"math/rand/v2"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
	"github.com/xushc/kubelens/internal/store"
)

type clusterPrefsForm struct {
	alias                string
	color                string
	icon                 string
	prometheusURL        string
	defaultNamespace     string
	accessibleNamespaces string
	localShell           string
	proxyURL             string
	insecureSkipTLS      bool
}

// clusterBadgeColorChoices are the named Hotbar / cluster badge colors a person
// can pick. Empty means the deterministic hash tint from the context name.
var clusterBadgeColorChoices = []struct {
	val   string
	label string
}{
	{"", "Auto"},
	{"blue", "Blue"},
	{"green", "Green"},
	{"amber", "Amber"},
	{"red", "Red"},
	{"teal", "Teal"},
}

// clusterBadgeIconChoices are emoji badges for Hotbar tiles. Empty keeps the
// two-letter monogram. val is stored as-is in clusterPrefs.icon.
var clusterBadgeIconChoices = []struct {
	val   string
	label string
}{
	{"", "Letters"},
	{"☸️", "☸️"},
	{"🚀", "🚀"},
	{"⚓", "⚓"},
	{"🖥️", "🖥️"},
	{"📦", "📦"},
	{"🌐", "🌐"},
	{"💾", "💾"},
	{"🛡️", "🛡️"},
	{"📱", "📱"},
	{"📂", "📂"},
	{"⏱️", "⏱️"},
	{"⭐", "⭐"},
	{"🔥", "🔥"},
	{"🎯", "🎯"},
	{"🍀", "🍀"},
}

// legacyClusterBadgeIcons maps the previous SVG key names onto emoji so older
// configs keep a sensible badge after the switch.
var legacyClusterBadgeIcons = map[string]string{
	"clusters":    "☸️",
	"grid":        "☸️",
	"nodes":       "🖥️",
	"workloads":   "📦",
	"network":     "🌐",
	"storage":     "💾",
	"helm":        "⚓",
	"access":      "🛡️",
	"shield":      "🛡️",
	"apps":        "📱",
	"namespaces":  "📂",
	"events":      "⏱️",
	"clock":       "⏱️",
}

// clusterBadgeEmoji returns the emoji to draw for a stored icon preference.
// Empty means draw the monogram instead.
func clusterBadgeEmoji(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if emoji, ok := legacyClusterBadgeIcons[strings.ToLower(raw)]; ok {
		return emoji
	}
	for _, ch := range clusterBadgeIconChoices {
		if ch.val == raw {
			return raw
		}
	}
	// Non-ASCII values (already an emoji or similar) keep working if someone
	// edited the config by hand; old ASCII SVG keys that we do not know fall back.
	for _, r := range raw {
		if r > 127 {
			return raw
		}
	}
	return ""
}

// randomClusterBadgeColor picks one named color (never Auto).
func randomClusterBadgeColor() string {
	named := make([]string, 0, len(clusterBadgeColorChoices))
	for _, ch := range clusterBadgeColorChoices {
		if ch.val != "" {
			named = append(named, ch.val)
		}
	}
	if len(named) == 0 {
		return ""
	}
	return named[rand.IntN(len(named))]
}

// randomClusterBadgeIcon picks one emoji badge (never Letters).
func randomClusterBadgeIcon() string {
	named := make([]string, 0, len(clusterBadgeIconChoices))
	for _, ch := range clusterBadgeIconChoices {
		if ch.val != "" {
			named = append(named, ch.val)
		}
	}
	if len(named) == 0 {
		return ""
	}
	return named[rand.IntN(len(named))]
}

func clusterPrefsEmpty(p store.ClusterPrefs) bool {
	return p.Alias == "" && p.Color == "" && p.Icon == "" && p.PrometheusURL == "" &&
		p.DefaultNamespace == "" && len(p.AccessibleNamespaces) == 0 &&
		!p.InsecureSkipTLS && p.ProxyURL == "" && p.LocalShell == ""
}

func (s *State) clusterAvatarColorsFor(t *ui.Theme, name string) (ui.Color, ui.Color) {
	switch strings.ToLower(strings.TrimSpace(s.clusterPref(name).Color)) {
	case "blue", "accent":
		return tint(t.Surface, t.Accent, 0.18), t.Accent
	case "green":
		return tint(t.Surface, t.Success, 0.18), t.Success
	case "amber":
		return tint(t.Surface, t.Warning, 0.18), t.Warning
	case "red":
		return tint(t.Surface, t.Danger, 0.18), t.Danger
	case "teal":
		teal := ui.Hex("#0D9488")
		if t.Dark {
			teal = ui.Hex("#4FB3A4")
		}
		return tint(t.Surface, teal, 0.18), teal
	default:
		return clusterAvatarColors(t, name)
	}
}

func (s *State) clusterPref(ctxName string) store.ClusterPrefs {
	if s.clusterPrefs == nil || ctxName == "" {
		return store.ClusterPrefs{}
	}
	return s.clusterPrefs[ctxName]
}

func (s *State) clusterDisplayName(ctxName string) string {
	if p := s.clusterPref(ctxName); strings.TrimSpace(p.Alias) != "" {
		return strings.TrimSpace(p.Alias)
	}
	return ctxName
}

func (s *State) connectOptionsFor(ctxName string) kube.ConnectOptions {
	p := s.clusterPref(ctxName)
	return kube.ConnectOptions{
		InsecureSkipTLS: p.InsecureSkipTLS,
		ProxyURL:        strings.TrimSpace(p.ProxyURL),
	}
}

func (s *State) effectivePrometheusURL() string {
	if fromEnv := os.Getenv("KUBELENS_PROMETHEUS"); fromEnv != "" {
		return fromEnv
	}
	if p := s.clusterPref(s.active); strings.TrimSpace(p.PrometheusURL) != "" {
		return strings.TrimSpace(p.PrometheusURL)
	}
	return strings.TrimSpace(s.prometheus)
}

func (s *State) syncPrometheusClient() {
	addr := s.effectivePrometheusURL()
	if addr == "" {
		if s.promAutoLabel == "" {
			s.prom = nil
		}
		return
	}
	s.promAutoLabel = ""
	s.prom = metrics.New(addr)
}

func (s *State) effectiveLocalShell() string {
	return strings.TrimSpace(s.clusterPref(s.active).LocalShell)
}

func (s *State) mergeAccessibleNamespaces(ctxName string, discovered []string) []string {
	custom := s.clusterPref(ctxName).AccessibleNamespaces
	if len(custom) == 0 {
		return discovered
	}
	seen := make(map[string]bool, len(discovered)+len(custom))
	out := make([]string, 0, len(discovered)+len(custom))
	for _, ns := range discovered {
		ns = strings.TrimSpace(ns)
		if ns == "" || seen[ns] {
			continue
		}
		seen[ns] = true
		out = append(out, ns)
	}
	for _, ns := range custom {
		ns = strings.TrimSpace(ns)
		if ns == "" || seen[ns] {
			continue
		}
		seen[ns] = true
		out = append(out, ns)
	}
	sort.Strings(out)
	return out
}

func parseNamespaceCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	seen := map[string]bool{}
	var out []string
	for _, part := range parts {
		ns := strings.TrimSpace(part)
		if ns == "" || seen[ns] {
			continue
		}
		seen[ns] = true
		out = append(out, ns)
	}
	return out
}

func (s *State) openClusterPrefs(ctxName string) {
	if ctxName == "" {
		ctxName = s.active
	}
	if ctxName == "" {
		return
	}
	if s.modalOpen || s.editing || s.diffOpen || s.applyBusy || s.upgradeOpen || s.historyOpen {
		s.status = "finish the change this window shows first"
		return
	}
	p := s.clusterPref(ctxName)
	s.clusterPrefsTarget = ctxName
	s.clusterPrefsDraft = clusterPrefsForm{
		alias:                p.Alias,
		color:                p.Color,
		icon:                 p.Icon,
		prometheusURL:        p.PrometheusURL,
		defaultNamespace:     p.DefaultNamespace,
		accessibleNamespaces: strings.Join(p.AccessibleNamespaces, ", "),
		localShell:           p.LocalShell,
		proxyURL:             p.ProxyURL,
		insecureSkipTLS:      p.InsecureSkipTLS,
	}
	s.clusterPrefsOpen = true
}

func (s *State) closeClusterPrefs() {
	s.clusterPrefsOpen = false
	s.clusterPrefsTarget = ""
}

// putClusterPrefs writes prefs for ctxName and persists them. Empty prefs are removed.
func (s *State) putClusterPrefs(ctxName string, next store.ClusterPrefs) {
	if ctxName == "" {
		return
	}
	if s.clusterPrefs == nil {
		s.clusterPrefs = map[string]store.ClusterPrefs{}
	}
	if clusterPrefsEmpty(next) {
		delete(s.clusterPrefs, ctxName)
	} else {
		s.clusterPrefs[ctxName] = next
	}
	s.persist()
}

func (s *State) setClusterBadgeColor(ctxName, color string) {
	next := s.clusterPref(ctxName)
	next.Color = strings.TrimSpace(color)
	s.putClusterPrefs(ctxName, next)
	s.status = "badge color for " + s.clusterDisplayName(ctxName)
	s.requestFrame()
}

func (s *State) setClusterBadgeIcon(ctxName, icon string) {
	next := s.clusterPref(ctxName)
	next.Icon = strings.TrimSpace(icon)
	s.putClusterPrefs(ctxName, next)
	s.status = "badge emoji for " + s.clusterDisplayName(ctxName)
	s.requestFrame()
}

func (s *State) randomizeClusterBadgeColor(ctxName string) {
	color := randomClusterBadgeColor()
	s.setClusterBadgeColor(ctxName, color)
	s.status = "random badge color " + color + " for " + s.clusterDisplayName(ctxName)
}

func (s *State) randomizeClusterBadgeIcon(ctxName string) {
	icon := randomClusterBadgeIcon()
	s.setClusterBadgeIcon(ctxName, icon)
	s.status = "random badge emoji " + icon + " for " + s.clusterDisplayName(ctxName)
}

// clusterBadgeMark draws the Hotbar / manager avatar face: a chosen emoji, or
// the two-letter monogram when no icon is set. iconSize is kept for call-site
// compatibility and unused for emoji glyphs.
func (s *State) clusterBadgeMark(c *ui.Context, ctxName string, fg ui.Color, fontSize float32, iconSize float32) {
	if emoji := clusterBadgeEmoji(s.clusterPref(ctxName).Icon); emoji != "" {
		size := fontSize + 3
		if iconSize > 0 {
			size = iconSize * 0.9
		}
		ui.Text(c, emoji).FontSize(size).SingleLine()
		return
	}
	ui.Text(c, clusterMonogram(s.clusterDisplayName(ctxName))).FontSize(fontSize).Bold().TextColor(fg).SingleLine()
}

func (s *State) saveClusterPrefs() {
	target := s.clusterPrefsTarget
	if target == "" {
		s.closeClusterPrefs()
		return
	}
	prev := s.clusterPref(target)
	next := store.ClusterPrefs{
		Alias:                strings.TrimSpace(s.clusterPrefsDraft.alias),
		Color:                strings.TrimSpace(s.clusterPrefsDraft.color),
		Icon:                 strings.TrimSpace(s.clusterPrefsDraft.icon),
		PrometheusURL:        strings.TrimSpace(s.clusterPrefsDraft.prometheusURL),
		DefaultNamespace:     strings.TrimSpace(s.clusterPrefsDraft.defaultNamespace),
		AccessibleNamespaces: parseNamespaceCSV(s.clusterPrefsDraft.accessibleNamespaces),
		InsecureSkipTLS:      s.clusterPrefsDraft.insecureSkipTLS,
		ProxyURL:             strings.TrimSpace(s.clusterPrefsDraft.proxyURL),
		LocalShell:           strings.TrimSpace(s.clusterPrefsDraft.localShell),
	}
	if s.clusterPrefs == nil {
		s.clusterPrefs = map[string]store.ClusterPrefs{}
	}
	if clusterPrefsEmpty(next) {
		delete(s.clusterPrefs, target)
	} else {
		s.clusterPrefs[target] = next
	}
	s.persist()

	if target == s.active {
		if prev.PrometheusURL != next.PrometheusURL {
			s.forgetMetrics()
			s.cluster.asked = s.cluster.asked.Add(-24 * 60 * 60 * 1e9)
			s.promAutoLabel = ""
			s.syncPrometheusClient()
			if s.prom == nil && s.phase == phaseLive {
				s.startPromDiscovery(false)
			}
		}
		if s.phase == phaseLive && s.src != nil {
			s.nsOptions = append([]string{allNamespaces}, s.mergeAccessibleNamespaces(s.active, s.src.Namespaces())...)
			if len(next.AccessibleNamespaces) > 0 && s.nsWarning != "" {
				s.nsWarning = ""
			}
			if next.DefaultNamespace != "" && !slices.Contains(s.nsOptions, next.DefaultNamespace) {
				s.nsOptions = append(s.nsOptions, next.DefaultNamespace)
			}
		}
		if next.DefaultNamespace != "" && (s.savedNS == nil || s.savedNS[s.active] == "") {
			s.nsValue = next.DefaultNamespace
			s.watchNamespace(false)
		}
		if (prev.InsecureSkipTLS != next.InsecureSkipTLS || prev.ProxyURL != next.ProxyURL) &&
			s.phase == phaseLive && !s.disconnected {
			s.closeClusterPrefs()
			s.reconnect()
			return
		}
	}
	s.status = "saved cluster settings for " + s.clusterDisplayName(target)
	s.closeClusterPrefs()
}

func (s *State) clusterPrefsModal(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, s.tr("Cluster settings")).FontSize(16).Bold()
	ui.Text(c, s.tr("Context: ")+s.clusterPrefsTarget).FontSize(11).TextColor(t.TextMuted)
	ui.Divider(c)
	ui.Scroll(c).MaxHeight(460).Children(func() {
		ui.Column(c).Gap(10).Width(480).Children(func() {
			ui.TextInput(c, &s.clusterPrefsDraft.alias).Label(s.tr("Display alias (optional)")).
				Placeholder(s.clusterPrefsTarget).FillWidth().AutoFocus()
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, s.tr("Badge color")).FontSize(11).TextColor(t.TextMuted)
				for _, choice := range clusterBadgeColorChoices {
					ch := choice
					selected := strings.EqualFold(s.clusterPrefsDraft.color, ch.val)
					var clicked bool
					if selected {
						clicked = ui.PrimaryButton(c, s.tr(ch.label)).Clicked()
					} else {
						clicked = ui.Button(c, s.tr(ch.label)).Clicked()
					}
					if clicked {
						s.clusterPrefsDraft.color = ch.val
					}
				}
				if ui.Button(c, s.tr("Random")).Tooltip(s.tr("Pick a random badge color")).Clicked() {
					s.clusterPrefsDraft.color = randomClusterBadgeColor()
				}
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, s.tr("Badge emoji")).FontSize(11).TextColor(t.TextMuted)
				for _, choice := range clusterBadgeIconChoices {
					ch := choice
					selected := clusterBadgeEmoji(s.clusterPrefsDraft.icon) == ch.val ||
						(ch.val == "" && strings.TrimSpace(s.clusterPrefsDraft.icon) == "")
					label := ch.label
					if ch.val == "" {
						label = s.tr(ch.label)
					}
					var clicked bool
					if selected {
						clicked = ui.PrimaryButton(c, label).Clicked()
					} else {
						clicked = ui.Button(c, label).Clicked()
					}
					if clicked {
						s.clusterPrefsDraft.icon = ch.val
					}
				}
				if ui.Button(c, s.tr("Random")).Tooltip(s.tr("Pick a random badge emoji")).Clicked() {
					s.clusterPrefsDraft.icon = randomClusterBadgeIcon()
				}
			})
			ui.Text(c, s.tr("Hotbar tiles use the badge color and emoji; Letters keeps the two-letter monogram. Random picks once and keeps it until you change it.")).
				FontSize(10.5).TextColor(t.TextMuted).MaxWidth(480)
			ui.TextInput(c, &s.clusterPrefsDraft.prometheusURL).Label(s.tr("Prometheus URL override")).
				Placeholder("http://127.0.0.1:9090").FillWidth()
			ui.TextInput(c, &s.clusterPrefsDraft.defaultNamespace).Label(s.tr("Default namespace")).
				Placeholder("default").FillWidth()
			ui.TextInput(c, &s.clusterPrefsDraft.accessibleNamespaces).Label(s.tr("Accessible namespaces (comma-separated)")).
				Placeholder("team-a, team-b").FillWidth()
			ui.Text(c, s.tr("Added to the namespace dropdown when cluster-wide namespace listing is restricted by RBAC.")).
				FontSize(10.5).TextColor(t.TextMuted).MaxWidth(480)
			ui.TextInput(c, &s.clusterPrefsDraft.localShell).Label(s.tr("Local terminal shell (optional)")).
				Placeholder("pwsh / bash / zsh").FillWidth()
			ui.TextInput(c, &s.clusterPrefsDraft.proxyURL).Label(s.tr("HTTP proxy URL (optional)")).
				Placeholder("http://127.0.0.1:7890").FillWidth()
			ui.Checkbox(c, &s.clusterPrefsDraft.insecureSkipTLS, s.tr("Skip TLS certificate verification (insecure)"))
		})
	})
	ui.Divider(c)
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, s.tr("Cancel")).Clicked() {
			s.closeClusterPrefs()
		}
		if ui.PrimaryButton(c, s.tr("Save")).Clicked() {
			s.saveClusterPrefs()
		}
	})
}
