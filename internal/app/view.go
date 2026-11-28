package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// View builds the window's interface from the state. mygo calls it on the
// main thread, once per frame: it must not block, do IO or create anything
// that outlives the frame. What the background brought is applied here, at the
// top, so the frame shows it at once.
func (s *State) View(c *ui.Context) {
	// The appearance (theme.go): the preset the settings page keeps, or the
	// light or dark one the system's own appearance asks for while the window
	// follows it. The default theme's Dark is read before it is replaced.
	theme := s.currentTheme(c.Theme().Dark)
	c.SetTheme(theme)
	s.themeDark = theme.Dark
	// A frame that panicked is a page, not a dead window: the report is on
	// disk and the window says where (crash.go).
	if s.crashShown {
		s.crashPage(c)
		return
	}
	defer s.recoverFrame()
	s.flush()
	s.syncNoticeHistory()
	// What a context menu chose runs here, between the frame that built the menu
	// and the one this is: a menu item that closed a tab or opened a dialog asks
	// for this frame rather than moving what the last one walked.
	s.runPending(c)
	s.refresh()
	if s.detailOpen && c.Shortcut(0, ui.KeyEscape) {
		s.closeDetail()
	}
	s.shortcuts(c)
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		s.titleBar(c)
		ui.Divider(c)
		// A first run is the welcome page alone, filling the window: it is what
		// the window is until it is answered, not a dialog over a table that is
		// not there yet.
		if s.onboarding {
			s.welcomePage(c)
			ui.Divider(c)
			s.statusBar(c)
			return
		}
		// The sidebar and the table, which the dock takes the bottom of; the
		// dock alone while it takes the window.
		body := func() {
			ui.Row(c).FillWidth().Grow(1).Children(func() {
				s.sidebar(c)
				ui.Box(c).Width(1).FillHeight().Background(t.Border)
				if s.split {
					// The divider between the panes moves with the pointer, and a
					// double click puts the panes back at half the window.
					ui.SplitPercent(c, &s.splitPct, func() { s.drawPane(c, 0) },
						func() { s.drawPane(c, 1) }).Grow(1).FillHeight().SplitReset(50)
					s.noteShare()
					// The pane drawn last was the right one: measure the pane the
					// window acts on again, so what is outside a frame (the tab
					// strip, a test) sees the room the active pane's table has.
					s.noteTableWidth(c)
					return
				}
				s.drawPane(c, s.paneActive)
			})
		}
		switch {
		case s.dockOpenable() && s.dockFull:
			s.dockView(c)
		case s.dockOpenable():
			// The line between the table and the dock moves with the pointer,
			// and a double click puts the dock back where it started: the table
			// keeps the share of the window the split remembers (docs/UI.md §3:
			// 折叠/30%/60%/全屏).
			ui.SplitVerticalPercent(c, &s.dockPct, body, func() { s.dockView(c) }).Grow(1).
				SplitReset(67)
		default:
			body()
			ui.Divider(c)
			s.dockCollapsedTray(c)
		}
		ui.Divider(c)
		s.statusBar(c)
	})
	// A press in the pane the window did not act on opened a dialog: the pane
	// takes the window before the dialog draws, so the dialog is that pane's.
	s.applyPendingPane()
	// A tab let go over the other pane's strip moves once the frame is done.
	s.applyPendingMove()
	s.dialogs(c)
}

// titleBar is the top row: the app mark/name on the left and quick actions
// (command palette hint, Settings) on the right.
func (s *State) titleBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(8, 14).Gap(8).AlignItems(ui.Center).Background(t.Surface).Children(func() {
		// The mark: a small rounded square of the accent, so the window has a
		// face rather than a line of text.
		ui.Box(c).Size(14, 14).Radius(4).Background(t.Accent)
		ui.Text(c, "Kubelens").Bold().FontSize(14)
		ui.Box(c).Width(6)
		if s.iconControlButton(c, iconClusters, "Clusters catalog", s.tr("Manage clusters & kubeconfigs…"), true, s.clustersOpen) {
			s.openClusters()
		}
		if s.iconControlButton(c, iconSidebar, "Toggle sidebar", s.tr("Toggle sidebar")+" (Ctrl+B)", true, s.sidebarCollapsed) {
			s.toggleSidebar()
		}
		if s.iconControlButton(c, iconBack, "Go back", s.tr("Go back")+" (Alt+Left)", s.canGoBack(), false) {
			s.goBack()
		}
		if s.iconControlButton(c, iconForward, "Go forward", s.tr("Go forward")+" (Alt+Right)", s.canGoForward(), false) {
			s.goForward()
		}
		ui.Spacer(c)
		paletteBtn := ui.Row(c).Width(240).Padding(4, 10).Gap(6).Radius(6).
			Border(1, t.Border).Background(t.Background).AlignItems(ui.Center).
			Label("Quick jump").
			Tooltip(s.tr("Search or run…") + " (Ctrl+K)").
			Children(func() {
				ui.Icon(c, iconSearch).Size(12, 12).TextColor(t.TextMuted)
				ui.Text(c, s.tr("Search or run…")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).SingleLine()
				ui.Text(c, "Ctrl+K").FontSize(10).TextColor(t.TextMuted)
			})
		if paletteBtn.Clicked() {
			s.openPalette()
		}
		ui.Spacer(c)
		ui.MenuButton(c, languageShortLabel(s.currentLang()), func(m *ui.Menu) {
			s.languageMenu(m)
		}).Tooltip("Language: English / 简体中文 / 繁體中文")
		bellBtn := ui.Row(c).Width(26).Height(26).Radius(5).AlignItems(ui.Center).Justify(ui.Center).
			Border(1, t.Border).Background(t.Background).Label("Notifications").
			Tooltip(s.tr("Notifications")).
			Children(func() {
				ui.Icon(c, iconBell).Size(13, 13).TextColor(t.Text)
				if s.unreadNotices > 0 {
					ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent)
				}
			})
		if bellBtn.Clicked() {
			s.noticesOpen = !s.noticesOpen
			s.unreadNotices = 0
		}
		if ui.Button(c, s.tr("Settings")).Tooltip("Where the metrics read from, where this window keeps its state, and the keys (Ctrl+,)").
			Clicked() {
			s.openSettings()
		}
	})
}

const maxNotices = 50

func (s *State) syncNoticeHistory() {
	if s.status != "" && s.status != s.lastNoticedStatus {
		s.lastNoticedStatus = s.status
		level := "info"
		lower := strings.ToLower(s.status)
		if strings.Contains(lower, "fail") || strings.Contains(lower, "error") || strings.Contains(lower, "refused") {
			level = "error"
		} else if strings.Contains(lower, "warn") || strings.Contains(lower, "cannot") {
			level = "warn"
		}
		s.pushNotice(level, s.status)
	}
	if s.connErr != "" && s.connErr != s.lastNoticedConnErr {
		s.lastNoticedConnErr = s.connErr
		s.pushNotice("error", s.connErr)
	}
}

func (s *State) pushNotice(level, text string) {
	if text == "" {
		return
	}
	if len(s.notices) > 0 && s.notices[0].text == text && s.notices[0].level == level {
		return
	}
	s.notices = append([]noticeItem{{at: time.Now(), level: level, text: text}}, s.notices...)
	if len(s.notices) > maxNotices {
		s.notices = s.notices[:maxNotices]
	}
	if !s.noticesOpen {
		s.unreadNotices++
	}
}

func (s *State) iconControlButton(c *ui.Context, icon *ui.SVG, label, tip string, enabled, active bool) bool {
	t := c.Theme()
	bg := t.Background
	iconColor := t.Text
	if active {
		bg = selectedSurface(t)
		iconColor = t.Accent
	}
	if !enabled {
		iconColor = t.TextMuted.Alpha(0.35)
	}
	btn := ui.Row(c).Width(26).Height(26).Radius(5).AlignItems(ui.Center).Justify(ui.Center).
		Border(1, t.Border).Background(bg).Label(label).Tooltip(tip).
		Children(func() {
			ui.Icon(c, icon).Size(13, 13).TextColor(iconColor)
		})
	return enabled && btn.Clicked()
}

