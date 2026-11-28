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
	prevKind, prevNS := s.kind, s.nsValue
	v := newView(kind)
	v.nsValue, v.nsApplied = nsValue, nsValue
	s.views = append(s.views, v)
	s.showView(len(s.views) - 1)
	s.recordNav(prevKind, prevNS)
	s.status = "opened " + s.tabLabel(v)
}

const maxNavHistory = 50

func (s *State) recordNav(prevKind, prevNS string) {
	if s.navigating || prevKind == "" || (prevKind == s.kind && prevNS == s.nsValue) {
		return
	}
	entry := navEntry{kind: prevKind, nsValue: prevNS}
	if n := len(s.navBack); n > 0 && s.navBack[n-1] == entry {
		return
	}
	s.navBack = append(s.navBack, entry)
	if len(s.navBack) > maxNavHistory {
		s.navBack = append([]navEntry(nil), s.navBack[len(s.navBack)-maxNavHistory:]...)
	}
	s.navForward = nil
}

func (s *State) canGoBack() bool {
	return len(s.navBack) > 0
}

func (s *State) canGoForward() bool {
	return len(s.navForward) > 0
}

func (s *State) goBack() {
	if len(s.navBack) == 0 || !s.mayLeaveView() {
		return
	}
	target := s.navBack[len(s.navBack)-1]
	s.navBack = s.navBack[:len(s.navBack)-1]
	if s.kind != "" {
		s.navForward = append(s.navForward, navEntry{kind: s.kind, nsValue: s.nsValue})
	}
	s.navigating = true
	s.openView(target.kind, target.nsValue)
	s.navigating = false
}

func (s *State) goForward() {
	if len(s.navForward) == 0 || !s.mayLeaveView() {
		return
	}
	target := s.navForward[len(s.navForward)-1]
	s.navForward = s.navForward[:len(s.navForward)-1]
	if s.kind != "" {
		s.navBack = append(s.navBack, navEntry{kind: s.kind, nsValue: s.nsValue})
	}
	s.navigating = true
	s.openView(target.kind, target.nsValue)
	s.navigating = false
}

