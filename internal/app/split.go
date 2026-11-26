package app

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"
)

// A split window shows two panes side by side, each with its own tabs. The
// pane the window acts on keeps its tabs in State.views and State.tabIdx,
// which the view code reads as the tab shown; the other pane's wait here until
// it takes the window. One tab state is live at a time: drawing the other pane
// swaps its tabs in for the frame and swaps them back afterwards, so the
// hundred places that read s.kind, s.rows and the rest did not have to change.
type paneState struct {
	views  []*viewState
	tabIdx int
}

// otherPane is the pane the window does not act on.
func (s *State) otherPane() int { return 1 - s.paneActive }

// paneTabs is the tab strip of pane i, which the window draws whether the pane
// is the one it acts on or not.
func (s *State) paneTabs(i int) int {
	if i == s.paneActive {
		return len(s.views)
	}
	return len(s.panes[i].views)
}

// drawPane draws pane i. The pane the window acts on draws as it is; the other
// one is drawn with its tabs where the view code reads them, and the active
// pane's put back before the frame goes on. A click in the other pane changes
// that pane's state through the same swap, and notes the pane so the next frame
// makes it the active one: changing the active pane in the middle of a frame
// would leave half of the window drawing one pane and half the other.
func (s *State) drawPane(c *ui.Context, i int) {
	if !s.split || i == s.paneActive {
		s.drawing = i
		s.paneBody(c, i)
		s.drawing = s.paneActive
		return
	}
	s.panes[s.paneActive] = paneState{views: s.views, tabIdx: s.tabIdx}
	s.loadPane(i)
	// The pane reads the cluster itself, outside the watch the window shows:
	// the pool keeps its kind current however often it is looked at.
	s.warmPane(i)
	// The rows this pane holds were brought for its own kind: the filter and
	// the sort of its own run again over them.
	s.refresh()
	s.drawing = i
	wasModal := s.modalBlocking()
	s.paneBody(c, i)
	// A press in this pane opened a dialog or a page: the window acts on this
	// pane from now on, and the dialog it opened is that pane's.
	if !wasModal && s.modalBlocking() {
		s.notePane(i)
	}
	s.panes[i] = paneState{views: s.views, tabIdx: s.tabIdx}
	s.loadPane(s.paneActive)
	s.drawing = s.paneActive
}

// paneBody draws one pane of the window: the tab strip, the filter bar and the
// table of the tab it shows, and the detail panel beside it when that tab keeps
// one open.
func (s *State) paneBody(c *ui.Context, i int) {
	t := c.Theme()
	ui.Column(c).FillWidth().FillHeight().Children(func() {
		if s.split {
			s.paneAccent(c, i)
		}
		if s.split && s.paneReadsElsewhere(i) {
			// The tab strip over the hint, so the pane can be given another
			// kind, and a page that says what it reads rather than a table the
			// watch is not filling.
			ui.Column(c).Fill().Children(func() {
				s.viewTabBar(c)
				ui.Divider(c)
				s.paneHint(c, i)
			})
			return
		}
		if s.detailOpen {
			// The panel keeps its width while the table takes the rest.
			ui.Row(c).Grow(1).Children(func() {
				s.main(c)
				ui.Box(c).Width(1).FillHeight().Background(t.Border)
				s.detailPanel(c)
			})
			return
		}
		s.main(c)
	})
	// A press that put the keyboard in this pane's table says the window acts
	// on this pane: the next frame makes it the active one. A dialog has the
	// window otherwise, and a table that kept the keyboard before it opened
	// says nothing.
	if s.split && s.drawing != s.paneActive && !s.modalBlocking() {
		if s.rowList.FocusWithin(c) || s.paneRowSeen[s.drawing] != s.rowIdx {
			s.paneRowSeen[s.drawing] = s.rowIdx
			s.notePane(s.drawing)
		}
	}
	s.paneRowSeen[s.paneActive] = s.rowIdx
}

// loadPane makes pane i the one the view code reads. It has no side effects on
// the connection: pointWatch and markKindChosen wait for activatePane, which
// runs between frames.
func (s *State) loadPane(i int) {
	views, idx := s.panes[i].views, s.panes[i].tabIdx
	if len(views) == 0 {
		views, idx = newViews(), 0
	}
	if idx < 0 || idx >= len(views) {
		idx = 0
	}
	s.views, s.tabIdx = views, idx
	s.viewState = s.views[s.tabIdx]
	s.wireMenus(s.viewState)
}

// notePane asks for pane i to take the window. A click that lands in the pane
// the window does not act on changes that pane's state, and this is how the
// click says which pane it landed in.
func (s *State) notePane(i int) {
	if !s.split || i < 0 || i > 1 || i == s.paneActive || s.pendingPane == i {
		return
	}
	s.pendingPane = i
}