// clusterName is the active context alone, for the title bar's own line.
func (s *State) clusterName() string {
	if s.active == "" {
		return "no context"
	}
	return s.active
}

// clusterServer is the active context's server, once one answered.
func (s *State) clusterServer() string {
	for _, ctx := range s.contexts {
		if ctx.Name != s.active {
			continue
		}
		if s.phase == phaseLive {
			return ctx.Server
		}
	}
	return ""
}

// clusterLine names the context and, once it answers, its server.
func (s *State) clusterLine() string {
	if s.active == "" {
		return "no context"
	}
	for _, ctx := range s.contexts {
		if ctx.Name != s.active {
			continue
		}
		if s.phase == phaseLive && ctx.Server != "" {
			return ctx.Name + " · " + ctx.Server
		}
		return ctx.Name
	}
	return s.active
}

// sidebarWidth is the combined width of the leftmost Cluster Hotbar rail,
// its divider, and the Catalog sidebar. A split pane measures itself against what
// is left of the window (noteTableWidth).
const sidebarWidth float32 = hotbarRailWidth + 1 + catalogWidth

func (s *State) activeSidebarWidth() float32 {
	if s.sidebarCollapsed {
		return hotbarRailWidth
	}
	return sidebarWidth
}

func (s *State) sidebar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Width(s.activeSidebarWidth()).Shrink(0).FillHeight().Children(func() {
		s.hotbarRail(c)
		if s.sidebarCollapsed {
			return
		}
		ui.Box(c).Width(1).FillHeight().Background(t.Border)
		ui.Column(c).Width(catalogWidth).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
			s.clustersSidebar(c)
			ui.Divider(c)
			// The catalog scrolls: a cluster that installs a few operators adds
			// headings and kinds for each while keeping the top cluster header
			// pinned in view.
			ui.Scroll(c).Grow(1).Children(func() {
				s.catalog(c)
			})
		})
	})
}

// catalog lists the cluster navigation items in Lens 2024 order: direct
// top-level items (Overview, Applications, Cluster metrics, Nodes at top;
// Namespaces, Events below Storage), collapsible sections (Workloads, Config,
// Network, Gateway API when the cluster serves it, Storage, Device Resources
// when the cluster serves stable DRA, Helm, Access Control), and discovered
// CRD API groups under Custom Resources.
func (s *State) catalog(c *ui.Context) {
	t := c.Theme()
	q := strings.ToLower(strings.TrimSpace(s.catalogQuery))
	if q != "" {
		s.filteredCatalog(c, q)
		return
	}
	focusGroup := 0
	for i := range s.groups {
		for _, k := range s.groups[i].kinds {
			if k.Name == s.kind {
				focusGroup = i
				break
			}
		}
	}
	var dynamicIndices []int
	for i := range s.groups {
		if s.groups[i].dynamic {
			dynamicIndices = append(dynamicIndices, i)
			continue
		}
		s.renderCatalogGroup(c, i, focusGroup, 12)
	}
	if len(dynamicIndices) == 0 {
		return
	}
	open := s.groupOpen("Custom Resources") || s.catalogWalk
	title := "CUSTOM RESOURCES"
	header := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).
		Padding(9, 12, 3, 12).
		Label(title).
		OnClick(func() { s.toggleGroup("Custom Resources") })
	header.Children(func() {
		chevron := "▶"
		if open {
			chevron = "▼"
		}
		ui.Text(c, chevron).FontSize(8).TextColor(t.TextMuted)
		ui.Icon(c, catalogGroupIcon("Custom Resources")).Size(13, 13).TextColor(t.TextMuted)
		ui.Text(c, s.trGroup(title)).FontSize(10).Bold().LetterSpacing(0.9).TextColor(t.TextMuted)
	})
	if !open {
		return
	}
	for _, i := range dynamicIndices {
		s.renderCatalogGroup(c, i, focusGroup, 20)
	}
}

func (s *State) filteredCatalog(c *ui.Context, q string) {
	t := c.Theme()
	shown := 0
	for i := range s.groups {
		group := &s.groups[i]
		groupMatch := !group.direct && strings.Contains(strings.ToLower(group.name), q)
		var matched []int
		for j, k := range group.kinds {
			if groupMatch || strings.Contains(strings.ToLower(k.DisplayName()), q) ||
				strings.Contains(strings.ToLower(k.Name), q) {
				matched = append(matched, j)
			}
		}
		if len(matched) == 0 {
			continue
		}
		shown++
		if !group.direct {
			title := strings.ToUpper(group.name)
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Padding(9, 12, 3, 12).Children(func() {
				ui.Text(c, "▼").FontSize(8).TextColor(t.TextMuted)
				ui.Icon(c, catalogGroupIcon(group.name)).Size(13, 13).TextColor(t.TextMuted)
				ui.Text(c, s.trGroup(title)).FontSize(10).Bold().LetterSpacing(0.9).TextColor(t.TextMuted)
			})
		}
		for _, j := range matched {
			kind := group.kinds[j]
			pad := float32(12)
			if !group.direct {
				pad = 22
			}
			chosen := kind.Name == s.kind
			row := ui.Row(c).FillWidth().Height(t.Space(8)).AlignItems(ui.Center)
			if chosen {
				row = row.Background(selectedSurface(t))
			}
			row.Children(func() {
				if chosen {
					ui.Box(c).Width(2).FillHeight().Background(t.Accent)
				}
				if icon := catalogKindIcon(kind); icon != nil {
					ui.Box(c).Padding(0, 0, 0, pad).Children(func() {
						ui.Icon(c, icon).Size(14, 14).TextColor(t.TextMuted)
					})
					pad = 8
				}
				text := ui.Text(c, s.trKind(kind.DisplayName())).FontSize(13).Padding(0, 12, 0, pad).SingleLine()
				if chosen {
					text.Bold().TextColor(t.Accent)
				}
			})
			if row.Clicked() {
				s.openView(kind.Name, s.nsValue)
			}
		}
	}
	if shown == 0 {
		ui.Text(c, s.tr("No matching resources")).FontSize(11.5).TextColor(t.TextMuted).Padding(12, 14)
	}
}

func (s *State) renderCatalogGroup(c *ui.Context, i, focusGroup int, indent float32) {
	t := c.Theme()
	group := &s.groups[i]
	if !group.direct {
		open := s.groupOpen(group.name) || s.catalogWalk
		title := strings.ToUpper(group.name)
		header := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).
			Padding(9, 12, 3, indent).
			Label(title).
			OnClick(func() { s.toggleGroup(group.name) })
		header.Children(func() {
			chevron := "▶"
			if open {
				chevron = "▼"
			}
			ui.Text(c, chevron).FontSize(8).TextColor(t.TextMuted)
			ui.Icon(c, catalogGroupIcon(group.name)).Size(13, 13).TextColor(t.TextMuted)
			ui.Text(c, s.trGroup(title)).FontSize(10).Bold().LetterSpacing(0.9).TextColor(t.TextMuted)
		})
		if !open {
			return
		}
	}
	rowPad := indent
	if !group.direct {
		rowPad = indent + 10
	}
	list := ui.List(c, &group.list, len(group.kinds), func(j int) { s.kindRow(c, group, j, rowPad) })
	if i == focusGroup && s.focusCatalog {
		// Ctrl+T put the keyboard here: an arrow or a click then opens
		// the kind it lands on in a tab of its own.
		list.Focus()
		s.focusCatalog = false
	}
	// A click on a row leaves the click to the list, which writes the
	// choice into idx; the view opens the kind it chose in a tab of its own
	// here, as the catalog does.
	if group.idx != group.last {
		group.last = group.idx
		s.catalogWalk = false
		s.openView(group.kinds[group.idx].Name, s.nsValue)
	}
}

// groupOpen reports whether a catalog heading is open. A heading nothing says
// is open starts folded: the catalog is long.
func (s *State) groupOpen(name string) bool {
	return s.expanded[name]
}

