// Package shell is the only package that talks to mygo: windows, menus,
// dialogs and the desktop. Views and the data layer stay free of it.
package shell

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/app"
)

// NewMainWindow opens the main window on state, and wires the window to it:
// the watch asks for a frame when it has something new, closing the window hides
// it to the tray, and quitting drops the connection (docs/UI.md §3).
func NewMainWindow(state *app.State) *mygo.Window {
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     "Kubelens",
		Width:     1440,
		Height:    900,
		MinWidth:  900,
		MinHeight: 560,
		StateKey:  "main",
		Content:   ui.View(state.View),
	})
	// Watch events come from a goroutine of its own: the request for a frame
	// hops to the main thread, where the frame will take the rows. Invalidate
	// detached windows too so popped-out logs and terminals stay live.
	state.SetWake(func() {
		mygo.RunOnMain(func() {
			for _, w := range mygo.Windows() {
				if !w.IsDestroyed() {
					w.Invalidate()
				}
			}
			if !win.IsDestroyed() {
				win.Invalidate()
			}
		})
	})
	// The log folder and the crash notification are the desktop's business,
	// which is this package's.
	wireDesktop(state)

	tray := newWindowTray(win, state)
	state.SetQuit(func() { tray.quit(state) })
	win.OnClose(func(e *mygo.CloseEvent) {
		if tray.quitting.Load() || !tray.closesToTray() {
			state.Close()
			return
		}
		// The window goes to the tray rather than away: the cluster stays
		// connected, and the tray brings the window back for as long as the
		// app runs.
		e.PreventDefault()
		win.Hide()
	})
	return win
}
