package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// ContainerSource reads a pod's containers, for the tabs that choose one.
type ContainerSource interface {
	PodContainers(ctx context.Context, namespace, pod string) ([]kube.Container, error)
}

// ExecSource is a Source that can run a program in a container. The window
// takes the connection as one when it answers this call, so a test source
// without it has no terminals.
type ExecSource interface {
	Exec(ctx context.Context, o kube.ExecOptions) (kube.Session, error)
}

// AttachSource is a Source that can follow the program a container already
// runs. Attach is the other half of a terminal: exec starts something, attach
// watches what is there, and leaving it ends nothing.
type AttachSource interface {
	Attach(ctx context.Context, o kube.AttachOptions) (kube.Session, error)
}

// NodeShellSource launches and cleans up privileged node shell pods.
type NodeShellSource interface {
	StartNodeShell(ctx context.Context, node, image string) (kube.NodeShellTarget, error)
	CleanupNodeShell(ctx context.Context, namespace, pod string) error
}

// DebugContainerSource injects an ephemeral debug container into a Pod.
type DebugContainerSource interface {
	StartDebugContainer(ctx context.Context, namespace, pod, targetContainer, image string) (string, error)
}

// termMode is what a terminal tab does in its container: run a program of its
// own, or follow the one that runs.
type termMode int

const (
	modeExec termMode = iota
	modeAttach
)

// defaultShell is what a terminal runs in a container when the user does not
// say. sh is in most images, and an image without it fails with the cluster's
// own message rather than a guess of ours.
const defaultShell = "sh"

// terminalScreen is what the dock draws to show a session: the terminal widget
// of mygo, or a test's stand-in, which needs no native library.
type terminalScreen interface {
	view(c *ui.Context) ui.Element
	close() error
}

// newTerminalScreen builds the screen of a session. A test replaces it with one
// that draws nothing: the real one loads the terminal's native library.
var newTerminalScreen = func(session kube.Session, dark bool) (terminalScreen, error) {
	term, err := terminal.New(terminalOptions(session, dark))
	if err != nil {
		return nil, err
	}
	return widgetScreen{term: term}, nil
}

// terminalOptions is what a container's terminal is built with: the session, the
// dock's font, and the clipboard as a desktop terminal has it. Selecting copies
// to the clipboard, and the keys that copy and paste are the terminal's own,
// Ctrl+Shift+C and Ctrl+Shift+V on Windows and Linux and Cmd+C and Cmd+V on
// macOS: they reach the terminal rather than the window, so a shell inside can
// still use Ctrl+C to interrupt.
func terminalOptions(session kube.Session, dark bool) terminal.Options {
	// The terminal takes the window's side of the theme: a dark block in a light
	// window reads as another application's, and a light one in a dark window
	// glares.
	theme := terminal.LightTheme()
	if dark {
		theme = terminal.DarkTheme()
	}
	return terminal.Options{
		Conn:         session,
		ResizeByConn: true,
		Font:         terminal.Font{Size: 12},
		Theme:        theme,
		CopyOnSelect: terminal.CopyOnSelectClipboard,
	}
}

// widgetScreen is the terminal widget as a terminalScreen.
type widgetScreen struct{ term *terminal.Terminal }

func (w widgetScreen) view(c *ui.Context) ui.Element { return terminal.View(c, w.term) }
func (w widgetScreen) close() error                  { return w.term.Close() }

// newLocalTerminalScreen opens a local login shell in a pseudo-terminal. Tests
// replace it to avoid loading the native Ghostty library.
var newLocalTerminalScreen = func(dark bool) (terminalScreen, error) {
	theme := terminal.LightTheme()
	if dark {
		theme = terminal.DarkTheme()
	}
	term, err := terminal.New(terminal.Options{
		Font:         terminal.Font{Size: 12},
		Theme:        theme,
		CopyOnSelect: terminal.CopyOnSelectClipboard,
	})
	if err != nil {
		return nil, err
	}
	return widgetScreen{term: term}, nil
}

