package app

import (
	"github.com/egoist/mygo/ui"
)

// tabKeys are the digits Ctrl+1 to Ctrl+9 jump to, in order.
var tabKeys = [...]ui.Key{
	ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5,
	ui.Key6, ui.Key7, ui.Key8, ui.Key9,
}

// shortcuts runs the keys of the window, as docs/UI.md §6.1 lists them. They
// act on the tab shown: the filter field and the logs belong to it.
func (s *State) shortcuts(c *ui.Context) {
	// The welcome page of a first run owns the window until it is answered: the
	// keys of the table behind it act on nothing. Escape answers it the short
	// way, as Skip does.
	if s.onboarding {
		if c.Shortcut(0, ui.KeyEscape) {
			s.skipWelcome()
		}
		return
	}
	// The command palette: Ctrl+K opens it, and while it is open the keys of the
	// window are its own (it asks for the arrows and Enter itself).
	if c.Shortcut(ui.Ctrl, ui.KeyK) {
		if s.paletteOpen {
			s.closePalette()
		} else {
			s.openPalette()
		}
		return
	}
	if s.paletteOpen {
		return
	}
	if c.Shortcut(ui.Ctrl, ui.KeyB) {
		s.toggleSidebar()
		return
	}
	if c.Shortcut(ui.Alt, ui.KeyLeft) {
		s.goBack()
		return
	}
	if c.Shortcut(ui.Alt, ui.KeyRight) {
		s.goForward()
		return
	}
	// F5 starts the connection over: the watch that stopped and the list that
	// failed both look like an empty table until it does.
	if c.Shortcut(0, ui.KeyF5) {
		s.reconnect()
		return
	}
	// The split: Ctrl+\ opens the second pane or puts both panes back into one,
	// and Ctrl+Shift+1/2 choose the pane the window acts on.
	if c.Shortcut(ui.Ctrl, ui.KeyBackslash) {
		s.toggleSplit()
		return
	}
	if c.Shortcut(ui.Ctrl|ui.Shift, ui.Key1) {
		s.activatePane(0)
		return
	}
	if c.Shortcut(ui.Ctrl|ui.Shift, ui.Key2) {
		s.activatePane(1)
		return
	}
	// Moving the tab shown to the other pane: the move a drag over that pane's
	// strip makes, for a keyboard.
	if c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyRight) || c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyLeft) {
		s.moveShownTab()
		return
	}
	// The cluster Hotbar: Alt+Up/Down moves the active cluster's slot.
	if c.Shortcut(ui.Alt, ui.KeyUp) {
		s.moveActiveCluster(-1)
		return
	}
	if c.Shortcut(ui.Alt, ui.KeyDown) {
		s.moveActiveCluster(1)
		return
	}
	// Tabs. The Shift variants come first: Ctrl+Shift+Tab is not Ctrl+Tab.
	if c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab) || c.Shortcut(ui.Ctrl, ui.KeyPageUp) {
		s.cycleView(-1)
		return
	}
	if c.Shortcut(ui.Ctrl, ui.KeyTab) || c.Shortcut(ui.Ctrl, ui.KeyPageDown) {
		s.cycleView(1)
		return
	}
	for i, key := range tabKeys {
		if c.Shortcut(ui.Ctrl, key) {
			s.selectView(i)
			return
		}
	}
	if c.Shortcut(ui.Ctrl, ui.KeyW) {
		s.closeView(s.tabIdx)
		return
	}
	if c.Shortcut(ui.Ctrl, ui.KeyT) {
		// The kind of a new tab is the catalog's to say: the keyboard goes
		// there, and a choice opens the tab as a click does. The keyboard can
		// only walk a group that is open, so this walk unfolds the groups for
		// as long as it lasts, without changing what a person folded: the
		// settings keep what the headings were.
		s.focusCatalog = true
		s.catalogWalk = true
		s.status = "choose a resource kind for a new tab"
		return
	}
	// The tab shown: its filter, its logs, and the dock.
	if c.Shortcut(ui.Ctrl, ui.KeyF) {
		s.focusFilter = true
	}
	if c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyL) || c.Shortcut(ui.Ctrl, ui.KeyL) {
		if capsOf(s.kind).AppAggregate {
			s.openApplicationLogs()
		} else {
			s.openLogsSelected()
		}
	}
	// Copying what the log tab shows: the terminal's own keys copy its screen,
	// so this one answers only while a log tab is the dock's tab shown.
	if c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyC) {
		if tab := s.currentLogTab(); tab != nil {
			s.copyLogLines(c, tab)
			return
		}
	}
	if c.Shortcut(ui.Ctrl, ui.KeyJ) {
		s.toggleDock()
	}
	if c.Shortcut(ui.Ctrl, ui.KeyComma) {
		s.openSettings()
		return
	}
	if c.Shortcut(ui.Ctrl, ui.KeyQ) {
		s.requestQuit()
	}
	// The rows chosen past the one current: Escape lets go of them, as the
	// Clear button of the bar does.
	if s.sel.Len() > 0 && c.Shortcut(0, ui.KeyEscape) {
		s.clearChosen()
	}
}

// requestQuit ends the app, when the shell gave the state a way to.
func (s *State) requestQuit() {
	if s.quit == nil {
		return
	}
	s.quit()
}

// cycleView brings the next tab forward, or the last one when delta walks back
// past the first.
func (s *State) cycleView(delta int) {
	if len(s.views) < 2 {
		return
	}
	next := (s.tabIdx + delta + len(s.views)) % len(s.views)
	s.selectView(next)
}