// toggleGroup opens or folds a catalog heading, and keeps it that way.
func (s *State) toggleGroup(name string) {
	if s.expanded == nil {
		s.expanded = map[string]bool{}
	}
	s.expanded[name] = !s.expanded[name]
	s.persist()
}

// kindRow shows one kind of the catalog, the chosen one in a heavier weight.
func (s *State) kindRow(c *ui.Context, group *kindGroup, j int, leftPad float32) {
	if j < 0 || j >= len(group.kinds) {
		return
	}
	kind := group.kinds[j]
	chosen := kind.Name == s.kind
	t := c.Theme()
	row := ui.Row(c).FillWidth().Height(t.Space(8)).AlignItems(ui.Center)
	if chosen {
		row = row.Background(selectedSurface(t))
	}
	row.Children(func() {
		if chosen {
			ui.Box(c).Width(2).FillHeight().Background(t.Accent)
		}
		pad := leftPad
		if icon := catalogKindIcon(kind); icon != nil {
			iconColor := t.TextMuted
			if chosen {
				iconColor = t.Accent
			}
			ui.Box(c).Padding(0, 0, 0, leftPad).Children(func() {
				ui.Icon(c, icon).Size(14, 14).TextColor(iconColor)
			})
			pad = 8
		}
		text := ui.Text(c, s.trKind(kind.DisplayName())).FontSize(13).Padding(0, 12, 0, pad).SingleLine()
		if chosen {
			text.Bold().TextColor(t.Accent)
		}
		// The kind's own menu: opening it in a tab.
		text.ContextMenu(func(m *ui.Menu) { s.kindMenu(m, group, j) })
	})
}

// main is the tab strip over the filter bar and the body of the chosen kind. The
// row around it centers its children, so the column takes its whole height.
func (s *State) main(c *ui.Context) {
	ui.Column(c).Grow(1).FillHeight().Children(func() {
		s.viewTabBar(c)
		ui.Divider(c)
		if !s.hidesFilterBar() {
			s.filterBar(c)
			ui.Divider(c)
		}
		s.body(c)
	})
}

func (s *State) hidesFilterBar() bool {
	switch s.kind {
	case kindClusterOverview, kindWorkloadsOverview, kindClusterMetrics, kindHelmCharts, kindPortForwards:
		return true
	}
	return false
}

// filterBar is the namespace choice, the name filter and the count.
func (s *State) filterBar(c *ui.Context) {
	t := c.Theme()
	if s.kind == kindClusterOverview {
		ui.Row(c).Padding(8, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, s.tr("cluster-wide")).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, s.tr("live summary from cluster watches")).FontSize(11).TextColor(t.TextMuted)
		})
		return
	}
	if s.kind == kindWorkloadsOverview {
		ui.Row(c).Padding(8, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			if s.phase == phaseLive && len(s.nsOptions) > 1 {
				ui.MenuButton(c, s.namespaceDropdownLabel(), func(m *ui.Menu) {
					s.namespaceMenu(m)
				}).Width(190).Tooltip(s.namespaceTooltip())
			} else {
				ui.Text(c, s.namespaceLabel()).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Spacer(c)
			ui.Text(c, s.tr("workloads status summary")).FontSize(11).TextColor(t.TextMuted)
		})
		return
	}
	if s.kind == kindHelmCharts {
		ui.Row(c).Padding(8, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, s.tr("helm repositories")).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, s.tr("search & install charts")).FontSize(11).TextColor(t.TextMuted)
		})
		return
	}
	if s.kind == kindClusterMetrics {
		// The cluster page has no rows to filter, no columns to choose and
		// nothing to create: its bar says what it is and leaves the rest alone.
		ui.Row(c).Padding(8, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, s.tr("cluster-wide")).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, s.tr("the cluster's own numbers, from Prometheus")).FontSize(11).TextColor(t.TextMuted)
		})
		return
	}
	if s.split || s.filterBarNarrow(c) {
		// Half a window holds the choices a person scans with, and the rest in
		// one menu: the bar of a pane is half the width it was made for, and a
		// row of buttons wider than the pane would push it off the window. A
		// window with the detail panel open is as narrow, so it takes the same
		// bar rather than a row of buttons cut off at the panel.
		s.compactFilterBar(c)
		return
	}
	ui.Row(c).Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, s.trKind(s.kindTitle())).FontSize(14).Bold().SingleLine()
		switch {
		case s.clusterScoped():
			ui.Text(c, "cluster-wide").FontSize(11.5).TextColor(t.TextMuted).
				Padding(2, 7).Radius(4).Background(subtleSurface(t))
		case s.phase == phaseLive && len(s.nsOptions) > 1:
			ui.MenuButton(c, s.namespaceDropdownLabel(), func(m *ui.Menu) {
				s.namespaceMenu(m)
			}).Width(170).Tooltip(s.namespaceTooltip())
		default:
			ui.Text(c, s.namespaceLabel()).FontSize(12).TextColor(t.TextMuted)
		}
		if s.kind == kube.KindEvents && s.phase == phaseLive {
			// The events page filters by type and reason before it searches:
			// what just went wrong is a Warning long before it is a name.
			if ui.Select(c, &s.eventType, eventTypeOptions).Width(115).Label("Type").Changed() {
				s.status = "events: " + strings.ToLower(s.eventType)
			}
			if len(s.reasonOptions) > 1 {
				if ui.Select(c, &s.eventReason, s.reasonOptions).Width(160).Label("Reason").Changed() {
					s.status = "events: " + strings.ToLower(s.eventReason)
				}
			}
		} else if s.phase == phaseLive && len(s.statusOptions) > 2 {
			if ui.Select(c, &s.statusFilter, s.statusOptions).Width(130).Label("Status").Changed() {
				s.status = "status: " + strings.ToLower(s.statusFilter)
			}
		}
		filter := ui.SearchField(c, &s.query).Width(185).Label("Filter " + strings.ToLower(s.kind)).
			Tooltip("Filter by name, namespace, status, or labels (e.g. app=web, l:tier=api, s:Running)")
		if s.focusFilter {
			// Ctrl+F put the keyboard in the filter of the tab shown.
			filter.Focus()
			s.focusFilter = false
		}
		// Several rows chosen: the bar acts on them instead of on the tab, so
		// the buttons of the tab step aside rather than squeezing the batch
		// actions off the edge of the window.
		batch := s.sel.Len() > 1
		if !batch {
			if s.kind == kindHelm && s.phase == phaseLive && s.helmErr == "" {
				// helm has no watch: this is how the table learns of a release
				// changed outside the window.
				if ui.Button(c, s.tr("Refresh")).Tooltip("Read the releases with helm again").Clicked() {
					s.loadHelm(true)
				}
				if ui.Button(c, s.tr("Install")).Tooltip("Install a release from a chart repository").Clicked() {
					s.openInstall()
				}
				if ui.Button(c, s.tr("Repos")).Tooltip("The chart repositories helm knows").Clicked() {
					s.openRepos()
				}
			}
			s.columnsMenu(c)
			if s.phase == phaseLive && s.offersCreate() {
				if s.iconActionButton(c, iconCreate, "Create", "Make a new object from a template") {
					s.openCreate()
				}
			}
			if info, ok := s.kindInfo(s.kind); ok && info.Group == kube.GroupAccess && s.phase == phaseLive {
				if ui.Button(c, s.tr("My RBAC…")).Tooltip(s.tr("Check my permissions via SelfSubjectRulesReview")).Clicked() {
					s.openRBACCheck()
				}
			}
			if s.kind == kube.KindPods && s.phase == phaseLive {
				if s.iconActionButton(c, iconLogs, "Logs", "Read the chosen pod's logs (Ctrl+Shift+L)") {
					s.openLogsSelected()
				}
				if s.iconActionButton(c, iconTerminal, "Terminal", "Run a command in the chosen pod") {
					s.openTerminalSelected()
				}
				if s.iconActionButton(c, iconForwardNet, "Attach", "Follow the program the chosen pod's container already runs") {
					s.openAttachSelected()
				}
				if s.iconActionButton(c, iconForwardNet, "Forward", "Forward a port of the chosen pod to this machine") {
					s.openForwardSelected()
				}
			}
			if s.kind == kube.KindServices && s.phase == phaseLive {
				if s.iconActionButton(c, iconForwardNet, "Forward", "Forward a port of the chosen service through one of its pods") {
					s.openForwardSelected()
				}
			}
		}
		ui.Spacer(c)
		switch {
		case s.phase != phaseLive:
		case batch:
			// The count of the table gives way to what can be done with all of
			// the rows chosen at once. The actions sit in the filter bar rather
			// than in a bar of their own: a row inserted above the table would
			// take the keyboard from it.
			s.selectionActions(c)
		default:
			ui.Text(c, fmt.Sprintf("%d of %d %s", len(s.shown), len(s.rows), strings.ToLower(s.kind))).
				FontSize(11).TextColor(t.TextMuted)
		}
	})
}