// applyPendingPane makes the pane a press landed in the one the window acts on.
// It asks nothing: a press cannot land in a pane while a dialog has the window.
func (s *State) applyPendingPane() {
	i := s.pendingPane
	s.pendingPane = -1
	if i >= 0 && s.split && i != s.paneActive {
		s.switchPane(i)
	}
}

// switchPane makes pane i the one the window acts on, and points the watch at
// what it shows.
func (s *State) switchPane(i int) {
	s.panes[s.paneActive] = paneState{views: s.views, tabIdx: s.tabIdx}
	s.paneActive = i
	s.loadPane(i)
	s.showView(s.tabIdx)
	s.status = "the " + paneName(i) + " pane"
}

// activatePane makes pane i the one the window acts on when the window is free
// to move.
func (s *State) activatePane(i int) {
	if !s.split || i < 0 || i > 1 || i == s.paneActive {
		return
	}
	if !s.mayLeaveView() {
		return
	}
	s.switchPane(i)
}

// modalBlocking reports whether a dialog, a page or a write has the window: a
// pane cannot take it while one does.
func (s *State) modalBlocking() bool {
	return s.modalOpen || s.creating || s.editing || s.diffOpen || s.applyBusy || s.upgradeOpen || s.historyOpen
}

// paneName names a pane the way the window says it: the pane the keyboard and
// the shortcuts act on is the only one called that, so the names say where a
// person looks rather than left and right.
func paneName(i int) string {
	if i == 0 {
		return "left"
	}
	return "right"
}

// toggleSplit opens the second pane, or closes it into the first.
func (s *State) toggleSplit() {
	if s.split {
		s.closeSplit()
		return
	}
	if !s.mayLeaveView() {
		return
	}
	// The pane on the right starts on a tab of its own, the kind the window
	// shows, so it is useful at once rather than empty: the rows the window
	// already holds are that kind's.
	v := newView(s.kind)
	v.nsValue, v.nsApplied = s.nsValue, s.nsValue
	v.rows, v.rowsDirty = s.rows, true
	s.wireMenus(v)
	s.panes[1] = paneState{views: []*viewState{v}, tabIdx: 0}
	s.paneRowSeen[1] = -1
	s.split = true
	if !(s.splitPct > 0) {
		s.splitPct = 50
	}
	s.status = "split: the same kind on both sides, pick another for the right"
	s.saveSplit()
	s.requestFrame()
}

// closeSplit puts the tabs of both panes in the first one. No tab is lost, and
// a tab the other pane showed the same kind and namespace of is the one the
// first pane already has.
func (s *State) closeSplit() {
	if !s.split {
		return
	}
	if !s.mayLeaveView() {
		return
	}
	other := s.otherPane()
	if s.paneActive != 0 {
		// The right pane is the one the window acts on: its tabs are the
		// window's, and the left pane's wait here.
		s.panes[s.paneActive] = paneState{views: s.views, tabIdx: s.tabIdx}
		other = s.paneActive
		s.paneActive = 0
		s.loadPane(0)
	}
	kept := 0
	for _, v := range s.panes[other].views {
		if s.findTab(v.kind, v.nsValue) >= 0 && s.views[s.findTab(v.kind, v.nsValue)] != v {
			continue
		}
		s.views = append(s.views, v)
		s.wireMenus(v)
		kept++
	}
	s.split = false
	s.panes[1] = paneState{}
	s.paneRowSeen = [2]int{-1, -1}
	s.paneActive = 0
	s.showView(s.tabIdx)
	if kept > 0 {
		s.status = "unsplit: " + strconv.Itoa(kept) + " tab(s) moved to the left"
	} else {
		s.status = "unsplit"
	}
	s.saveSplit()
}

// saveSplit keeps whether the window is split and where the divider is.
func (s *State) saveSplit() {
	s.lastSplitPct = s.splitPct
	s.persist()
}

// restoreSplit opens the second pane a run was left with. It runs once, after
// the settings are read.
func (s *State) restoreSplit() {
	if !s.split {
		return
	}
	v := newView(s.kind)
	v.nsValue, v.nsApplied = s.nsValue, s.nsValue
	s.wireMenus(v)
	s.panes[1] = paneState{views: []*viewState{v}, tabIdx: 0}
	s.paneRowSeen = [2]int{-1, -1}
	s.paneActive = 0
	s.loadPane(0)
}

// noteShare keeps the share the divider was dragged to: the store writes it in
// the background, and a drag writes only when the share moved far enough to
// matter.
func (s *State) noteShare() {
	if s.split && math.Abs(float64(s.splitPct-s.lastSplitPct)) >= 1 {
		s.lastSplitPct = s.splitPct
		s.persist()
	}
}

