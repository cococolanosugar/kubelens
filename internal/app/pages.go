package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/metrics"
)

// The settings page and the welcome page of a first run (docs/UI.md §4.13 and
// §4.14): the two pages a window needs before it is someone's tool rather than
// a demo. They are modals over the window, as the dialogs of a change are.

// promTest is what the background answered about a Prometheus address: whether
// the address speaks the HTTP API the metrics page reads.
type promTest struct {
	gen  int
	addr string
	err  error
}

// PromDiscoverySource discovers an in-cluster Prometheus Service reachable via
// the Kubernetes API server proxy.
type PromDiscoverySource interface {
	DiscoverPrometheus(ctx context.Context) (baseURL string, rt http.RoundTripper, label string, found bool)
}

type promDiscovery struct {
	gen     int
	baseURL string
	rt      http.RoundTripper
	label   string
	found   bool
	manual  bool
}

// BuildVersion is what this build is, as mygo.json names it: the About page and
// a crash report both say it.
const BuildVersion = "0.1.0"

// version is what the pages say this build is.
const version = BuildVersion

// ── The settings page ────────────────────────────────────────────────────

// openSettings opens the page on the settings as they are now: the draft of the
// Prometheus address starts from what the window reads, so closing the page
// without saving changes nothing.
func (s *State) openSettings() {
	// A change being confirmed, checked or written owns the window: the page is
	// a place to set things, not to leave a write half-read.
	if s.modalOpen || s.editing || s.diffOpen || s.applyBusy || s.upgradeOpen || s.historyOpen || s.clustersOpen {
		s.status = "finish the change this window shows first"
		return
	}
	s.settingsProm = s.prometheus
	s.settingsHelm = s.helmPath
	s.settingsErr, s.promTestMsg, s.promTestOK, s.promTesting = "", "", false, false
	s.settingsOpen = true
	if s.onboarding {
		// The welcome page is the first time the settings are reachable: it
		// stays until it is answered, so the page opens after it.
		s.onboarding = false
		s.onboarded = true
		s.persist()
	}
}

// closeSettingsPage drops the page, and what testing the address said.
func (s *State) closeSettingsPage() {
	s.settingsOpen, s.promTesting = false, false
	s.settingsErr, s.promTestMsg, s.promTestOK = "", "", false
}

