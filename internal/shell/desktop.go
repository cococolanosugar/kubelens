package shell

import (
	"os/exec"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/app"
	"github.com/xushc/kubelens/internal/crashlog"
)

// openFolder shows a directory in the desktop's file manager. Nothing waits for
// it: the file manager outlives the call, and one that is not there costs the
// window nothing.
func openFolder(dir string) {
	cmd := openFolderCmd(runtime.GOOS, dir)
	if cmd == nil {
		return
	}
	_ = cmd.Start()
}

// openFolderCmd is the command that opens dir on goos. It is separate from
// openFolder so a test can name the desktop it asks about.
func openFolderCmd(goos, dir string) *exec.Cmd {
	switch goos {
	case "windows":
		return exec.Command("explorer", dir)
	case "darwin":
		return exec.Command("open", dir)
	case "linux", "freebsd", "openbsd", "netbsd":
		return exec.Command("xdg-open", dir)
	}
	return nil
}

// announceCrash tells the person about a crash that was written down: where the
// report is, which is what makes it worth sending. A notification survives a
// window that is hidden to the tray; the window's own page says the same when
// it can still draw.
func announceCrash(path string) {
	_ = mygo.NewNotification(mygo.NotificationOptions{
		Title: "Kubelens hit an error",
		Body:  "The report is at " + path,
	}).Show()
}

// openURL launches an http/https URL in the user's default browser.
func openURL(url string) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return
	}
	cmd := openURLCmd(runtime.GOOS, url)
	if cmd == nil {
		return
	}
	_ = cmd.Start()
}

func openURLCmd(goos, url string) *exec.Cmd {
	switch goos {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		return exec.Command("open", url)
	case "linux", "freebsd", "openbsd", "netbsd":
		return exec.Command("xdg-open", url)
	}
	return nil
}

// wireDesktop hands the window the things only the shell can do for it: show a
// folder, show the desktop's file dialogs, and say that a crash went to the log.
func wireDesktop(state *app.State) {
	state.SetOpenFolder(openFolder)
	state.SetOpenURL(openURL)
	state.SetPickPaths(pickPaths)
	state.SetSaveFile(saveFile)
	state.SetDetachWindow(detachWindow)
	crashlog.SetNotify(announceCrash)
}

func detachWindow(title string, draw func(*ui.Context), onClose func()) func() {
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     title,
		Width:     960,
		Height:    600,
		MinWidth:  540,
		MinHeight: 360,
		Content:   ui.View(draw),
	})
	win.OnClose(func(*mygo.CloseEvent) {
		if onClose != nil {
			onClose()
		}
	})
	return func() {
		mygo.RunOnMain(func() {
			if !win.IsDestroyed() {
				win.Close()
			}
		})
	}
}
