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
			ui.Spacer(c)
			// The dock takes the window, or folds away; the tabs stay either
			// way, as the log page asks for 折叠/全屏.
			if ui.Button(c, dockFullLabel(s.dockFull)).Tooltip(dockFullTip(s.dockFull)).Clicked() {
				s.dockFull = !s.dockFull
			}
			if ui.Button(c, "Hide").Tooltip("Hide the dock; the tabs stay (Ctrl+J)").Clicked() {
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

// dockTabRow is one tab: what it reads, and a way to close it. The row reports
// its own click, the ✕ takes its own.
func (s *State) dockTabRow(c *ui.Context, i int, tab dockTab) {
	t := c.Theme()
	background, ink := t.Surface, t.TextMuted
	if i == s.tab {
		background, ink = t.SurfaceHover, t.Text
	}
	row := ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(3, 9).Radius(6).
		Background(background).Children(func() {
		label := tab.tabLabel()
		if s.split {
			// Which pane the object was chosen in, while the window shows two:
			// the dock reads what it was given, whichever pane the window acts
			// on now.
			if sd, ok := tab.(sided); ok && sd.paneSide() != "" {
				label += " · " + sd.paneSide()
			}
		}
		ui.Text(c, label).FontSize(11).TextColor(ink).SingleLine().MaxWidth(280)
		if ui.Text(c, "×").FontSize(11).TextColor(t.TextMuted.Alpha(0.7)).
			Tooltip("Close this tab").Clicked() {
			s.closeTab(i)
		}
	})
	if row.RowClicked() {
		s.tab, s.dockOpen = i, true
	}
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

// hasTab reports whether a tab is still open.
func (s *State) hasTab(tab dockTab) bool {
	for _, open := range s.tabs {
		if open == tab {
			return true
		}
	}
	return false
}

// closeTab stops a tab's stream or program and forgets it.
func (s *State) closeTab(i int) {
	if i < 0 || i >= len(s.tabs) {
		return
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
	s.tabs, s.tab, s.dockOpen, s.dockFull = nil, 0, false, false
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
