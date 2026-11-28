package app

import (
	"github.com/egoist/mygo/ui"
)

// dockTab is one tab of the bottom dock: the logs of a container, or a terminal
// in one. A tab lives until it is closed, or the cluster it reads is left.
type dockTab interface {
	// tabLabel names the tab in the dock's row of tabs.
	tabLabel() string
	// draw fills the dock under that row with what the tab shows.
	draw(c *ui.Context, s *State)
	// stop ends what the tab reads or runs, as closing it does.
	stop()
}

// sided is a dock tab that remembers which pane of a split window opened it, so
// the dock says whose object a tab reads while the window shows two panes.
type sided interface {
	paneSide() string
}

// dockView is the bottom dock: a row of tabs over the tab shown. It spans the
// window under the sidebar and the table, so a log is read without leaving the
// pod it belongs to (docs/UI.md §3).
func (s *State) dockView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillHeight().Background(t.Surface).Children(func() {
		ui.Row(c).Padding(4, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			for i, tab := range s.tabs {
				s.dockTabRow(c, i, tab)
			}
			if ui.Button(c, s.tr("+ Shell")).Tooltip("Open a local shell terminal tab").Clicked() {
				s.openLocalTerminal()
			}
			if s.phase == phaseLive {
				if ui.Button(c, s.tr("+ Create")).Tooltip("Open Create resource YAML editor in dock").Clicked() {
					s.openCreate()
				}
			}
			ui.Spacer(c)
			if s.detachWindow != nil && s.currentTab() != nil {
				if ui.Button(c, "↗").Tooltip(s.tr("Pop out tab to independent window")).Clicked() {
					s.detachTab(s.tab)
				}
			}
			// The dock takes the window, or folds away; the tabs stay either
			// way, as the log page asks for 折叠/全屏.
			if ui.Button(c, s.tr(dockFullLabel(s.dockFull))).Tooltip(dockFullTip(s.dockFull)).Clicked() {
				s.dockFull = !s.dockFull
			}
			if ui.Button(c, s.tr("Hide")).Tooltip("Hide the dock; the tabs stay (Ctrl+J)").Clicked() {
				s.dockOpen = false
			}
		})
		ui.Divider(c)
		if tab := s.currentTab(); tab != nil {
			tab.draw(c, s)
		}
	})
}

// dockFullLabel says what the dock's full-window button does next.
func dockFullLabel(full bool) string {
	if full {
		return "Table"
	}
	return "Full"
}

// dockFullTip explains what that button does.
func dockFullTip(full bool) string {
	if full {
		return "Give the table the window back"
	}
	return "The dock takes the window"
}

// dockTabRow is one tab: what it reads, a mark of the pane its object was
// chosen in while the window is split, and a way to close it. The row reports
// its own click, the ✕ takes its own.
func (s *State) dockTabRow(c *ui.Context, i int, tab dockTab) {
	t := c.Theme()
	background, ink := t.Surface, t.TextMuted
	if i == s.tab {
		background, ink = t.SurfaceHover, t.Text
	}
	side := ""
	if s.split {
		if sd, ok := tab.(sided); ok {
			side = sd.paneSide()
		}
	}
	row := ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(3, 9).Radius(6).
		Background(background).Children(func() {
		if side != "" {
			// Which pane the object was chosen in: a dot in that pane's
			// color says it at a glance, and the tooltip says it in words.
			ui.Box(c).Width(6).Height(6).Radius(3).Background(paneColor(t, side)).
				Tooltip("chosen in the " + side + " pane")
		}
		ui.Text(c, tab.tabLabel()).FontSize(11).TextColor(ink).SingleLine().MaxWidth(280)
		if ui.Text(c, "×").FontSize(11).TextColor(t.TextMuted.Alpha(0.7)).
			Tooltip("Close this tab").Clicked() {
			s.closeTab(i)
		}
	})
	if s.detachWindow != nil {
		row.ContextMenu(func(m *ui.Menu) {
			s.menuItem(m, s.tr("Pop out to window"), false, 0, 0, func(*ui.Context) { s.detachTab(i) })
			s.menuItem(m, s.tr("Close"), false, 0, 0, func(*ui.Context) { s.closeTab(i) })
		})
	}
	// A row of the dock is nobody's list row: RowClicked speaks for those, and
	// a plain row reports its own click, which the ✕ takes before the row.
	if row.Clicked() {
		s.tab, s.dockOpen = i, true
		// The tab belongs to a pane: clicking it brings that pane forward, so
		// the window shows the table the log or terminal was opened from.
		if side != "" {
			if pane := paneOfSide(side); pane >= 0 && pane != s.paneActive {
				s.pendingPane = pane
			}
		}
	}
}

// paneColor is the color a pane's mark takes: the accent for the left pane and
// the theme's warning color for the right, so two marks are told apart at a
// glance without reading them.
func paneColor(t *ui.Theme, side string) ui.Color {
	if paneOfSide(side) == 1 {
		return t.Warning
	}
	return t.Accent
}

// paneOfSide is the pane a dock tab's side names, or -1 for one that names none.
func paneOfSide(side string) int {
	switch side {
	case paneName(0):
		return 0
	case paneName(1):
		return 1
	}
	return -1
}

// currentTab is the tab the dock shows.
func (s *State) currentTab() dockTab {
	if s.tab < 0 || s.tab >= len(s.tabs) {
		return nil
	}
	return s.tabs[s.tab]
}

