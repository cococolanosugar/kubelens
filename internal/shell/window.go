// Package shell is the only package that talks to mygo: windows, menus,
// dialogs and the desktop. Views and the data layer stay free of it.
package shell

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/app"
)

// NewMainWindow opens the main window on state, and wires the window to it:
// the watch asks for a frame when it has something new, and closing the window
// drops the connection.
func NewMainWindow(state *app.State) *mygo.Window {
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     "Kubelens",
		Width:     1280,
		Height:    800,
		MinWidth:  900,
		MinHeight: 560,
		StateKey:  "main",
		Content:   ui.View(state.View),
	})
	// Watch events come from a goroutine of its own: the request for a frame
	// hops to the main thread, where the frame will take the rows.
	state.SetWake(func() { mygo.RunOnMain(win.Invalidate) })
	win.OnClose(func(*mygo.CloseEvent) { state.Close() })
	return win
}
