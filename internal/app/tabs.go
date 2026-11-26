package app

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// wireMenus gives a tab's table the menu of the row under the pointer. The
// callback reads s.shown, so it is the menu of the tab drawn: only that one is.
//
// A right click chooses the row before its menu opens, as Finder and Qt do: the
// menu knows what it acts on without the row being clicked twice.
func (s *State) wireMenus(v *viewState) {
	v.rowList.CellMenu = func(m *ui.Menu, row, col int) {
		s.chooseRow(row)
		s.requestFrame()
		s.rowMenu(m, row)
	}
}

// openTab shows kind in the namespace filter nsValue, in the tab that already
// shows it or in a new one. The catalog and the hotbar both lead here: Lens
// opens what a user picks, and so does Kubelens, while a choice that is already
// open just comes to the front instead of opening twice.
func (s *State) openView(kind, nsValue string) {
	if _, ok := s.kindInfo(kind); !ok {
		return
	}
	if nsValue != allNamespaces && !slices.Contains(s.nsOptions, nsValue) {
		// A pin of a namespace the cluster no longer has, or one this
		// credential may not list: the tab opens on every namespace instead.
		nsValue = allNamespaces
	}
	if i := s.findTab(kind, nsValue); i >= 0 {
		s.selectView(i)
		return
	}
	if !s.mayLeaveView() {
		return
	}
	v := newView(kind)
	v.nsValue, v.nsApplied = nsValue, nsValue
	s.views = append(s.views, v)
	s.showView(len(s.views) - 1)
	s.status = "opened " + s.tabLabel(v)
}

// findTab is the index of the tab showing kind in nsValue, -1 when none is.
func (s *State) findTab(kind, nsValue string) int {
	for i, v := range s.views {
		if v.kind == kind && v.nsValue == nsValue {
			return i
		}
	}
	return -1
}

// switchTab brings another tab to the front, when the window may leave the one
// it shows.
func (s *State) selectView(i int) {
	if i < 0 || i >= len(s.views) || i == s.tabIdx {
		return
	}
	if !s.mayLeaveView() {
		return
	}
	s.showView(i)
}

// showTab makes tab i the one the window shows. It asks nothing: its callers
// (openTab, switchTab, closeTab) ask first with maySwitch.
func (s *State) showView(i int) {
	if i < 0 || i >= len(s.views) {
		return
	}
	s.tabIdx = i
	s.viewState = s.views[i]
	s.wireMenus(s.views[i])
	if _, ok := s.kindInfo(s.kind); !ok {
		// A tab the new cluster has no kind for still shows something.
		s.kind = kube.KindPods
		s.sortOrder = defaultSortFor(s.kind)
	}
	s.markKindChosen(s.kind)
	s.pointWatch()
	// The rows the tab kept may be older than the watch behind them: the sort
	// runs again, and the next take fills them in.
	s.rowsDirty = true
	s.requestFrame()
}

// closeTab drops a tab. The window keeps one: closing the last says so rather
// than leaving a window with nothing to show.
func (s *State) closeView(i int) {
	if i < 0 || i >= len(s.views) {
		return
	}
	if len(s.views) == 1 {
		s.status = "the window keeps one tab"
		return
	}
	if !s.mayLeaveView() {
		return
	}
	closing := s.views[i]
	s.views = slices.Delete(s.views, i, i+1)
	if closing == s.viewState {
		// The tab shown went away: the one that took its place comes forward,
		// or the new last one when it was the last tab.
		next := i
		if next >= len(s.views) {
			next = len(s.views) - 1
		}
		s.showView(next)
		return
	}
	// Another tab closed: the one shown keeps its place, at its new index.
	for j, v := range s.views {
		if v == s.viewState {
			s.tabIdx = j
			break
		}
	}
}

// maySwitch reports whether the window may move to another tab: a change the
// user is confirming, checking or writing belongs to the tab it began in, so the
// window stays there until it is done.
func (s *State) mayLeaveView() bool {
	if s.modalOpen || s.creating || s.editing || s.diffOpen || s.applyBusy || s.upgradeOpen || s.historyOpen {
		s.status = "finish the change this tab shows first"
		return false
	}
	return true
}

