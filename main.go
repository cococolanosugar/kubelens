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
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