// testPrometheus asks the address in the field for one sample, in the
// background: a Prometheus that is unreachable must not freeze the window.
func (s *State) testPrometheus() {
	addr := strings.TrimSpace(s.settingsProm)
	if addr == "" {
		s.settingsErr, s.promTestMsg = "the address is empty: there is nothing to ask", ""
		return
	}
	s.promTesting, s.promTestOK, s.promTestMsg, s.settingsErr = true, false, "", ""
	gen := s.gen
	ctx := s.ctx
	go func() {
		now := time.Now()
		// vector(1) is the cheapest question a Prometheus answers, and it goes
		// through the same range-query path the metrics page reads.
		_, err := metrics.New(addr).Query(ctx, "vector(1)", now.Add(-time.Minute), now, 15*time.Second)
		s.promTests <- promTest{gen: gen, addr: addr, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// applyPromTest takes what asking a Prometheus brought. An answer about another
// address than the one in the field now says nothing about what is typed there,
// so it is dropped.
func (s *State) applyPromTest(t promTest) {
	if t.gen != s.gen || t.addr != strings.TrimSpace(s.settingsProm) {
		return
	}
	s.promTesting = false
	if t.err != nil {
		s.promTestOK, s.promTestMsg = false, t.err.Error()
		crashlog.Errorf("asking the Prometheus at %s: %v", t.addr, t.err)
		return
	}
	s.promTestOK, s.promTestMsg = true, "answered a query: "+t.addr+" is a Prometheus the window can read"
}

// flushPromTests takes the answers of the Prometheuses the page asked about.
func (s *State) flushPromTests() {
	for drained := false; !drained; {
		select {
		case t := <-s.promTests:
			s.applyPromTest(t)
		default:
			drained = true
		}
	}
	for drained := false; !drained; {
		select {
		case d := <-s.promDiscs:
			s.applyPromDiscovery(d)
		default:
			drained = true
		}
	}
}

func (s *State) startPromDiscovery(manual bool) {
	if s.promDiscovering {
		return
	}
	ds, ok := s.src.(PromDiscoverySource)
	if !ok {
		if manual {
			s.promTestOK, s.promTestMsg = false, "connect to a cluster first to auto-detect Prometheus"
		}
		return
	}
	if !manual && s.promAutoGen == s.gen {
		return
	}
	s.promAutoGen = s.gen
	s.promDiscovering = true
	gen := s.gen
	ctx := s.ctx
	wake := s.wake
	ch := s.promDiscs
	go func() {
		baseURL, rt, label, found := ds.DiscoverPrometheus(ctx)
		ch <- promDiscovery{
			gen:     gen,
			baseURL: baseURL,
			rt:      rt,
			label:   label,
			found:   found,
			manual:  manual,
		}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) applyPromDiscovery(d promDiscovery) {
	if d.gen != s.gen {
		return
	}
	s.promDiscovering = false
	if d.found && (d.manual || (strings.TrimSpace(s.prometheus) == "" && s.prom == nil)) {
		s.prometheus, s.settingsProm = "", ""
		s.prom = metrics.NewWithHTTPClient(d.baseURL, &http.Client{Transport: d.rt, Timeout: 8 * time.Second})
		s.promAutoLabel = d.label
		s.forgetMetrics()
		s.cluster.asked = time.Time{}
		if d.manual {
			s.persist()
			s.promTestOK, s.promTestMsg = true, "Auto-detected "+d.label
		}
		s.status = "metrics: auto-detected " + d.label
		s.tickMetrics()
		s.tickClusterMetrics()
		return
	}
	if d.manual {
		s.promTestOK, s.promTestMsg = false, "No Prometheus Service found in the cluster"
	}
}

// savePrometheus keeps the address typed in the page: the window reads metrics
// from it from now on, and the next run opens on it.
func (s *State) savePrometheus() {
	addr := strings.TrimSpace(s.settingsProm)
	s.prometheus, s.settingsProm = addr, addr
	s.promAutoLabel = ""
	s.prom = nil
	s.syncPrometheusClient()
	// The charts of the last address are not this address's.
	s.forgetMetrics()
	s.cluster.asked = time.Time{}
	s.persist()
	if s.prom == nil {
		s.promAutoGen = 0
		s.status = "metrics: no Prometheus configured"
		s.startPromDiscovery(false)
		return
	}
	s.status = "metrics read from " + s.effectivePrometheusURL()
}

// saveHelmPath keeps where helm is: the window runs that helm from now on, and
// the Helm tab reads the releases again with it.
func (s *State) saveHelmPath() {
	s.helmPath = strings.TrimSpace(s.settingsHelm)
	s.persist()
	s.settingsErr = ""
	if s.phase != phaseLive || s.active == "" {
		s.status = "helm path kept for the next connection"
		return
	}
	s.connectHelm(s.active)
	if s.helmErr != "" {
		s.settingsErr = s.helmErr
		return
	}
	s.loadHelm(true)
	s.status = "helm: " + s.helmBin()
}

// settingsPage draws the settings: where the metrics read from, where the
// window keeps its state, and the keys it knows.
func (s *State) settingsPage(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, s.tr("Settings")).FontSize(16).Bold()
	ui.Text(c, s.tr("Kubelens keeps these between runs.")).FontSize(11).TextColor(t.TextMuted)
	ui.Divider(c)
	// The page is longer than a small window: it scrolls, and the way out stays
	// under it.
	ui.Scroll(c).MaxHeight(640).Children(func() {
		s.settingsBody(c)
	})
	ui.Divider(c)
	ui.Row(c).Justify(ui.End).Children(func() {
		if ui.PrimaryButton(c, s.tr("Close")).Clicked() {
			s.closeSettingsPage()
		}
	})
}

// settingsBody is what the page scrolls through.
func (s *State) settingsBody(c *ui.Context) {
	t := c.Theme()
	// The appearance comes first: it is what the rest of the page is drawn in.
	s.pageSection(c, s.tr("APPEARANCE"))
	ui.Text(c, "The theme the window draws in. While Follow system is on, a light desktop uses Paper and a dark desktop uses "+
		themeLabel(s.darkChoice)+".").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(480)
	pick := themeIndex(s.themeChoice)
	// Picking a preset switches to it; picking a dark preset also updates the
	// dark counterpart used when Follow system is enabled.
	if ui.Segmented(c, &pick, "Paper", "Graphite", "Slate", "Midnight").Changed() {
		chosen := themeChoices[pick]
		s.themeChoice = chosen
		if isDarkTheme(chosen) {
			s.darkChoice = chosen
		}
		s.followSystem = false
		s.persist()
	}
	follow := s.followSystem
	if ui.Toggle(c, &follow, s.tr("Follow the system's light or dark appearance")).Changed() {
		s.followSystem = follow
		s.persist()
	}

	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, s.tr("Language")).FontSize(11).TextColor(t.TextMuted)
		langPick := languageIndex(s.currentLang())
		if ui.Segmented(c, &langPick, languageNames...).Changed() {
			s.setLanguage(languageChoices[langPick])
		}
	})

	ui.Divider(c)
	s.pageSection(c, s.tr("METRICS"))
	ui.Text(c, "The Metrics tab reads a pod's or a node's CPU and memory from a Prometheus over its HTTP API. "+
		"Nothing else in the window needs one.").FontSize(11).TextColor(t.TextMuted).MaxWidth(480)
	ui.TextInput(c, &s.settingsProm).Label(s.tr("Prometheus address")).
		Placeholder("http://127.0.0.1:9090").Width(460).AutoFocus()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		test := ui.Button(c, s.tr("Test connection"))
		if s.promTesting {
			test.Disabled(true)
		}
		if test.Clicked() {
			s.testPrometheus()
		}
		autoBtn := ui.Button(c, s.tr("Auto-detect")).Tooltip("Discover an in-cluster Prometheus Service via the API server proxy")
		if s.promDiscovering || s.phase != phaseLive {
			autoBtn.Disabled(true)
		}
		if autoBtn.Clicked() {
			s.startPromDiscovery(true)
		}
		if ui.PrimaryButton(c, s.tr("Save")).Clicked() {
			s.savePrometheus()
		}
		if s.promTesting {
			ui.Text(c, "asking "+strings.TrimSpace(s.settingsProm)+"…").FontSize(11).TextColor(t.TextMuted)
		} else if s.promDiscovering {
			ui.Text(c, "scanning cluster services…").FontSize(11).TextColor(t.TextMuted)
		}
	})
	if s.promAutoLabel != "" && strings.TrimSpace(s.prometheus) == "" {
		ui.Text(c, "Active cluster proxy: "+s.promAutoLabel).FontSize(11).TextColor(t.TextMuted).MaxWidth(480)
	}
	if s.promTestMsg != "" {
		color := t.Success
		if !s.promTestOK {
			color = t.Danger
		}
		ui.Text(c, s.promTestMsg).FontSize(11).TextColor(color).MaxWidth(480)
	}
	if s.settingsErr != "" {
		ui.Text(c, s.settingsErr).FontSize(11).TextColor(t.Danger).MaxWidth(480)
	}

	ui.Divider(c)
	s.pageSection(c, "HELM")
	ui.Text(c, "The Helm tab runs the helm command you have, rather than an SDK inside the window: "+
		"the releases, values, history and changes it shows are helm's own answers.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(480)
	if s.helmErr != "" {
		ui.Text(c, s.helmErr).FontSize(11).TextColor(t.Danger).MaxWidth(480)
	} else if bin := s.helmBin(); bin != "" {
		s.pageField(c, "helm", bin)
	}
	ui.TextInput(c, &s.settingsHelm).Label("helm path (empty finds it on PATH)").
		Placeholder(`C:\Program Files\helm\helm.exe`).Width(460)
	ui.Row(c).Gap(8).Children(func() {
		if ui.PrimaryButton(c, "Save").Clicked() {
			s.saveHelmPath()
		}
		if ui.Button(c, "Find it again").Tooltip("Look on PATH and where the toolchain manager puts it").
			Clicked() {
			s.settingsHelm = ""
			s.saveHelmPath()
		}
	})
	ui.Text(c, "KUBELENS_HELM names another helm for one run.").FontSize(11).TextColor(t.TextMuted).MaxWidth(480)

	ui.Divider(c)
	s.pageSection(c, s.tr("CLUSTER"))
	s.pageField(c, s.tr("Context"), s.contextName())
	s.pageField(c, s.tr("Namespace"), s.namespaceLabel())
	s.pageField(c, s.tr("State"), s.tr(s.phaseName()))
	ui.Text(c, "The context and the namespace of each tab come back on the next run.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(480)

	ui.Divider(c)
	s.kubeconfigSection(c)

	ui.Divider(c)
	s.pageSection(c, s.tr("FILES"))
	path := s.configPath
	if path == "" {
		path = settingsPathHint()
	}
	ui.Text(c, path).FontSize(11).TextColor(t.TextMuted).SingleLine().MaxWidth(480)
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, s.tr("Copy the path")).Clicked() {
			c.WriteClipboard(path)
			s.status = "copied the settings path"
		}
		if ui.Button(c, s.tr("Reset what it keeps")).Tooltip("Forget the hotbar, the hidden columns and the address; the file stays").
			Clicked() {
			s.resetSettings()
		}
	})
	ui.Text(c, "KUBELENS_CONFIG names another file, and KUBELENS_PROMETHEUS another Prometheus, for one run.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(480)

	ui.Divider(c)
	s.pageSection(c, s.tr("LOGS"))
	logDir, logErr := crashlog.Dir()
	if logErr != nil {
		ui.Text(c, "There is no log directory: "+logErr.Error()).FontSize(11).TextColor(t.Danger).MaxWidth(480)
	} else {
		ui.Text(c, logDir).FontSize(11).TextColor(t.TextMuted).SingleLine().MaxWidth(480)
		ui.Text(c, "kubelens.log keeps the errors this window showed, and a crash-<time>.log is written each time "+
			"a frame fails. A report worth sending is that file.").
			FontSize(11).TextColor(t.TextMuted).MaxWidth(480)
	}
	ui.Row(c).Gap(8).Children(func() {
		open := ui.Button(c, s.tr("Open the log folder"))
		if logErr != nil {
			open.Disabled(true)
		}
		if open.Clicked() {
			s.openLogFolder()
		}
		if logDir != "" {
			if ui.Button(c, s.tr("Copy the path")).Clicked() {
				c.WriteClipboard(logDir)
				s.status = "copied the log path"
			}
		}
	})

	ui.Divider(c)
	s.pageSection(c, s.tr("KEYS"))
	for _, key := range keyHelp {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, key.keys).FontSize(11).TextColor(t.TextMuted).Width(150).Shrink(0)
			ui.Text(c, key.what).FontSize(11).MaxWidth(340)
		})
	}

	ui.Divider(c)
	s.updatesSection(c)

	ui.Divider(c)
	s.pageSection(c, s.tr("ABOUT"))
	s.pageField(c, s.tr("Version"), s.buildVersion())
}