// paneSide names the pane a dock tab belongs to while the window is split, so
// the dock says which pane the object a tab reads was chosen in.
func (s *State) paneSide() string {
	if !s.split {
		return ""
	}
	return paneName(s.paneActive)
}

// noteTableWidth measures the room the table of the pane being drawn has: the
// window's own width when it is not split, else that pane's share of what the
// split has, less the detail panel when one is open. A split pane chooses its
// columns from this (columnBudget): half a window is not room for a table sized
// for a whole one.
func (s *State) noteTableWidth(c *ui.Context) {
	if !s.split {
		s.tableWidth = 0
		return
	}
	w, _ := c.Size()
	// The split is the rest of the body: the sidebar takes its width and the
	// divider one DIP, and the split's own divider one more.
	w -= sidebarWidth + 2
	share := s.splitPct / 100
	if share <= 0 || share >= 1 {
		share = 0.5
	}
	if s.drawing == 0 {
		w *= share
	} else {
		w *= 1 - share
	}
	if s.detailOpen {
		w -= s.drawer + 1
	}
	s.tableWidth = max(w, 0)
}

// paneAccent is the line over the pane the window acts on, drawn while the
// window is split so both panes are told apart without reading their tabs.
func (s *State) paneAccent(c *ui.Context, i int) {
	t := c.Theme()
	line := t.Background
	if i == s.paneActive {
		line = t.Accent
	}
	ui.Box(c).Height(2).Background(line)
}

// mirrorRows gives the pane the window does not act on the rows the watch just
// brought, when it shows the same kind and namespace: two panes on one resource
// are one watch and one answer, not two.
func (s *State) mirrorRows() {
	if !s.split {
		return
	}
	for i := range s.panes {
		if i == s.paneActive {
			continue
		}
		for _, v := range s.panes[i].views {
			if v.kind == s.kind && v.nsValue == s.nsValue {
				v.rows, v.rowsDirty = s.rows, true
			}
		}
	}
}

// paneReadsElsewhere reports whether pane i shows a page whose rows the window
// read for the pane it acts on rather than for this one.
//
// The cluster's own metrics page reads the whole cluster: its numbers are the
// same on either side of the divider, so it shows in both. A Helm table is the
// releases of one namespace, read for the pane the window acts on: the other
// pane shows them only when it watches that same namespace, and says why
// otherwise (paneHint).
func (s *State) paneReadsElsewhere(i int) bool {
	if i == s.paneActive || !s.split {
		return false
	}
	st := s.panes[i]
	if len(st.views) == 0 || st.tabIdx < 0 || st.tabIdx >= len(st.views) {
		return true
	}
	v := st.views[st.tabIdx]
	if v.kind != kindHelm {
		return false
	}
	return !s.helmReady || s.helmListedFor != watchedNamespace(v.nsValue)
}

// warmPane keeps the pane the window does not act on reading the cluster: its
// kind in its namespace, through a watch of the pool rather than the one the
// window shows.
func (s *State) warmPane(i int) {
	if !s.split || i == s.paneActive || s.src == nil {
		return
	}
	st := s.panes[i]
	if len(st.views) == 0 || st.tabIdx < 0 || st.tabIdx >= len(st.views) {
		return
	}
	v := st.views[st.tabIdx]
	switch v.kind {
	case kindHelm, kindClusterMetrics:
		return
	}
	ns := watchedNamespace(v.nsValue)
	if !s.src.Warm(v.kind, ns) {
		return
	}
	if rows, changed := s.src.TakeOf(v.kind, ns); changed {
		v.rows, v.rowsDirty = rows, true
	}
}

// paneHint draws the page of a pane whose tab reads what the window read for
// the other pane: a Helm table of another namespace, say. It says what the tab
// is, why it reads nothing here and how to make it read: a click, or the key
// that takes this pane, rather than an empty table claiming the cluster has
// nothing.
func (s *State) paneHint(c *ui.Context, i int) {
	t := c.Theme()
	st := s.panes[i]
	if len(st.views) == 0 || st.tabIdx < 0 || st.tabIdx >= len(st.views) {
		return
	}
	v := st.views[st.tabIdx]
	label := s.tabLabel(v)
	reason := "This pane reads the cluster once it takes the window."
	if v.kind == kindHelm {
		reason = "Helm releases are read for the pane the window acts on, and this one watches another namespace."
	}
	key := "Ctrl+Shift+" + strconv.Itoa(i+1)
	ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Gap(6).
		Padding(24, 24).Children(func() {
		ui.Text(c, label).FontSize(13).Bold()
		ui.Text(c, reason).FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Take this pane").FontSize(11).TextColor(t.TextMuted)
			if ui.Button(c, key).Clicked() {
				s.notePane(i)
			}
		})
	})
}