func (s *State) iconActionButton(c *ui.Context, icon *ui.SVG, label, tip string) bool {
	t := c.Theme()
	text := s.tr(label)
	btn := ui.Row(c).Height(26).Padding(0, 9).Gap(5).Radius(5).
		Border(1, t.Border).Background(t.Surface).AlignItems(ui.Center).
		Label(text).Tooltip(tip).
		Children(func() {
			ui.Icon(c, icon).Size(12, 12).TextColor(t.TextMuted)
			ui.Text(c, text).FontSize(12).SingleLine()
		})
	return btn.Clicked()
}

// filterBarCompactWidth is the widest table that still gets the full filter bar:
// past it the buttons of the bar would run off the pane.
const filterBarCompactWidth = 1000

// filterBarNarrow reports whether the pane drawn has less room than the full
// filter bar needs. The table's width is measured as the body is drawn, so
// before that it is taken from the window and the detail panel.
func (s *State) filterBarNarrow(c *ui.Context) bool {
	width := s.tableWidth
	if width <= 0 {
		w, _ := c.Size()
		w -= s.activeSidebarWidth() + 1
		if s.detailOpen {
			w -= s.drawer + 1
		}
		if s.split {
			share := s.splitPct / 100
			if share <= 0 || share >= 1 {
				share = 0.5
			}
			w *= share
		}
		width = w
	}
	return width < filterBarCompactWidth
}

// compactFilterBar is the bar of a pane in a split window: the namespace, the
// filter and the count, and everything else in one menu, so the bar fits half a
// window and the actions stay reachable.
func (s *State) compactFilterBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(6, 10).Gap(8).AlignItems(ui.Center).Children(func() {
		switch {
		case s.clusterScoped():
			ui.Text(c, "cluster-wide").FontSize(12).TextColor(t.TextMuted)
		case s.phase == phaseLive && len(s.nsOptions) > 1:
			ui.MenuButton(c, s.namespaceDropdownLabel(), func(m *ui.Menu) {
				s.namespaceMenu(m)
			}).Width(150).Tooltip(s.namespaceTooltip())
		default:
			ui.Text(c, s.namespaceLabel()).FontSize(12).TextColor(t.TextMuted)
		}
		filter := ui.SearchField(c, &s.query).Width(160).Label("Filter " + strings.ToLower(s.kind)).
			Tooltip("Filter by name, namespace, status, or key=value")
		if s.focusFilter {
			filter.Focus()
			s.focusFilter = false
		}
		ui.MenuButton(c, "More", func(m *ui.Menu) { s.paneMoreMenu(m) })
		ui.Spacer(c)
		if s.phase == phaseLive && s.sel.Len() <= 1 {
			ui.Text(c, fmt.Sprintf("%d/%d", len(s.shown), len(s.rows))).
				FontSize(11).TextColor(t.TextMuted)
		}
	})
}

// paneMoreMenu is what a pane's bar keeps off its narrow width: the columns, the
// actions of the kind shown, and the pages helm reads.
func (s *State) paneMoreMenu(m *ui.Menu) {
	live := s.phase == phaseLive
	s.menuItem(m, "Create…", !live || !s.offersCreate(), 0, 0, func(c *ui.Context) { s.openCreate() })
	m.Submenu("Columns", func(sub *ui.Menu) { s.columnItems(sub) })
	if s.kind == kindHelm {
		s.menuItem(m, "Refresh", !live, 0, 0, func(c *ui.Context) { s.loadHelm(true) })
		s.menuItem(m, "Install…", !live, 0, 0, func(c *ui.Context) { s.openInstall() })
		s.menuItem(m, "Repositories…", !live, 0, 0, func(c *ui.Context) { s.openRepos() })
	}
	if s.kind == kube.KindPods {
		s.menuItem(m, "Logs", !live, ui.Ctrl|ui.Shift, ui.KeyL, func(c *ui.Context) { s.openLogsSelected() })
		s.menuItem(m, "Terminal", !live, 0, 0, func(c *ui.Context) { s.openTerminalSelected() })
		s.menuItem(m, "Attach", !live, 0, 0, func(c *ui.Context) { s.openAttachSelected() })
		s.menuItem(m, "Port forward…", !live, 0, 0, func(c *ui.Context) { s.openForwardSelected() })
	}
	if s.kind == kube.KindServices {
		s.menuItem(m, "Port forward…", !live, 0, 0, func(c *ui.Context) { s.openForwardSelected() })
	}
}

// kindTitle returns the human-readable title of the active resource kind.
func (s *State) kindTitle() string {
	if info, ok := s.kindInfo(s.kind); ok {
		return info.DisplayName()
	}
	return s.kind
}

// columnsMenu lists the kind's columns with a check mark, which hides or shows
// the column. The name stays: a table of unnamed rows says nothing.
func (s *State) columnsMenu(c *ui.Context) {
	if s.phase != phaseLive {
		return
	}
	t := c.Theme()
	label := s.tr("Columns")
	btn := ui.Row(c).Height(26).Padding(0, 9).Gap(5).Radius(5).
		Border(1, t.Border).Background(t.Surface).AlignItems(ui.Center).
		Label(label).Tooltip("Choose visible table columns").
		Children(func() {
			ui.Icon(c, iconColumns).Size(12, 12).TextColor(t.TextMuted)
			ui.Text(c, label).FontSize(12).SingleLine()
			ui.Text(c, "▾").FontSize(10).TextColor(t.TextMuted)
		})
	btn.Menu(func(m *ui.Menu) { s.columnItems(m) })
}

// columnItems fills a menu with the kind's columns, each a check mark that
// hides or shows it. The table's own menu offers the same list, so the column
// choices are reachable from the table as well as the filter bar.
func (s *State) columnItems(m *ui.Menu) {
	if s.phase != phaseLive {
		s.menuItem(m, "no cluster to show columns from", true, 0, 0, nil)
		return
	}
	hidden := s.hiddenFor(s.kind)
	if !s.clusterScoped() {
		item := m.Item("Namespace").Checked(!hidden[model.KeyNamespace])
		if item.Chosen() {
			s.later(func(c *ui.Context) { s.toggleColumn(model.KeyNamespace) })
		}
	}
	for _, def := range s.columnDefs() {
		item := m.Item(def.Title).Checked(!hidden[def.Key])
		if def.Required {
			item.Disabled(true)
		}
		if item.Chosen() {
			key := def.Key
			s.later(func(c *ui.Context) { s.toggleColumn(key) })
		}
	}
}