// currentLogTab is the tab shown when it reads logs.
func (s *State) currentLogTab() *logTab {
	tab, _ := s.currentTab().(*logTab)
	return tab
}

// detachedTab tracks a dock tab popped out into its own native window.
type detachedTab struct {
	tab      dockTab
	closeWin func()
}

// hasTab reports whether a tab is still open in the dock or a detached window.
func (s *State) hasTab(tab dockTab) bool {
	for _, open := range s.tabs {
		if open == tab {
			return true
		}
	}
	for _, dt := range s.detachedTabs {
		if dt.tab == tab {
			return true
		}
	}
	return false
}

// eachTab calls fn for every dock tab, whether docked or detached into a window.
func (s *State) eachTab(fn func(dockTab)) {
	for _, tab := range s.tabs {
		fn(tab)
	}
	for _, dt := range s.detachedTabs {
		fn(dt.tab)
	}
}

// closeTab stops a tab's stream or program and forgets it.
func (s *State) closeTab(i int) {
	if i < 0 || i >= len(s.tabs) {
		return
	}
	if _, ok := s.tabs[i].(*createTab); ok {
		s.creating, s.createErr = false, ""
	}
	s.tabs[i].stop()
	s.tabs = append(s.tabs[:i:i], s.tabs[i+1:]...)
	if s.tab >= len(s.tabs) {
		s.tab = len(s.tabs) - 1
	}
	if s.tab < 0 {
		s.tab = 0
	}
	if len(s.tabs) == 0 {
		s.dockOpen, s.dockFull = false, false
	}
}

// closeAllTabs stops every stream, as leaving a cluster or closing the window
// does: the logs and terminals of one cluster are not another's.
func (s *State) closeAllTabs() {
	for _, tab := range s.tabs {
		tab.stop()
	}
	detached := s.detachedTabs
	s.tabs, s.detachedTabs, s.tab, s.dockOpen, s.dockFull = nil, nil, 0, false, false
	for _, dt := range detached {
		dt.tab.stop()
		if dt.closeWin != nil {
			dt.closeWin()
		}
	}
}

// detachTab pops the dock tab at i out into its own independent window without
// stopping its stream or terminal session.
func (s *State) detachTab(i int) {
	if s.detachWindow == nil || i < 0 || i >= len(s.tabs) {
		return
	}
	tab := s.tabs[i]
	if _, ok := tab.(*createTab); ok {
		s.creating, s.createErr = false, ""
	}
	s.tabs = append(s.tabs[:i:i], s.tabs[i+1:]...)
	if s.tab >= len(s.tabs) {
		s.tab = max(len(s.tabs)-1, 0)
	}
	if len(s.tabs) == 0 {
		s.dockOpen, s.dockFull = false, false
	}
	title := "Kubelens · " + tab.tabLabel()
	s.status = "detached " + tab.tabLabel()
	entry := detachedTab{tab: tab}
	s.detachedTabs = append(s.detachedTabs, entry)
	idx := len(s.detachedTabs) - 1
	closeWin := s.detachWindow(title, func(c *ui.Context) {
		c.SetTheme(s.currentTheme(c.Theme().Dark))
		s.themeDark = c.Theme().Dark
		s.flush()
		t := c.Theme()
		ui.Column(c).Fill().Background(t.Background).Children(func() {
			tab.draw(c, s)
		})
	}, func() {
		tab.stop()
		for j, dt := range s.detachedTabs {
			if dt.tab == tab {
				s.detachedTabs = append(s.detachedTabs[:j], s.detachedTabs[j+1:]...)
				break
			}
		}
	})
	if idx < len(s.detachedTabs) && s.detachedTabs[idx].tab == tab {
		s.detachedTabs[idx].closeWin = closeWin
	}
}

// toggleDock shows or hides the dock, as Ctrl+J does.
func (s *State) toggleDock() {
	if s.dockOpen {
		s.dockOpen = false
		return
	}
	if len(s.tabs) == 0 {
		s.status = "no logs or terminals open: Ctrl+Shift+L reads a pod's logs"
		return
	}
	s.dockOpen = true
}

// dockOpenable reports whether the dock has anything to show, which decides
// whether the window lays out a dock at all.
func (s *State) dockOpenable() bool { return s.dockOpen && len(s.tabs) > 0 }

// dockCollapsedTray renders a persistent Lens-style compact dock bar at the bottom
// of the workspace when the dock is collapsed or empty, giving one-click access to
// open a local shell, create a resource, or restore minimized dock tabs.
func (s *State) dockCollapsedTray(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(3, 10).Gap(6).AlignItems(ui.Center).Background(t.Surface).Children(func() {
		for i, tab := range s.tabs {
			s.dockTabRow(c, i, tab)
		}
		if ui.Button(c, s.tr("+ Shell")).Tooltip("Open a local shell terminal tab").Clicked() {
			s.openLocalTerminal()
		}
		if s.phase == phaseLive {
			if ui.Button(c, s.tr("+ Create")).Tooltip("Open Create resource YAML editor in dock").Clicked() {
				s.openCreate()
			}
		}
		ui.Spacer(c)
		if len(s.tabs) > 0 {
			if ui.Button(c, s.tr("Expand")).Tooltip(s.tr("Expand dock") + " (Ctrl+J)").Clicked() {
				s.dockOpen = true
			}
		} else {
			ui.Text(c, s.tr("Dock")+" · Ctrl+J").FontSize(10.5).TextColor(t.TextMuted)
		}
	})
}