// localTermTab runs a local host shell in the bottom dock, independent of any
// Kubernetes pod or cluster connection.
type localTermTab struct {
	index int
	term  terminalScreen
	err   string
}

func (t *localTermTab) tabLabel() string {
	if t.index <= 1 {
		return "Local shell"
	}
	return fmt.Sprintf("Local shell #%d", t.index)
}

func (t *localTermTab) stop() {
	if t.term != nil {
		t.term.close()
		t.term = nil
	}
}

func (t *localTermTab) draw(c *ui.Context, s *State) {
	theme := c.Theme()
	ui.Row(c).Padding(5, 10).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Local shell").FontSize(11).Bold()
		ui.Text(c, "host terminal").FontSize(11).TextColor(theme.TextMuted)
		ui.Spacer(c)
		if ui.Button(c, "Restart").Tooltip("Start a fresh local shell session").Clicked() {
			t.stop()
			t.err = ""
			s.startLocalTerminal(t)
		}
	})
	ui.Divider(c)
	switch {
	case t.err != "":
		s.noteWith(c, "Could not start local shell", t.err, "Try again", func() {
			t.err = ""
			s.startLocalTerminal(t)
		})
	case t.term != nil:
		t.term.view(c).Grow(1).FillWidth().AutoFocus()
	default:
		s.note(c, "Local shell closed", "Click Restart to launch a new shell.")
	}
}

// openLocalTerminal adds and opens a local shell tab in the bottom dock.
func (s *State) openLocalTerminal() {
	n := 1
	for _, tab := range s.tabs {
		if _, ok := tab.(*localTermTab); ok {
			n++
		}
	}
	tab := &localTermTab{index: n}
	s.startLocalTerminal(tab)
	s.tabs = append(s.tabs, tab)
	s.tab, s.dockOpen = len(s.tabs)-1, true
	s.status = "opened " + tab.tabLabel()
}

func (s *State) startLocalTerminal(tab *localTermTab) {
	var (
		screen terminalScreen
		err    error
	)
	if shell := s.effectiveLocalShell(); shell != "" && newLocalTerminalScreenWithCommand != nil {
		screen, err = newLocalTerminalScreenWithCommand(s.themeDark, strings.Fields(shell))
	} else {
		screen, err = newLocalTerminalScreen(s.themeDark)
	}
	if err != nil {
		tab.err = err.Error()
		crashlog.Errorf("local terminal: %v", err)
		return
	}
	tab.term = screen
}

var newLocalTerminalScreenWithCommand = func(dark bool, cmd []string) (terminalScreen, error) {
	theme := terminal.LightTheme()
	if dark {
		theme = terminal.DarkTheme()
	}
	term, err := terminal.New(terminal.Options{
		Command:      cmd,
		Font:         terminal.Font{Size: 12},
		Theme:        theme,
		CopyOnSelect: terminal.CopyOnSelectClipboard,
	})
	if err != nil {
		return nil, err
	}
	return widgetScreen{term: term}, nil
}

// termTab is one terminal in the dock: a program in one container of a pod, the
// session it talks over and the terminal that draws it.
type termTab struct {
	namespace string
	pod       string
	// side is the pane of a split window that opened the tab.
	side string
	// mode is what the tab does in the container: a shell of its own, or the
	// program the container already runs.
	mode termMode

	containers []kube.Container
	container  string // the container the controls show
	applied    string // the container the program runs in
	// command is what runs, as typed, and commandApplied is what the session
	// was opened with: the container choice starts again, a typed command
	// waits for Reconnect.
	command        string
	commandApplied string

	term     terminalScreen
	session  kube.Session
	cancel   context.CancelFunc
	opening  bool
	detached bool // an attach the user left, which ends nothing
	err      string
	ended    bool

	nodeName     string
	shellCleanup func()
}

// tabLabel names the tab: the pod, the container when there is a choice of
// more than one, and the command it runs.
// paneSide is the pane of a split window that opened the tab.
func (t *termTab) paneSide() string { return t.side }