// body shows the table, or why there is none.
func (s *State) body(c *ui.Context) {
	switch {
	case s.disconnected:
		s.noteWith(c, "Disconnected from "+s.active,
			"Watches and sessions for this cluster were closed.", "Reconnect", func() { s.connect(s.active) })
	case s.phase == phaseNoContext:
		s.noteWith(c, "No cluster to show", "Kubelens reads your kubeconfig. Add a context there, or name another file in the settings.", "Open settings", s.openSettings)
	case s.phase == phaseError:
		s.connectError(c)
	case s.phase == phaseConnecting:
		s.note(c, "Connecting to "+s.active+"…", "Reading namespaces and "+strings.ToLower(s.kind)+" from the cluster.")
	case s.kind == kindHelm:
		// The Helm tab's rows come from helm rather than from a watch, so it
		// says what helm answered instead of what the watch synced.
		s.helmBody(c)
	case s.kind == kindHelmCharts:
		s.helmChartsBody(c)
	case s.kind == kindClusterOverview:
		s.clusterOverviewBody(c)
	case s.kind == kindApplications:
		s.applicationsBody(c)
	case s.kind == kindWorkloadsOverview:
		s.workloadsOverviewBody(c)
	case s.kind == kindPortForwards:
		s.portForwardsBody(c)
	case s.kind == kindClusterMetrics:
		// The cluster page is asked rather than watched: it draws its own
		// charts instead of a table.
		s.clusterMetricsBody(c)
	case !s.synced():
		s.waiting(c)
	case len(s.rows) == 0:
		title := "No " + strings.ToLower(s.kind) + " here"
		if _, ok := templateFor(s.kind); ok {
			s.noteWith(c, title, s.noRowsHint(), "Create one", s.openCreate)
			return
		}
		s.note(c, title, s.noRowsHint())
	case len(s.shown) == 0:
		s.noteWith(c, "Nothing matches this filter", "Clear the filter or choose another namespace.",
			"Clear the filter", func() {
				s.query = ""
				s.statusFilter = statusFilterAll
			})
	default:
		s.table(c)
	}
}

// waiting explains a live connection whose watch has not listed yet: a big
// cluster takes a moment, and credentials that may not list never finish.
func (s *State) waiting(c *ui.Context) {
	kind := strings.ToLower(s.kind)
	if time.Since(s.connectedAt) < 5*time.Second {
		s.note(c, "Loading "+kind+"…", "The cluster is listing "+kind+" in "+s.namespaceLabel()+".")
		return
	}
	s.note(c, "The cluster has not listed "+kind,
		"Your credentials may not allow listing "+kind+" in this context, or the watch keeps failing. Try kubectl auth can-i list "+kind+" here.")
}

// noRowsHint explains an empty table, including the cluster that will not list
// the kind at all (DESIGN §8: say what is missing, do not shout an error).
func (s *State) noRowsHint() string {
	kind := strings.ToLower(s.kind)
	if s.nsWarning != "" {
		return "The cluster did not let Kubelens list " + kind + ": " + s.nsWarning
	}
	if s.clusterScoped() {
		return "The cluster has no " + kind + "."
	}
	if s.ns == "" {
		return "The cluster has no " + kind + " in any namespace you may see."
	}
	return "Namespace " + s.ns + " has no " + kind + ". Choose another namespace above."
}

// table is the pod table.
func (s *State) table(c *ui.Context) {
	s.noteTableWidth(c)
	columns := s.columns()
	// The table ends inside the window rather than against its edge: the strip
	// before the edge, and the column of the scroll bar the table keeps for
	// itself, are kept out of the table's width so that the column chosen last
	// ends inside the window rather than under the edge or the bar.
	submitted := false
	// The list paints the row it chose in the accent, whole, and mygo v0.10.0
	// gives a table no per-row hook, so the table builds in a copy of the theme
	// whose accent is a tint of the real one (theme.go): the row reads as
	// chosen rather than as a block of saturated colour. The bar in front of a
	// chosen name keeps the real accent, taken here, before the copy hides it.
	s.selectionMark = c.Theme().Accent
	ui.Row(c).Grow(1).FillHeight().Padding(0, 0, 0, tableColumnChrome+tableEdgeInset).Children(func() {
		// Transparent keeps the page behind it: an opaque background here would
		// be a layer of its own, which costs megabytes for a tint.
		ui.Themed(c, selectionTheme(c.Theme())).Background(ui.Transparent).Grow(1).FillHeight().Children(func() {
			// A double click or Enter opens the panel, as a single click only
			// chooses the row: opening on every click would flash the panel as
			// one scans.
			//
			// The menus are the table's: a right click on a cell asks the row's
			// menu (CellMenu is given the row under the pointer), and the menu
			// key on the focused table asks the menu of the row it chose, as
			// mygo's tables do.
			table := ui.Table(c, &s.rowList, columns, len(s.shown), func(row, col int) {
				s.cell(c, row, columns[col].ID)
			}).Grow(1).FillHeight()
			// The menu key on the focused table asks the menu of the row it
			// chose; a right click on a cell asks that row's, through
			// rowList.CellMenu.
			table.ContextMenu(func(m *ui.Menu) {
				if s.rowIdx >= 0 && s.rowIdx < len(s.shown) {
					s.rowMenu(m, s.rowIdx)
					return
				}
				s.tableMenu(m)
			})
			if table.Submitted() {
				submitted = true
				if s.kind == kube.KindEvents {
					// An event is a way to the object it is about rather than
					// a thing to read: Enter and a double click both open that
					// object.
					s.jumpToObject()
					return
				}
				s.openDetail()
			}
		})
	})
	if submitted {
		return
	}
	// The table owns clicks and writes the row into rowIdx; the view reacts to
	// the change here, as the context list does.
	if s.rowIdx != s.lastRowIdx {
		s.lastRowIdx = s.rowIdx
		s.selectRow()
		if s.detailOpen {
			s.openDetail()
		}
	}
}

// cell draws one cell of the table. Only the state carries a color: the chosen
// row fills with the accent, and text the table colors itself stays readable
// there.
func (s *State) cell(c *ui.Context, row int, key string) {
	cols := s.tableColumns
	isLast := len(cols) > 0 && key == cols[len(cols)-1].ID
	if !isLast {
		s.cellContent(c, row, key)
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
		s.cellContent(c, row, key)
		ui.Spacer(c)
		ui.Text(c, "⋯").FontSize(12).TextColor(t.TextMuted).Padding(0, 4).
			Label("Row actions").Tooltip(s.tr("Row actions")).
			Menu(func(m *ui.Menu) {
				s.chooseRow(row)
				s.rowMenu(m, row)
			})
	})
}

func (s *State) cellContent(c *ui.Context, row int, key string) {
	value := s.shown[row].Value(key)
	switch key {
	case model.KeyDeviceHealth:
		if value == "" {
			return
		}
		ui.Text(c, value).FontSize(12).TextColor(c.Theme().Warning).SingleLine().Tooltip(value)
	case model.KeyStatus:
		t := c.Theme()
		bg, fg := statusPillColors(t, value)
		textColor := fg
		if fg == t.TextMuted {
			textColor = t.Text
		}
		ui.Row(c).Gap(5).AlignItems(ui.Center).Padding(1, 7).Radius(999).
			Background(bg).Children(func() {
			ui.Text(c, "●").FontSize(7).TextColor(fg)
			ui.Text(c, value).FontSize(11).TextColor(textColor).SingleLine()
		})
	case model.KeyName:
		// The marker is drawn on every row, transparent unless the row is the
		// chosen one, so that choosing a row moves no cell: the names keep one
		// left edge whether or not one of them is chosen.
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			bar := ui.Box(c).Width(2).Height(15).Radius(1)
			if row == s.rowIdx {
				bar.Background(s.selectionMark)
			}
			ui.Text(c, value).FontSize(12).FontWeight(550).SingleLine()
		})
	case model.KeyCPU:
		if u, ok := s.liveUsageForRow(s.shown[row], s.kind); ok {
			ui.Text(c, formatCPUUsageCompact(u.CPUMillis)).FontSize(12).SingleLine()
			return
		}
		ui.Text(c, "—").FontSize(12).TextColor(c.Theme().TextMuted).SingleLine()
	case model.KeyMemory:
		if u, ok := s.liveUsageForRow(s.shown[row], s.kind); ok {
			ui.Text(c, formatMemUsageCompact(u.MemBytes)).FontSize(12).SingleLine()
			return
		}
		ui.Text(c, "—").FontSize(12).TextColor(c.Theme().TextMuted).SingleLine()
	default:
		ui.Text(c, value).FontSize(12).SingleLine()
	}
}

