package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
)

// crashLimit is how many frames may fail before the window stops offering to
// draw itself again: a view that panics every frame is a report to send, not a
// frame to retry forever.
const crashLimit = 5

// recoverFrame is deferred at the top of View. A panic while the frame is built
// is written to the log and shown as a page instead of taking the window with
// it: the cluster stays connected, the tabs stay where they are, and the person
// can copy the path of the report and keep working (docs/UI.md §4.15).
func (s *State) recoverFrame() {
	r := recover()
	if r == nil {
		return
	}
	s.crashFrames++
	s.crashShown = true
	s.crashReport = crashlog.Crash("drawing the window", r)
}

// crashPage is what the window shows instead of its view after a frame
// panicked: what happened, where the report went, and the way back.
func (s *State) crashPage(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Padding(32, 40).Children(func() {
		ui.Column(c).MaxWidth(640).Gap(10).Children(func() {
			ui.Text(c, "The window could not draw itself").FontSize(20).Bold()
			ui.Text(c, "The frame that failed was written to the log, with the stack that led to it. "+
				"The rest of the window is still running: the cluster stays connected and the tabs are still there.").
				FontSize(12).TextColor(t.TextMuted).MaxWidth(620)
			ui.Divider(c)
			switch {
			case s.crashReport != "":
				s.pageSection(c, "REPORT")
				ui.Text(c, s.crashReport).FontSize(11).TextColor(t.TextMuted).SingleLine().MaxWidth(620)
			default:
				s.pageSection(c, "REPORT")
				ui.Text(c, "The report could not be written: the log directory is not writable. "+
					"The failure is on stderr as well.").FontSize(11).TextColor(t.Danger).MaxWidth(620)
			}
			ui.Row(c).Gap(8).Children(func() {
				if s.crashReport != "" {
					if ui.Button(c, "Copy the path").Clicked() {
						c.WriteClipboard(s.crashReport)
						s.status = "copied the report path"
					}
				}
				if ui.Button(c, "Open the log folder").Clicked() {
					s.openLogFolder()
				}
				if s.crashFrames < crashLimit {
					if ui.PrimaryButton(c, "Draw again").Clicked() {
						s.crashShown = false
					}
				}
			})
			if s.crashFrames >= crashLimit {
				ui.Text(c, "It failed "+strconv.Itoa(s.crashFrames)+" times: this build cannot draw the window, and the log has every report.").
					FontSize(11).TextColor(t.Danger).MaxWidth(620)
			}
			ui.Text(c, "Quit with Ctrl+Q, or from the tray, when you are done reading it.").
				FontSize(11).TextColor(t.TextMuted).MaxWidth(620)
		})
	})
}

// logError notes an error the window showed a person in the log it keeps: a
// failure someone saw once is readable afterwards, with the build it happened
// in.
func (s *State) logError(what string, err error) {
	if err == nil {
		return
	}
	crashlog.Errorf("%s: %v", what, err)
}

// SetOpenFolder names the way to a directory in the desktop's file manager: the
// shell sets it, because only the shell may talk to the desktop.
func (s *State) SetOpenFolder(open func(path string)) { s.openFolder = open }

// SetOpenURL names the way to launch an http/https URL in the desktop browser.
func (s *State) SetOpenURL(open func(url string)) { s.openURL = open }

// openLogFolder shows the folder the log lives in.
func (s *State) openLogFolder() {
	dir, err := crashlog.Dir()
	if err != nil {
		s.status = "no log folder: " + err.Error()
		return
	}
	if s.openFolder == nil {
		s.status = "the log is at " + dir
		return
	}
	s.openFolder(dir)
	s.status = "opened " + dir
}