func (t *termTab) tabLabel() string {
	if t.nodeName != "" {
		return "Node shell · " + t.nodeName
	}
	label := "Terminal · " + t.pod
	if t.mode == modeAttach {
		label = "Attach · " + t.pod
	}
	if t.applied != "" && len(t.containers) > 1 {
		label += "/" + t.applied
	}
	if t.mode == modeAttach {
		return label
	}
	if t.commandApplied != "" && t.commandApplied != defaultShell {
		label += " · " + t.commandApplied
	}
	return label
}

// draw fills the dock with the terminal, or why there is none.
func (t *termTab) draw(c *ui.Context, s *State) {
	t.controls(c, s)
	ui.Divider(c)
	theme := c.Theme()
	switch {
	case t.opening:
		s.note(c, "Opening a terminal in "+t.pod+"…", "Reading the pod's containers, then starting the command in one.")
	case t.err != "":
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Padding(20).Children(func() {
			ui.Text(c, t.err).FontSize(12).TextColor(theme.Danger).MaxWidth(760)
			if ui.Button(c, "Try again").Clicked() {
				s.startTerminal(t, t.container, t.command)
			}
		})
	case t.term != nil:
		t.term.view(c).Grow(1).FillWidth().AutoFocus()
	default:
		s.noteWith(c, "No terminal", "Reconnect starts the command in the container chosen.",
			"Reconnect", func() { s.startTerminal(t, t.container, t.command) })
	}
}

// controls is the tab's row: the container, the command and how to start it
// again.
func (t *termTab) controls(c *ui.Context, s *State) {
	theme := c.Theme()
	ui.Row(c).Padding(5, 10).Gap(8).AlignItems(ui.Center).Children(func() {
		names := make([]string, 0, len(t.containers))
		for _, container := range t.containers {
			names = append(names, container.Name)
		}
		switch {
		case len(names) > 1:
			ui.Select(c, &t.container, names).Width(170).Label("Container")
		case len(names) == 1:
			ui.Text(c, names[0]).FontSize(11).TextColor(theme.TextMuted)
		}
		if t.mode == modeAttach {
			// Attaching follows the program that runs: there is no command to
			// type, and leaving it detaches rather than ends anything.
			if ui.Button(c, "Reconnect").Tooltip("Attach to the container's program again").Clicked() {
				s.startTerminal(t, t.container, t.command)
			}
			if t.session != nil {
				if ui.Button(c, "Detach").Tooltip("Stop watching the program; it keeps running").Clicked() {
					t.detach()
					s.status = "detached from " + t.pod
				}
			}
		} else {
			ui.TextInput(c, &t.command).Width(170).Label("Command")
			if ui.Button(c, "Reconnect").Tooltip("Run the command in the container now").Clicked() {
				s.startTerminal(t, t.container, t.command)
			}
		}
		ui.Spacer(c)
		ui.Text(c, t.summary()).FontSize(11).TextColor(theme.TextMuted).SingleLine()
	})
	s.applyTermControls(t)
}

// applyTermControls starts the command again when the container choice changed.
// The command typed is not acted on until Reconnect: restarting on every key
// would kill the session mid-word.
func (s *State) applyTermControls(t *termTab) {
	if t.opening {
		return
	}
	if t.container != t.applied && t.container != "" {
		t.clear()
		s.startTerminal(t, t.container, t.command)
	}
}

// summary says how the tab stands, as the dock's controls show it.
func (t *termTab) summary() string {
	switch {
	case t.opening:
		return "opening"
	case t.err != "":
		return "failed"
	case t.detached:
		return "detached"
	case t.ended:
		return "ended"
	case t.term != nil:
		if t.mode == modeAttach {
			return "attached"
		}
		return "running " + t.commandApplied
	}
	return ""
}

// detach leaves an attach without ending what it watched: the screen goes and
// the session is dropped, and the container's program keeps running.
func (t *termTab) detach() {
	t.detached = true
	t.stopSession()
	if t.term != nil {
		t.term.close()
		t.term = nil
	}
	t.err, t.ended = "", false
}