// note fills the body with a title and an explanation, as an empty state does.
func (s *State) note(c *ui.Context, title, detail string) {
	s.noteWith(c, title, detail, "", nil)
}

// noteWith is note with the button that leaves the emptiness, for the places
// where there is one: a title, why it is empty, and what a person can do about
// it read as one sentence rather than as an error.
func (s *State) noteWith(c *ui.Context, title, detail, action string, run func()) {
	t := c.Theme()
	ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(12).Padding(40).Children(func() {
		ui.Column(c).AlignItems(ui.Center).Gap(6).MaxWidth(560).Children(func() {
			ui.Text(c, title).FontSize(15).Bold().TextColor(t.Text)
			ui.Text(c, detail).FontSize(12.5).TextColor(t.TextMuted)
		})
		if action != "" && run != nil && ui.Button(c, action).Clicked() {
			run()
		}
	})
}

// connectError shows why a cluster did not answer, and a way to try again.
func (s *State) connectError(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Padding(40).Children(func() {
		ui.Text(c, "Could not reach "+s.active).FontSize(14).Bold().TextColor(t.Danger)
		ui.Text(c, s.connErr).FontSize(12).TextColor(t.TextMuted).MaxWidth(560)
		ui.Text(c, "F5 starts the connection over.").FontSize(11).TextColor(t.TextMuted)
		if ui.Button(c, "Try again").Clicked() {
			s.connect(s.active)
		}
	})
}

// statusBar is the thin line at the bottom: connection state and counts.
func (s *State) statusBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(4, 12).Gap(8).AlignItems(ui.Center).Background(t.Surface).Children(func() {
		// The connection state is a badge: a dot and its word on a pill, so that
		// live, syncing and offline read at a glance along the bottom edge.
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(2, 8).Radius(999).
			Background(subtleSurface(t)).Children(func() {
			ui.Text(c, "●").FontSize(7).TextColor(phaseColor(t, s.phase))
			ui.Text(c, s.tr(s.phaseName())).FontSize(10).TextColor(t.Text).SingleLine()
		})
		line := s.contextName() + " · " + s.trKind(s.kind)
		if s.phase == phaseLive {
			line += fmt.Sprintf(" · %d %s", len(s.rows), strings.ToLower(s.trKind(s.kind)))
		}
		ui.Text(c, line).FontSize(11).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		ui.Text(c, s.status).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

// phaseName is the connection state as the status bar says it: the stage the
// connection is really in, rather than "connecting" for as long as it takes.
func (s *State) phaseName() string {
	switch s.phase {
	case phaseConnecting:
		// The dial, the namespace list and the informers started are one step in
		// client-go's Connect: the window says how long it has been on it rather
		// than inventing stages it cannot see.
		if waited := time.Since(s.connectingAt); waited >= time.Second {
			return fmt.Sprintf("connecting %ds", int(waited.Seconds()))
		}
		return "connecting"
	case phaseLive:
		if !s.synced() {
			// The connection is up; the cache is still listing.
			return "syncing"
		}
		return "live"
	case phaseError:
		return "offline"
	default:
		if s.disconnected {
			return "disconnected"
		}
		return "no cluster"
	}
}

// contextName is the active context, even before it answers.
func (s *State) contextName() string {
	if s.active == "" {
		return "no context"
	}
	return s.active
}

// ── The detail panel ─────────────────────────────────────────────────────

// detailPanel shows the chosen object: its headline state, an overview of it
// and its YAML.
func (s *State) detailPanel(c *ui.Context) {
	t := c.Theme()
	detail := s.detail
	if detail == nil {
		return
	}
	ui.Column(c).Width(s.drawer).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		ui.Row(c).Padding(10, 12, 4, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, detail.Name).FontSize(14).Bold().Grow(1).SingleLine()
			if ui.Button(c, "×").Width(26).Shrink(0).Tooltip("Close").Clicked() {
				s.closeDetail()
			}
		})
		ui.Row(c).Padding(0, 12, 4, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "●").FontSize(8).TextColor(statusColor(t, detail.Status))
			ui.Text(c, detail.Kind).FontSize(11).TextColor(t.TextMuted).SingleLine()
			ui.Text(c, detail.Status).FontSize(12).SingleLine()
			if detail.Namespace != "" {
				ui.Text(c, detail.Namespace).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
			ui.Spacer(c)
			ui.Text(c, detail.Age).FontSize(11).TextColor(t.TextMuted)
		})
		s.actionButtons(c)
		// An application is a group, not one object: its panel is the instance
		// and the workloads in it, with no YAML to edit.
		if detail.Kind == "Application" {
			ui.Tabs(c, &s.detailTab, s.tr("Overview"))
			ui.Divider(c)
			s.overview(c)
			return
		}
		// The metrics page is the third: the first two keep their places, so a
		// test and a habit that point at YAML point at the same page. Object
		// events sit at the end for Kubernetes objects.
		tabs, eventsTab, manifestTab, routesTab := s.detailTabPlan()
		hasMetrics := false
		if _, _, _, ok := s.metricsFor(); ok {
			hasMetrics = true
		}
		ui.Tabs(c, &s.detailTab, tabs...)
		ui.Divider(c)
		switch {
		case s.detailTab == 1:
			s.yamlTab(c)
		case hasMetrics && s.detailTab == metricsTab:
			s.metricsTab(c)
		case eventsTab >= 0 && s.detailTab == eventsTab:
			s.detailEventsTab(c)
		case manifestTab >= 0 && s.detailTab == manifestTab:
			s.manifestTab(c)
		case routesTab >= 0 && s.detailTab == routesTab:
			s.serviceRoutesTab(c)
		default:
			s.overview(c)
		}
	})
}