// keyHelp is the keys the page lists, as docs/UI.md §6.1 names them.
var keyHelp = []struct{ keys, what string }{
	{"Ctrl+Tab / Shift+Tab", "next / previous tab"},
	{"Ctrl+1 … Ctrl+9", "jump to that tab"},
	{"Ctrl+T / Ctrl+W", "a tab for a kind chosen in the catalog / close the tab"},
	{"Ctrl+F", "the filter of the tab shown"},
	{"Ctrl+L", "the chosen pod's logs"},
	{"Ctrl+J", "the dock folds away"},
	{"Shift+F10 / Menu", "the menu of the chosen row"},
	{"Ctrl+,", "this page"},
	{"Ctrl+Q", "quit"},
}

// pageSection titles a group of the page.
func (s *State) pageSection(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(10).Bold().TextColor(c.Theme().TextMuted)
}

// pageField is one label and its value.
func (s *State) pageField(c *ui.Context, label, value string) {
	t := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).Width(110).Shrink(0)
		ui.Text(c, value).FontSize(12).Grow(1).SingleLine()
	})
}

// resetSettings puts what the window keeps back to its defaults, for a window
// that wants to be new again without finding a file.
func (s *State) resetSettings() {
	s.hotbar = nil
	s.hidden = map[string]map[string]bool{}
	s.hiddenGen++
	s.savedNS = map[string]string{}
	s.prometheus, s.settingsProm = "", ""
	s.promAutoLabel, s.promAutoGen = "", 0
	s.prom = metrics.New("")
	s.lang = langEN
	s.sidebarCollapsed = false
	s.forgetMetrics()
	s.ensureHotbar()
	s.persist()
	s.status = "settings reset: the hotbar, the columns and the address are back to their defaults"
}