func (s *State) toggleSidebar() {
	s.sidebarCollapsed = !s.sidebarCollapsed
	s.persist()
	s.requestFrame()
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
	prevKind, prevNS := s.kind, s.nsValue
	s.showView(i)
	s.recordNav(prevKind, prevNS)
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
	if s.modalOpen || s.editing || s.diffOpen || s.applyBusy || s.upgradeOpen || s.historyOpen {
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
	s.nsMultiApplied = s.nsMultiVer
	s.ns = s.effectiveWatchNamespace()
	// Helm Releases and Charts read via helm CLI rather than watching the cluster.
	if capsOf(s.kind).HelmRelease {
		s.loadHelm(false)
		return
	}
	if s.kind == kindHelmCharts {
		s.loadRepos(false)
		return
	}
	if isNonWatchKind(s.kind) {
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
	ns := watchedNamespace(v.nsValue)
	if ns == "" {
		ns = "all namespaces"
	}
	return v.kind + " · " + ns
}

// tabSummary tells what a tab holds, for its tooltip: how many objects it shows
// of how many the watch brought.
func tabSummary(v *viewState) string {
	if len(v.rows) == 0 {
		return "no objects yet"
	}
	return strconv.Itoa(len(v.shown)) + " of " + strconv.Itoa(len(v.rows)) + " shown"
}

// tabDragIndex is a tab being dragged: the pane it belongs to, and its place in
// that pane's strip. The pane travels with the index because a tab may be let go
// over the other pane's strip, where a bare index would name another tab.
type tabDragIndex struct {
	pane  int
	index int
}

// tabDrag is what the strip saw in one frame: which tab was clicked, which one
// asked to close, which one the pointer presses with the middle button, and
// where a tab dragged over another would land. The strip acts on it once its
// children are built: closing or moving a tab while its own children draw would
// move what the frame is walking.
type tabDrag struct {
	chosen, closing, middle int
	from, to, over          int
	fromPane, toPane        int
}

// newTabDrag is a strip that saw nothing.
func newTabDrag() tabDrag {
	return tabDrag{
		chosen: -1, closing: -1, middle: -1, from: -1, to: -1, over: -1,
		fromPane: -1, toPane: -1,
	}
}

// tabBar is the row of tabs over the table: one per open view, the chosen one
// underlined, a way to close it and a way to open another.
func (s *State) viewTabBar(c *ui.Context) {
	t := c.Theme()
	d := newTabDrag()
	bar := ui.Row(c).Padding(3, 8).Gap(2).AlignItems(ui.Center).Background(t.Surface).
		Children(func() {
			for i, v := range s.views {
				s.viewTabRow(c, i, v, &d)
			}
			if ui.Button(c, "+").Width(24).Shrink(0).
				Tooltip("Open a tab for the kind shown").Clicked() {
				s.notePane(s.drawing)
				s.openView(s.kind, allNamespaces)
			}
			ui.Spacer(c)
		})
	// A tab dragged past the last one goes to the end: the room the strip has
	// left takes the drop the tabs themselves did not.
	if from, ok := ui.Drop[tabDragIndex](bar); ok {
		d.fromPane, d.from = from.pane, from.index
		d.toPane, d.to = s.drawing, len(s.views)
	}
	switch {
	case d.middle >= 0:
		s.notePane(s.drawing)
		s.closeView(d.middle)
	case d.closing >= 0:
		s.notePane(s.drawing)
		s.closeView(d.closing)
	case d.from >= 0 && d.to >= 0:
		if d.fromPane == s.drawing {
			s.notePane(s.drawing)
			s.moveTab(d.from, d.to)
			break
		}
		// A tab let go over the other pane's strip moves between panes. Both
		// panes' tabs are not the ones the view code reads while a frame draws
		// one of them, so the move waits for the frame to end.
		s.pendingMove = &tabMove{fromPane: d.fromPane, from: d.from, toPane: d.toPane, to: d.to}
	case d.chosen >= 0:
		s.notePane(s.drawing)
		s.selectView(d.chosen)
	}
}

// viewTabRow draws one tab, and writes into d what happened to it: a click on
// the row comes forward, a click on its × closes it, a middle press closes it,
// and a tab dragged over another says where it would land. The strip acts once
// the whole row of tabs is built.
func (s *State) viewTabRow(c *ui.Context, i int, v *viewState, d *tabDrag) {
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
					d.closing = i
					closed = true
				}
			}
		})
	// A tab is dragged over the strip to another place, as a browser's is: what
	// is dragged is the tab's own place, and where it lands is the tab it was
	// let go over. A tab dragged to the other pane lands there.
	if from, ok := ui.DragOver[tabDragIndex](row); ok && !(from.pane == s.drawing && from.index == i) {
		d.over = i
	}
	if just, ok := ui.Drop[tabDragIndex](row); ok {
		d.fromPane, d.from = just.pane, just.index
		d.toPane, d.to = s.drawing, i
	}
	if button, ok := row.PressedButton(); ok && button == 2 {
		// The middle button closes the tab, as a browser's tab strip does. The
		// press closes it rather than its release: only a press tells the UI
		// which button it is.
		d.middle = i
	}
	over := d.over == i
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if over {
			// Where the tab dragged would land: a line at this tab's leading
			// edge, which is what the move does.
			p.Fill(ui.Rect{X: r.X - 1, Y: r.Y + 2, W: 2, H: r.H - 4}, t.Accent, 1)
		}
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
	// The row drags itself: a press that moves becomes a drag of this tab, and
	// a press that does not stays the click that brings it forward.
	row.Drag(tabDragIndex{pane: s.drawing, index: i})
	if row.RowClicked() && !closed {
		d.chosen = i
	}
}

// moveTab puts the dragged tab where it was let go: before the tab it was
// dropped on, or at the end when it was dropped past the last one. The tab
// shown stays shown, at its new index.
func (s *State) moveTab(from, to int) {
	if from < 0 || from >= len(s.views) || to < 0 || to > len(s.views) || from == to {
		return
	}
	shown := s.views[s.tabIdx]
	v := s.views[from]
	s.views = slices.Delete(s.views, from, from+1)
	at := to
	if from < to {
		at = to - 1
	}
	if at > len(s.views) {
		at = len(s.views)
	}
	if at == from {
		// The drop changes nothing: a tab let go where it already is stays put.
		return
	}
	s.views = slices.Insert(s.views, at, v)
	for i, tab := range s.views {
		if tab == shown {
			s.tabIdx = i
			break
		}
	}
	s.status = "moved " + s.tabLabel(v)
	s.requestFrame()
}
