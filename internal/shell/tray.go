package shell

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync/atomic"

	"github.com/egoist/mygo"

	"github.com/xushc/kubelens/internal/app"
)

// windowTray keeps Kubelens reachable while its window is out of the way: with a
// tray icon, closing the window hides it there rather than quitting the app, so
// the watches, the logs and the terminals of the cluster stay; the tray's menu
// shows the window again or quits. Without a tray (some Linux desktops), closing
// the window quits, so the app never becomes unreachable.
type windowTray struct {
	icon     *mygo.Tray
	quitting atomic.Bool
	// missing says the desktop refused a tray icon: the window keeps the
	// usual close, which quits.
	missing bool
}

// newWindowTray adds the tray icon to the window.
func newWindowTray(win *mygo.Window, state *app.State) *windowTray {
	t := &windowTray{}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "Show Kubelens",
			Click: func(*mygo.MenuItem, *mygo.Window) { showWindow(win) },
		},
		mygo.Separator(),
		{
			Label: "Quit Kubelens",
			Click: func(*mygo.MenuItem, *mygo.Window) { t.quit(state) },
		},
	})
	icon, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           trayIcon(),
		ToolTip:        "Kubelens",
		Menu:           menu,
		Title:          "",
		IconIsTemplate: true,
	})
	if err != nil {
		t.missing = true
		return t
	}
	t.icon = icon
	return t
}

// showWindow brings the window back from the tray.
func showWindow(win *mygo.Window) {
	win.Show()
	win.Focus()
}

// quit ends the app: the window drops its connection and the loop stops.
func (t *windowTray) quit(state *app.State) {
	t.quitting.Store(true)
	state.Close()
	mygo.App.Quit()
}

// closesToTray reports whether closing the window hides it rather than quits.
func (t *windowTray) closesToTray() bool { return t.icon != nil }

// trayIcon draws the icon the notification area shows: the app's accent square
// with a K, drawn here so the binary needs no image beside it.
func trayIcon() []byte {
	const size, corner, scale = 32, 6, 3
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	accent := color.RGBA{R: 0x2f, G: 0x6f, B: 0xed, A: 0xff}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if roundedOut(x, y, size, corner) {
				continue
			}
			img.SetRGBA(x, y, accent)
		}
	}
	// A 5x7 K, scaled up and centered.
	k := [...]string{
		"#...#",
		"#..#.",
		"#.#..",
		"##...",
		"#.#..",
		"#..#.",
		"#...#",
	}
	white := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	left, top := (size-len(k[0])*scale)/2, (size-len(k)*scale)/2
	for row, line := range k {
		for col, cell := range line {
			if cell != '#' {
				continue
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					img.SetRGBA(left+col*scale+dx, top+row*scale+dy, white)
				}
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil
	}
	return out.Bytes()
}

// roundedOut reports whether the pixel is outside the square's rounded corner.
func roundedOut(x, y, size, corner int) bool {
	cx, cy := x, y
	switch {
	case x < corner:
		cx = corner
	case x >= size-corner:
		cx = size - corner - 1
	}
	switch {
	case y < corner:
		cy = corner
	case y >= size-corner:
		cy = size - corner - 1
	}
	dx, dy := float64(x-cx), float64(y-cy)
	return dx*dx+dy*dy > float64(corner*corner)
}