// overview lists the object's fields, its containers and conditions (a pod's
// own) and its labels. The fields sit in a grid of two, each label over its
// value; a container is a card of its own, because a running image and the
// restarts it has taken are one thing to read together.
func (s *State) overview(c *ui.Context) {
	detail := s.detail
	if detail == nil {
		return
	}
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 14, 14, 14).Gap(6).Children(func() {
			fields := append([]model.Label{}, detail.Fields...)
			if u, ok := s.liveUsageForRow(model.Row{Namespace: detail.Namespace, Name: detail.Name}, s.kind); ok {
				fields = append(fields,
					model.Label{Name: s.tr("Live CPU"), Value: formatCPUUsageCompact(u.CPUMillis)},
					model.Label{Name: s.tr("Live Memory"), Value: formatMemUsageCompact(u.MemBytes)},
				)
			}
			fields = append(fields, model.Label{Name: s.tr("Created"), Value: detail.Created.Format("2006-01-02 15:04:05")})
			s.fields(c, fields)

			if detail.Kind == "Application" {
				s.applicationResources(c)
			}

			s.detailNodeCapacity(c, detail)

			if len(detail.Links) > 0 {
				s.section(c, s.tr("RELATED"))
				s.detailLinks(c, detail.Links)
			}

			if detail.ReleaseNotes != "" {
				s.section(c, s.tr("RELEASE NOTES"))
				ui.Text(c, detail.ReleaseNotes).Font("monospace").FontSize(10.5).
					Padding(8, 10).Radius(6).Border(1, t.Border).Background(t.Background)
			}

			s.detailRelatedPodsSection(c, detail)

			if detail.Kind == "Node" {
				s.detailTaintsSection(c, detail)
			}

			if len(detail.Scheduling) > 0 {
				s.section(c, s.tr("SCHEDULING"))
				s.fields(c, detail.Scheduling)
			}

			if len(detail.Tolerations) > 0 {
				s.section(c, s.tr("TOLERATIONS"))
				for _, tol := range detail.Tolerations {
					ui.Text(c, tol).Font("monospace").FontSize(10.5).TextColor(t.TextMuted)
				}
			}

			if len(detail.IngressRules) > 0 {
				s.detailIngressRulesSection(c, detail)
			}

			if len(detail.NetworkPolicyRules) > 0 {
				s.section(c, s.tr("RULES"))
				for _, r := range detail.NetworkPolicyRules {
					ui.Text(c, r).Font("monospace").FontSize(10.5).TextColor(t.TextMuted).
						Padding(4, 8).Radius(5).Background(subtleSurface(t))
				}
			}

			if len(detail.PolicyRules) > 0 {
				s.detailPolicyRulesSection(c, detail)
			}

			if detail.Kind == "Secret" || len(detail.SecretData) > 0 {
				s.dataSectionHeader(c, true)
				s.secretDataCards(c, detail)
			}

			if detail.Kind == "ConfigMap" || len(detail.ConfigData) > 0 {
				s.dataSectionHeader(c, false)
				s.configDataCards(c, detail.ConfigData)
			}

			if len(detail.Ports) > 0 {
				s.section(c, s.tr("PORTS"))
				for _, port := range detail.Ports {
					s.detailPortRow(c, detail, port)
				}
			}

			if len(detail.Containers) > 0 {
				s.section(c, s.tr("CONTAINERS"))
				for _, container := range detail.Containers {
					s.containerCard(c, detail.Namespace, container)
				}
			}

			if len(detail.Volumes) > 0 {
				s.section(c, s.tr("VOLUMES"))
				for _, vol := range detail.Volumes {
					s.detailVolumeRow(c, detail.Namespace, vol)
				}
			}

			s.detailPodClaims(c)
			s.detailNodeDevices(c)
			if detail.Kind == "ResourceClaim" {
				s.detailDRADevices(c, "ALLOCATION", detail.DRADevices)
			}
			if detail.Kind == "ResourceSlice" {
				s.detailDRADevices(c, "DEVICES", detail.DRADevices)
			}

			if len(detail.Conditions) > 0 {
				s.section(c, s.tr("CONDITIONS"))
				for _, condition := range detail.Conditions {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(1, 0).Children(func() {
						ui.Text(c, "●").FontSize(8).TextColor(conditionColor(t, condition.Status))
						ui.Text(c, condition.Type).FontSize(12).Grow(1).SingleLine()
						ui.Text(c, condition.Status).FontSize(11).TextColor(t.TextMuted)
						if condition.Reason != "" {
							ui.Text(c, condition.Reason).FontSize(11).TextColor(t.TextMuted).SingleLine()
						}
					})
				}
			}

			if len(detail.Labels) > 0 {
				s.section(c, s.tr("LABELS"))
				for _, label := range detail.Labels {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, label.Name).Font("monospace").FontSize(10.5).TextColor(t.TextMuted).SingleLine()
						ui.Text(c, "=").FontSize(10.5).TextColor(t.TextMuted)
						ui.Text(c, label.Value).Font("monospace").FontSize(10.5).SingleLine()
					})
				}
			}

			if len(detail.Annotations) > 0 {
				s.detailAnnotationsSection(c, detail)
			}
		})
	})
}

// fields lays labels and values two to a row, each label over its value: a
// label beside its value keeps neither readable once a value wraps. The rows
// keep a gap of their own, and the cells one wider than the page's sections, so
// that a grid of eight fields reads as four pairs rather than as one block.
func (s *State) fields(c *ui.Context, fields []model.Label) {
	ui.Column(c).Gap(10).Children(func() {
		for i := 0; i < len(fields); i += 2 {
			row := i
			ui.Row(c).Gap(18).AlignItems(ui.Start).FillWidth().Children(func() {
				s.fieldCell(c, fields[row])
				if row+1 < len(fields) {
					s.fieldCell(c, fields[row+1])
					return
				}
				ui.Box(c).Grow(1)
			})
		}
	})
}

// fieldCell is one label over its value.
func (s *State) fieldCell(c *ui.Context, field model.Label) {
	t := c.Theme()
	ui.Column(c).Grow(1).Gap(3).Children(func() {
		ui.Text(c, field.Name).FontSize(10).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, field.Value).FontSize(12)
	})
}

// containerCard draws one container as a card: its name and readiness, the
// image it runs, and where it is in its life.
func (s *State) detailPortRow(c *ui.Context, detail *model.Detail, port model.PortDetail) {
	t := c.Theme()
	proto := port.Protocol
	if proto == "" {
		proto = "TCP"
	}
	ui.Row(c).Gap(8).Padding(5, 8).Radius(6).Border(1, t.Border).Background(t.Background).
		AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, fmt.Sprintf("%d/%s", port.Port, proto)).Font("monospace").FontSize(11.5).Bold().SingleLine()
		if port.Name != "" {
			ui.Text(c, port.Name).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
		if port.Target != "" {
			ui.Text(c, "→ "+port.Target).Font("monospace").FontSize(10.5).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)
		if proto == "TCP" && (detail.Kind == "Pod" || detail.Kind == "Service") {
			if ui.Button(c, "Forward").Tooltip("Forward this port to localhost").Clicked() {
				s.forwardDetailPort(detail, port)
			}
		}
	})
}

func (s *State) containerCard(c *ui.Context, namespace string, container model.ContainerDetail) {
	t := c.Theme()
	ui.Column(c).Gap(3).Padding(8, 10).Radius(6).Border(1, t.Border).
		Background(t.Background).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			dot := t.Warning
			if container.Ready {
				dot = t.Success
			}
			ui.Text(c, "●").FontSize(8).TextColor(dot)
			ui.Text(c, container.Name).FontSize(12).Bold().Grow(1).SingleLine()
			if container.Init {
				ui.Text(c, "init").FontSize(9.5).TextColor(t.TextMuted).
					Padding(1, 5).Radius(999).Background(subtleSurface(t)).SingleLine()
			}
			if container.Restarts > 0 {
				ui.Text(c, fmt.Sprintf("%d restarts", container.Restarts)).FontSize(10).
					TextColor(t.Warning).Padding(1, 6).Radius(999).
					Border(1, t.Warning.Alpha(0.4)).SingleLine()
			}
		})
		ui.Text(c, container.Image).Font("monospace").FontSize(10.5).
			TextColor(t.TextMuted).SingleLine()
		if container.State != "" {
			ui.Text(c, container.State).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
		if len(container.Mounts) > 0 {
			ui.Text(c, "MOUNTS").FontSize(9.5).Bold().TextColor(t.TextMuted).Padding(4, 0, 0, 0)
			for _, m := range container.Mounts {
				ro := ""
				if m.ReadOnly {
					ro = " (ro)"
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, m.MountPath+ro).Font("monospace").FontSize(10).Grow(1).SingleLine()
					ui.Text(c, m.Name).FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
			}
		}
		if len(container.EnvRefs) > 0 {
			ui.Text(c, "ENV").FontSize(9.5).Bold().TextColor(t.TextMuted).Padding(4, 0, 0, 0)
			limit := min(len(container.EnvRefs), 12)
			for _, env := range container.EnvRefs[:limit] {
				e := env
				if e.Kind != "" && e.RefName != "" {
					row := ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().
						Tooltip("Open " + e.Kind + " " + e.RefName)
					row.Children(func() {
						ui.Text(c, e.Name).Font("monospace").FontSize(10).TextColor(t.TextMuted).SingleLine()
						ui.Text(c, e.Source).Font("monospace").FontSize(10).TextColor(t.Accent).Grow(1).SingleLine()
					})
					if row.Clicked() {
						s.openLinkedObject(model.Link{Kind: e.Kind, Namespace: namespace, Name: e.RefName})
					}
				} else {
					ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
						ui.Text(c, e.Name).Font("monospace").FontSize(10).TextColor(t.TextMuted).SingleLine()
						ui.Text(c, e.Source).Font("monospace").FontSize(10).Grow(1).SingleLine()
					})
				}
			}
			if len(container.EnvRefs) > limit {
				ui.Text(c, fmt.Sprintf("+%d more env entries (see YAML)", len(container.EnvRefs)-limit)).
					FontSize(10).TextColor(t.TextMuted)
			}
		}
		if len(container.Probes) > 0 {
			ui.Text(c, s.tr("PROBES")).FontSize(9.5).Bold().TextColor(t.TextMuted).Padding(4, 0, 0, 0)
			for _, probe := range container.Probes {
				ui.Text(c, probe).Font("monospace").FontSize(10).TextColor(t.TextMuted)
			}
		}
	})
}