// ── The welcome page of a first run ──────────────────────────────────────

// welcomePage is the first run's page: the window's content until it is
// answered, not a dialog over it. It asks for the context to open, an optional
// Prometheus, and one line of what the window is; skipping it leaves a working
// window, and Settings has everything it offers.
//
// It is not a modal because a modal costs the window a second layer for one
// page of text (measured: 95.6 MB of working set against 117.5 MB), and because
// a first run has no table to sit over.
func (s *State) welcomePage(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Grow(1).AlignItems(ui.Center).Padding(32, 40).Children(func() {
			ui.Column(c).MaxWidth(620).Gap(8).Children(func() {
				ui.Text(c, "Welcome to Kubelens").FontSize(24).Bold()
				ui.Text(c, "A Kubernetes window that reads your kubeconfig and talks to the cluster itself: "+
					"no proxy, no agent, no webview.").FontSize(13).TextColor(t.TextMuted).MaxWidth(600)
				ui.Divider(c)

				s.pageSection(c, "CLUSTER")
				ui.Text(c, "Which context should the window open on? Everything else follows this one, and the status bar names it.").
					FontSize(12).TextColor(t.TextMuted).MaxWidth(600)
				names := make([]string, 0, len(s.contexts))
				for _, ctx := range s.contexts {
					names = append(names, ctx.Name)
				}
				switch {
				case len(names) == 0:
					ui.Text(c, "Your kubeconfig has no context: Kubelens opens on an empty window until one is added.").
						FontSize(13).TextColor(t.Danger).MaxWidth(600)
				case len(names) == 1:
					ui.Text(c, names[0]).FontSize(14).Bold()
				default:
					ui.Select(c, &s.onboardCtx, names).Label("Context").Width(340)
				}

				ui.Divider(c)
				s.pageSection(c, "METRICS (OPTIONAL)")
				ui.Text(c, "A Prometheus address turns the Metrics tab on for pods and nodes. Leave it empty to add it later in Settings.").
					FontSize(12).TextColor(t.TextMuted).MaxWidth(600)
				ui.TextInput(c, &s.onboardProm).Label("Prometheus address").
					Placeholder("http://127.0.0.1:9090").Width(460)

				ui.Divider(c)
				s.pageSection(c, "WHAT TO TRY FIRST")
				for _, line := range []string{
					"Pick a kind in the sidebar: it opens in a tab, and each tab keeps its own filter.",
					"Click a pod and press Enter: its details, its YAML and its metrics are one panel.",
					"Right-click anything: logs, a terminal, a port forward, an edit, a delete.",
				} {
					ui.Text(c, "· "+line).FontSize(12).TextColor(t.TextMuted).MaxWidth(600)
				}

				if s.onboardErr != "" {
					ui.Text(c, s.onboardErr).FontSize(12).TextColor(t.Danger).MaxWidth(600)
				}
				ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c, "Skip").Tooltip("Everything here is in Settings later (Ctrl+,). Esc does the same.").
						Clicked() {
						s.skipWelcome()
					}
					if ui.PrimaryButton(c, "Start").Clicked() {
						s.beginFromWelcome()
					}
				})
			})
		})
	})
}

// beginFromWelcome answers the page: the context it chose opens, and the
// Prometheus, if one was given, is what metrics read.
func (s *State) beginFromWelcome() {
	if i, ok := s.contextIndex(s.onboardCtx); ok {
		s.activate(i)
	}
	if addr := strings.TrimSpace(s.onboardProm); addr != "" {
		s.prometheus, s.prom = addr, metrics.New(addr)
	}
	s.onboarded, s.onboarding, s.onboardErr = true, false, ""
	s.persist()
	s.status = "welcome: pick a kind in the sidebar, or a pinned one in the hotbar"
}

// skipWelcome answers the page the short way: the window opens as it would
// have, and Settings has what the page offered.
func (s *State) skipWelcome() {
	s.onboarded, s.onboarding, s.onboardErr = true, false, ""
	s.persist()
	s.status = "welcome skipped: Ctrl+, opens the settings"
}

// contextIndex finds a context by name.
func (s *State) contextIndex(name string) (int, bool) {
	for i, ctx := range s.contexts {
		if ctx.Name == name {
			return i, true
		}
	}
	return 0, false
}
