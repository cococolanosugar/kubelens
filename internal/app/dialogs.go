package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
)

// The dialogs the window asks the desktop for. Only the shell may show them, and
// each blocks until the person answers, so one runs on a goroutine of its own and
// hands its answer back to the frame that asked, as every other background
// result does: the window never writes its state from a goroutine.

// pickPaths is the desktop's picker of files: the shell sets it.
type pickPaths func(title string, multiple bool) ([]string, error)

// saveFile asks where to put a file and writes it: the shell sets it, because
// only the shell may show a save dialog.
type saveFile func(name string, data []byte) (string, error)

// dialogAnswer is what a dialog answered: the paths it returned, or why it could
// not ask at all. The tab is the log tab a save belongs to, which may be closed
// by the time the answer arrives.
type dialogAnswer struct {
	kind  string
	paths []string
	path  string
	tab   *logTab
	err   error
}

// SetPickPaths names the desktop's picker of files, for the settings page to
// browse for a kubeconfig rather than type its path.
func (s *State) SetPickPaths(pick pickPaths) { s.pickPaths = pick }

// SetSaveFile names the desktop's save dialog, for writing a log down.
func (s *State) SetSaveFile(save saveFile) { s.saveFile = save }

// SetDetachWindow configures the shell callback that opens a detached native window
// and returns an optional close handle.
func (s *State) SetDetachWindow(fn func(title string, draw func(*ui.Context), onClose func()) func()) {
	s.detachWindow = fn
}

// browseKubeconfig asks for the kubeconfig files to read, in the desktop's own
// picker. The files a person picks are added to the list, not written into it:
// the list stays theirs to order.
func (s *State) browseKubeconfig() {
	if s.pickPaths == nil {
		s.status = "choosing a file needs a window: type its path instead"
		return
	}
	pick, wake := s.pickPaths, s.wake
	go func() {
		paths, err := pick("Add a kubeconfig file", true)
		s.dialogAnswers <- dialogAnswer{kind: "kubeconfig", paths: paths, err: err}
		if wake != nil {
			wake()
		}
	}()
}

// saveLogsAs asks where to put the tab's lines and writes them there.
func (s *State) saveLogsAs(tab *logTab) {
	if s.saveFile == nil {
		s.status = "saving a log needs a window"
		return
	}
	save, wake := s.saveFile, s.wake
	name := tab.pod
	if tab.applied != "" {
		name += "-" + tab.applied
	}
	name += ".log"
	data := tab.logText()
	go func() {
		path, err := save(name, data)
		s.dialogAnswers <- dialogAnswer{kind: "save-log", path: path, tab: tab, err: err}
		if wake != nil {
			wake()
		}
	}()
}

// takeDialogResults applies what the dialogs answered since the last frame.
func (s *State) takeDialogResults() {
	for drained := false; !drained; {
		select {
		case answer := <-s.dialogAnswers:
			s.applyDialog(answer)
		default:
			drained = true
		}
	}
}

// applyDialog applies one answer of a dialog on the main thread.
func (s *State) applyDialog(a dialogAnswer) {
	switch a.kind {
	case "kubeconfig":
		if a.err != nil {
			s.status = "kubeconfig not added: " + a.err.Error()
			crashlog.Errorf("choosing a kubeconfig: %v", a.err)
			return
		}
		paths := append([]string{}, s.kubeconfigs...)
		added := 0
		for _, path := range a.paths {
			if path == "" || hasPath(paths, path) {
				continue
			}
			paths = append(paths, path)
			added++
		}
		if added == 0 {
			return
		}
		s.setKubeconfigs(paths)
		s.status = "reading " + paths[len(paths)-1]
	case "save-log":
		if a.err != nil {
			s.status = "the log was not saved: " + a.err.Error()
			crashlog.Errorf("saving a log: %v", a.err)
			return
		}
		if a.path == "" {
			return // the dialog was dismissed
		}
		s.status = "log saved to " + a.path
	case "cp-upload-pick":
		if a.err == nil && len(a.paths) > 0 && a.paths[0] != "" {
			s.cpLocalPath = a.paths[0]
		}
	case "cp-save-file":
		if a.err != nil {
			s.cpErr = a.err.Error()
			crashlog.Errorf("saving pod file: %v", a.err)
			return
		}
		if a.path == "" {
			return
		}
		s.cpMsg = "saved to " + a.path
		s.status = "copied file to " + a.path
	}
}

// hasPath reports whether paths already holds path, as a save list must not add
// one file twice.
func hasPath(paths []string, path string) bool {
	for _, other := range paths {
		if other == path {
			return true
		}
	}
	return false
}