func (s *State) dataSectionHeader(c *ui.Context, isSecret bool) {
	ui.Row(c).Padding(12, 0, 2, 0).AlignItems(ui.Center).FillWidth().Children(func() {
		t := c.Theme()
		ui.Text(c, s.tr("DATA")).FontSize(10).Bold().LetterSpacing(0.8).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, s.tr("+ Add key")).Clicked() {
			s.askAddData(isSecret)
		}
	})
}

func (s *State) detailTaintsSection(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	ui.Row(c).Padding(12, 0, 2, 0).AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, fmt.Sprintf("%s (%d)", s.tr("TAINTS"), len(detail.Taints))).FontSize(10).Bold().
			LetterSpacing(0.8).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, s.tr("Edit taints…")).Clicked() {
			s.askEditTaints()
		}
	})
	if len(detail.Taints) == 0 {
		ui.Text(c, s.tr("No taints configured.")).FontSize(11).TextColor(t.TextMuted)
		return
	}
	for _, taint := range detail.Taints {
		ui.Row(c).Gap(6).Padding(4, 8).Radius(5).Background(subtleSurface(t)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, formatTaintLine(taint)).Font("monospace").FontSize(10.5).Grow(1).SingleLine()
		})
	}
}

func (s *State) detailIngressRulesSection(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	s.section(c, s.tr("RULES"))
	ui.Column(c).Gap(4).FillWidth().Children(func() {
		for _, r := range detail.IngressRules {
			rule := r
			row := ui.Row(c).Gap(6).Padding(5, 8).Radius(5).Background(subtleSurface(t)).AlignItems(ui.Center).FillWidth()
			if rule.ServiceName != "" {
				row.Tooltip("Open Service " + rule.ServiceName)
			}
			row.Children(func() {
				ui.Column(c).Gap(1).Grow(1).Children(func() {
					ui.Text(c, rule.Host+rule.Path).Font("monospace").FontSize(11).Bold().SingleLine()
					ui.Text(c, rule.PathType+" → "+rule.Backend).Font("monospace").FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
				if rule.ServiceName != "" {
					ui.Text(c, "→").FontSize(11).TextColor(t.TextMuted)
				}
			})
			if rule.ServiceName != "" && row.Clicked() {
				s.openLinkedObject(model.Link{Kind: "Service", Namespace: detail.Namespace, Name: rule.ServiceName})
			}
		}
	})
}

func (s *State) detailPolicyRulesSection(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	s.section(c, s.tr("RULES"))
	ui.Column(c).Gap(4).FillWidth().Children(func() {
		for _, rule := range detail.PolicyRules {
			ui.Column(c).Gap(2).Padding(6, 8).Radius(5).Border(1, t.Border).Background(t.Background).FillWidth().Children(func() {
				ui.Text(c, rule.Verbs).Font("monospace").FontSize(11).Bold()
				ui.Text(c, rule.APIGroups+" / "+rule.Resources).Font("monospace").FontSize(10.5).TextColor(t.TextMuted)
				if rule.ResourceNames != "" {
					ui.Text(c, "names: "+rule.ResourceNames).Font("monospace").FontSize(10).TextColor(t.TextMuted)
				}
			})
		}
	})
}

func (s *State) detailAnnotationsSection(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	key := detail.Kind + "/" + detail.Namespace + "/" + detail.Name
	expanded := len(detail.Annotations) <= 3 || s.annotationsExpanded[key]
	ui.Row(c).Padding(12, 0, 2, 0).AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, fmt.Sprintf("%s (%d)", s.tr("ANNOTATIONS"), len(detail.Annotations))).
			FontSize(10).Bold().LetterSpacing(0.8).TextColor(t.TextMuted).Grow(1)
		if len(detail.Annotations) > 3 {
			label := "Show"
			if expanded {
				label = "Hide"
			}
			if ui.Button(c, s.tr(label)).Clicked() {
				if s.annotationsExpanded == nil {
					s.annotationsExpanded = map[string]bool{}
				}
				s.annotationsExpanded[key] = !expanded
			}
		}
	})
	if !expanded {
		return
	}
	for _, ann := range detail.Annotations {
		a := ann
		ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
			ui.Text(c, a.Name).Font("monospace").FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			ui.Text(c, "=").FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c, a.Value).Font("monospace").FontSize(10.5).Grow(1).SingleLine()
		})
	}
}

func (s *State) detailVolumeRow(c *ui.Context, namespace string, vol model.VolumeDetail) {
	t := c.Theme()
	row := ui.Row(c).Gap(8).Padding(5, 8).Radius(5).Background(subtleSurface(t)).
		AlignItems(ui.Center).FillWidth()
	if vol.Kind != "" && vol.RefName != "" {
		row.Tooltip("Open " + vol.Kind + " " + vol.RefName)
	}
	row.Children(func() {
		ui.Text(c, vol.Name).FontSize(11).Bold().Width(110).Shrink(0).SingleLine()
		color := t.TextMuted
		if vol.Kind != "" && vol.RefName != "" {
			color = t.Accent
		}
		ui.Text(c, vol.Source).Font("monospace").FontSize(10.5).TextColor(color).Grow(1).SingleLine()
		if vol.Kind != "" && vol.RefName != "" {
			ui.Text(c, "→").FontSize(11).TextColor(t.TextMuted)
		}
	})
	if vol.Kind != "" && vol.RefName != "" && row.Clicked() {
		s.openLinkedObject(model.Link{Kind: vol.Kind, Namespace: namespace, Name: vol.RefName})
	}
}

// conditionColor colors what a condition says: green for a condition that
// holds, red for one that does not, gray for one that says nothing yet.
func conditionColor(t *ui.Theme, status string) ui.Color {
	switch status {
	case "True":
		return t.Success
	case "False":
		return t.Danger
	}
	return t.TextMuted
}

// section titles a group inside the panel: small, upper case, spaced, so that a
// group reads as a group without a rule of its own.
func (s *State) section(c *ui.Context, title string) {
	t := c.Theme()
	ui.Text(c, title).FontSize(10).Bold().LetterSpacing(0.8).TextColor(t.TextMuted).
		Padding(12, 0, 2, 0)
}

// phaseColor colors the connection dot: green while live, amber while it
// connects, red once it failed.
func phaseColor(t *ui.Theme, p phase) ui.Color {
	switch p {
	case phaseLive:
		return t.Success
	case phaseConnecting:
		return t.Warning
	default:
		return t.Danger
	}
}

// statusColor colors a state the way a status pill would: what works is green,
// what waits is amber, what is done or idle is muted, and anything else is a
// reason to look.
func statusColor(t *ui.Theme, status string) ui.Color {
	switch status {
	case "Running", "Available", "Ready", "Complete", "Succeeded", "Completed", "Normal", "Active", "Bound":
		return t.Success
	case "Pending", "Progressing", "Terminating", "ContainerCreating", "PodInitializing",
		"Warning", "Ready,SchedulingDisabled", "Running,SchedulingDisabled", "Released":
		return t.Warning
	case "Idle", "Suspended", "Unknown", "ClusterIP", "NodePort", "LoadBalancer", "ExternalName",
		"Opaque", "Retain", "Delete", "Immediate", "WaitForFirstConsumer", "":
		return t.TextMuted
	}
	if strings.HasPrefix(status, "Allocated") {
		return t.Success
	}
	if strings.Contains(status, "/") {
		// Secret types (kubernetes.io/tls, kubernetes.io/service-account-token)
		// and similar qualified identifiers are neutral labels, not errors.
		return t.TextMuted
	}
	// Everything else is a reason to look: CrashLoopBackOff, ImagePullBackOff,
	// Evicted, Error, OOMKilled, NotReady, Unavailable, Failed, Lost…
	return t.Danger
}