// stop ends the terminal and the session behind it.
func (t *termTab) stop() {
	t.stopSession()
	if t.term != nil {
		t.term.close()
		t.term = nil
	}
	if t.shellCleanup != nil {
		fn := t.shellCleanup
		t.shellCleanup = nil
		fn()
	}
}

// stopSession ends the program and drops the connection the cluster opened.
func (t *termTab) stopSession() {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	if t.session != nil {
		t.session.Close()
		t.session = nil
	}
	t.opening = false
}

// clear forgets the screen and the session left behind.
func (t *termTab) clear() {
	t.stopSession()
	if t.term != nil {
		t.term.close()
		t.term = nil
	}
	t.err, t.ended = "", false
}

// termOpened is a session the background opened, waiting for the main thread:
// the terminal widget is built here, on the thread that draws.
type termOpened struct {
	gen        int
	tab        *termTab
	namespace  string
	pod        string
	containers []kube.Container
	container  string
	session    kube.Session
	cleanup    func()
	err        error
}

// openNodeShell opens a privileged host shell on node in the bottom dock and
// deletes the helper Pod automatically when the tab closes.
func (s *State) openNodeShell(node string) {
	if node == "" {
		return
	}
	for i, tab := range s.tabs {
		if other, ok := tab.(*termTab); ok && other.nodeName == node {
			s.tab, s.dockOpen = i, true
			return
		}
	}
	nsSrc, ok := s.src.(NodeShellSource)
	if !ok {
		s.status = "node shell needs a live cluster"
		return
	}
	exec, ok := s.src.(ExecSource)
	if !ok {
		s.status = "terminals need a live cluster"
		return
	}
	tab := &termTab{nodeName: node, pod: node, command: "nsenter", commandApplied: "nsenter", side: s.paneSide(), opening: true}
	ctx, cancel := context.WithCancel(s.ctx)
	tab.cancel = cancel
	s.tabs = append(s.tabs, tab)
	s.tab, s.dockOpen = len(s.tabs)-1, true
	gen := s.gen
	go func() {
		opened := termOpened{gen: gen, tab: tab}
		target, err := nsSrc.StartNodeShell(ctx, node, "")
		if err == nil {
			opened.namespace, opened.pod, opened.container = target.Namespace, target.Pod, target.Container
			opened.cleanup = func() {
				go func() {
					_ = nsSrc.CleanupNodeShell(context.Background(), target.Namespace, target.Pod)
				}()
			}
			opened.session, err = exec.Exec(ctx, kube.ExecOptions{
				Namespace: target.Namespace,
				Pod:       target.Pod,
				Container: target.Container,
				Command:   target.Command,
			})
			if err != nil {
				opened.cleanup()
				opened.cleanup = nil
			}
		}
		opened.err = err
		s.execs <- opened
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// openDebugContainer attaches an ephemeral debug container to pod and opens an
// interactive shell inside it in the bottom dock.
func (s *State) openDebugContainer(namespace, pod, targetContainer, image string) {
	if namespace == "" || pod == "" {
		return
	}
	dbg, ok := s.src.(DebugContainerSource)
	if !ok {
		s.status = "ephemeral debug containers need a live cluster"
		return
	}
	exec, ok := s.src.(ExecSource)
	if !ok {
		s.status = "terminals need a live cluster"
		return
	}
	tab := &termTab{namespace: namespace, pod: pod, command: defaultShell, commandApplied: defaultShell, side: s.paneSide(), opening: true}
	ctx, cancel := context.WithCancel(s.ctx)
	tab.cancel = cancel
	s.tabs = append(s.tabs, tab)
	s.tab, s.dockOpen = len(s.tabs)-1, true
	gen := s.gen
	go func() {
		opened := termOpened{gen: gen, tab: tab, namespace: namespace, pod: pod}
		ecName, err := dbg.StartDebugContainer(ctx, namespace, pod, targetContainer, image)
		if err == nil {
			opened.container = ecName
			opened.session, err = exec.Exec(ctx, kube.ExecOptions{
				Namespace: namespace,
				Pod:       pod,
				Container: ecName,
				Command:   []string{defaultShell},
			})
		}
		opened.err = err
		s.execs <- opened
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// openTerminal shows a terminal in the pod, in the tab it already has or a new
// one: a pod keeps one terminal, as it keeps one log.
func (s *State) openTerminal(namespace, pod string) {
	s.openTermTab(namespace, pod, modeExec)
}

// openAttach follows the program the pod's container already runs, in the tab
// it already has or a new one.
func (s *State) openAttach(namespace, pod string) {
	s.openTermTab(namespace, pod, modeAttach)
}

// openTermTab shows a terminal or an attach in a pod: one of each per pod, so a
// pod keeps one shell and one view of its own program.
func (s *State) openTermTab(namespace, pod string, mode termMode) {
	if namespace == "" || pod == "" {
		return
	}
	for i, tab := range s.tabs {
		other, ok := tab.(*termTab)
		if ok && other.namespace == namespace && other.pod == pod && other.mode == mode {
			s.tab, s.dockOpen = i, true
			return
		}
	}
	if mode == modeAttach {
		if _, _, ok := s.attachSource(); !ok {
			s.status = "attaching needs a live cluster"
			return
		}
	} else if _, _, ok := s.terminalSource(); !ok {
		s.status = "terminals need a live cluster"
		return
	}
	tab := &termTab{namespace: namespace, pod: pod, mode: mode, command: defaultShell, side: s.paneSide()}
	s.tabs = append(s.tabs, tab)
	s.tab, s.dockOpen = len(s.tabs)-1, true
	s.startTerminal(tab, "", defaultShell)
}

// openTerminalSelected runs a terminal in the chosen row, when it is a pod.
func (s *State) openTerminalSelected() {
	row, ok := s.podRowSelected()
	if !ok {
		return
	}
	s.openTerminal(row.Namespace, row.Name)
}

// openAttachSelected follows the chosen pod's program, when it is a pod.
func (s *State) openAttachSelected() {
	row, ok := s.podRowSelected()
	if !ok {
		return
	}
	s.openAttach(row.Namespace, row.Name)
}

// podRowSelected is the chosen row, when the table shows pods: the two dock tabs
// that talk to a container both start from one.
func (s *State) podRowSelected() (model.Row, bool) {
	if s.kind != kube.KindPods {
		s.status = "terminals and attaches reach pods: choose one in the catalog"
		return model.Row{}, false
	}
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		s.status = "choose a pod first"
		return model.Row{}, false
	}
	return s.shown[s.rowIdx], true
}

// terminalSource reports the live connection as a container lister and a
// runner, when it is both.
func (s *State) terminalSource() (ContainerSource, ExecSource, bool) {
	containers, ok := s.src.(ContainerSource)
	if !ok {
		return nil, nil, false
	}
	exec, ok := s.src.(ExecSource)
	if !ok {
		return nil, nil, false
	}
	return containers, exec, true
}

// attachSource reports the live connection as a container lister and an
// attacher, when it is both.
func (s *State) attachSource() (ContainerSource, AttachSource, bool) {
	containers, ok := s.src.(ContainerSource)
	if !ok {
		return nil, nil, false
	}
	attach, ok := s.src.(AttachSource)
	if !ok {
		return nil, nil, false
	}
	return containers, attach, true
}

// startTerminal opens a tab's session in the background: the pod's containers
// first, then a shell in the one chosen, or the program it already runs when
// the tab attaches. A session already open is stopped: its screen is not the
// new one's.
func (s *State) startTerminal(tab *termTab, container, command string) {
	csrc, ok := s.src.(ContainerSource)
	if !ok {
		tab.err = "no cluster to run a terminal in"
		return
	}
	var exec ExecSource
	var attach AttachSource
	if tab.mode == modeAttach {
		if attach, ok = s.src.(AttachSource); !ok {
			tab.err = "attaching needs a live cluster"
			return
		}
	} else if exec, ok = s.src.(ExecSource); !ok {
		tab.err = "no cluster to run a terminal in"
		return
	}
	tab.stopSession()
	if tab.term != nil {
		tab.term.close()
		tab.term = nil
	}
	command = strings.TrimSpace(command)
	if command == "" {
		command = defaultShell
	}
	tab.command, tab.commandApplied = command, command
	tab.applied = container
	tab.opening, tab.err, tab.ended, tab.detached = true, "", false, false
	ctx, cancel := context.WithCancel(s.ctx)
	tab.cancel = cancel
	gen := s.gen
	namespace, pod := tab.namespace, tab.pod
	argv := strings.Fields(command)
	open := func(ctx context.Context, chosen string) (kube.Session, error) {
		if attach != nil {
			return attach.Attach(ctx, kube.AttachOptions{Namespace: namespace, Pod: pod, Container: chosen})
		}
		return exec.Exec(ctx, kube.ExecOptions{
			Namespace: namespace,
			Pod:       pod,
			Container: chosen,
			Command:   argv,
		})
	}
	go func() {
		opened := termOpened{gen: gen, tab: tab}
		containers, err := csrc.PodContainers(ctx, namespace, pod)
		if err == nil {
			opened.containers = containers
			chosen := container
			if chosen == "" && len(containers) > 0 {
				chosen = containers[0].Name
			}
			opened.container = chosen
			opened.session, err = open(ctx, chosen)
		}
		opened.err = err
		s.execs <- opened
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// applyTermOpened takes a session the background opened and builds the terminal
// that talks over it. A session that arrives for another cluster, or for a tab
// that was closed meanwhile, is dropped here: a stream must not outlive what
// asked for it.
func (s *State) applyTermOpened(o termOpened) {
	if o.session != nil && (o.gen != s.gen || !s.hasTab(o.tab)) {
		o.session.Close()
		o.session = nil
	}
	if o.gen != s.gen || !s.hasTab(o.tab) {
		return
	}
	tab := o.tab
	tab.opening = false
	if len(o.containers) > 0 {
		tab.containers = o.containers
	}
	if o.err != nil {
		tab.err = o.err.Error()
		crashlog.Errorf("terminal of %s/%s: %v", tab.namespace, tab.pod, o.err)
		return
	}
	if len(tab.containers) > 0 {
		if tab.container == "" || !containerNamed(tab.containers, tab.container) {
			tab.container = o.container
		}
	}
	tab.applied = o.container
	tab.err, tab.ended = "", false
	tab.session = o.session
	if o.pod != "" {
		tab.pod = o.pod
	}
	if o.namespace != "" {
		tab.namespace = o.namespace
	}
	if o.cleanup != nil {
		tab.shellCleanup = o.cleanup
	}
	screen, err := newTerminalScreen(o.session, s.themeDark)
	if err != nil {
		tab.err = err.Error()
		crashlog.Errorf("terminal screen of %s/%s: %v", tab.namespace, tab.pod, err)
		o.session.Close()
		tab.session = nil
		return
	}
	tab.term = screen
}

// containerNamed reports whether a list holds a container called name.
func containerNamed(containers []kube.Container, name string) bool {
	for _, container := range containers {
		if container.Name == name {
			return true
		}
	}
	return false
}

// flushTerminals takes the sessions the background opened and notes the ones
// that ended, so the dock says the program stopped instead of showing it
// running.
func (s *State) flushTerminals() {
	for drained := false; !drained; {
		select {
		case o := <-s.execs:
			s.applyTermOpened(o)
		default:
			drained = true
		}
	}
	s.eachTab(func(tab dockTab) {
		term, ok := tab.(*termTab)
		if !ok || term.session == nil || term.ended {
			return
		}
		select {
		case <-term.session.Done():
			term.ended = true
			if err := term.session.Err(); err != nil {
				term.err = err.Error()
				// A program that ended with an error, an exit code or a dropped
				// stream: the dock says so, and the log keeps it.
				crashlog.Errorf("exec in %s/%s: %v", term.namespace, term.pod, err)
			}
		default:
		}
	})
}
