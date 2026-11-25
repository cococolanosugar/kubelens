// Command kubelens is a Kubernetes client with a native user interface,
// written in Go with mygo.
package main

import (
	"log"

	"github.com/egoist/mygo"

	"github.com/xushc/kubelens/internal/app"
	"github.com/xushc/kubelens/internal/shell"
)

func main() {
	state := app.New()
	mygo.App.WhenReady(func() {
		shell.NewMainWindow(state)
		// The window is up: connect to the active context in the background,
		// so the window shows "connecting" rather than appearing late.
		state.Start()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
