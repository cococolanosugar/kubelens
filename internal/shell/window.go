// Package shell is the only package that talks to mygo: windows, menus,
// dialogs and the desktop. Views and the data layer stay free of it.
package shell

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/app"
)

// NewMainWindow opens the main window on state.
func NewMainWindow(state *app.State) *mygo.Window {
	return mygo.NewWindow(mygo.WindowOptions{
		Title:     "Kubelens",
		Width:     1280,
		Height:    800,
		MinWidth:  900,
		MinHeight: 560,
		StateKey:  "main",
		Content:   ui.View(state.View),
	})
}