// pointWatch points the connection at the tab shown: its kind in the namespace
// its filter chose. The watches of the tabs left behind stay in the pool, so
// coming back within its limit fills the table at once.
func (s *State) pointWatch() {
	s.nsApplied = s.nsValue
	s.ns = watchedNamespace(s.nsValue)
	// A Helm tab reads its releases through helm rather than watching the
	// cluster, so the watch of the tab left behind stays where it was, warm.
	if s.kind == kindHelm {
		s.loadHelm(false)
		return
	}
	if s.src == nil {
		return
	}
	if kind, ok := s.kindInfo(s.kind); ok {
		s.src.SetKind(kind.Name)
	}
	s.src.SetNamespace(s.ns)
}

// watchedNamespace is the namespace a filter choice watches, empty for all of
// them.
func watchedNamespace(nsValue string) string {
	if nsValue == allNamespaces {
		return ""
	}
	return nsValue
}

// requestFrame asks for another frame, so a tab that just came forward draws
// what the watch behind it already holds.
func (s *State) requestFrame() {
	if s.wake != nil {
		s.wake()
	}
}

// tabLabel names a tab: the kind it shows and the namespace it watches, or
// cluster for a kind the cluster keeps outside namespaces.
func (s *State) tabLabel(v *viewState) string {
	if kind, ok := s.kindInfo(v.kind); ok && kind.ClusterScoped {
		return v.kind + " · cluster"
	}
	return v.kind + " · " + pinNamespaceLabel(watchedNamespace(v.nsValue))
}

// tabSummary tells what a tab holds, for its tooltip: how many objects it shows
// of how many the watch brought.
func tabSummary(v *viewState) string {
	if len(v.rows) == 0 {
		return "no objects yet"
	}
	return strconv.Itoa(len(v.shown)) + " of " + strconv.Itoa(len(v.rows)) + " shown"
}

// tabBar is the row of tabs over the table: one per open view, the chosen one
// underlined, a way to close it and a way to open another.
func (s *State) viewTabBar(c *ui.Context) {
	t := c.Theme()
	// A click is taken here and applied after the row is built: closing or
	// switching a tab while its own children draw would move what the frame
	// is walking.
	chosen, closing := -1, -1
	ui.Row(c).Padding(3, 8).Gap(2).AlignItems(ui.Center).Background(t.Surface).
		Children(func() {
			for i, v := range s.views {
				if s.viewTabRow(c, i, v, &closing) {
					chosen = i
				}
			}
			if ui.Button(c, "+").Width(24).Shrink(0).
				Tooltip("Open a tab for the kind shown").Clicked() {
				s.openView(s.kind, allNamespaces)
			}
			ui.Spacer(c)
		})
	switch {
	case closing >= 0:
		s.closeView(closing)
	case chosen >= 0:
		s.selectView(chosen)
	}
}

// tabRow draws one tab, and reports whether the row itself was clicked. A click
// on its × writes the tab's index into closing instead, so the tab closes
// rather than comes forward.
func (s *State) viewTabRow(c *ui.Context, i int, v *viewState, closing *int) bool {
	t := c.Theme()
	on := i == s.tabIdx
	closed := false
	row := ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(5, 10).Radius(4).
		Children(func() {
			text := ui.Text(c, s.tabLabel(v)).FontSize(12).SingleLine().
				Tooltip(tabSummary(v))
			if on {
				text.FontWeight(600)
			} else {
				text.TextColor(t.TextMuted)
			}
			// The window keeps one tab, so the only tab shows no ×.
			if len(s.views) > 1 {
				if ui.Text(c, "×").FontSize(11).TextColor(t.TextMuted.Alpha(0.6)).
					Tooltip("Close this tab").Clicked() {
					*closing = i
					closed = true
				}
			}
		})
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !on {
			return
		}
		// The accent line under the chosen tab, as a tab strip draws it.
		inset, height := float32(6), float32(2)
		p.Fill(ui.Rect{X: r.X + inset, Y: r.Y + r.H - height, W: r.W - 2*inset, H: height},
			t.Accent, height/2)
	})
	// A tab's menu closes it or every other one, as a right click closes a tab
	// in the browsers this window is meant to feel like.
	row.ContextMenu(func(m *ui.Menu) { s.tabMenu(m, i) })
	return row.RowClicked() && !closed
}
