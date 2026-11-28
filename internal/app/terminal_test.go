package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// A terminal in the dock is a program in a container, a session to the cluster
// and the widget that draws it: these tests run that chain with a scripted
// cluster, a scripted session and a screen that draws nothing.

// fakeSession is one program in a container, as the dock sees it: what the
// program writes, what the user types and the sizes it was told.
type fakeSession struct {
	out       *io.PipeWriter
	outReader *io.PipeReader

	keys chan []byte

	mu      sync.Mutex
	resizes [][2]int
	closed  bool
	done    chan struct{}
	once    sync.Once
}

func newFakeSession() *fakeSession {
	r, w := io.Pipe()
	return &fakeSession{
		out: w, outReader: r,
		keys: make(chan []byte, 8),
		done: make(chan struct{}),
	}
}

func (f *fakeSession) Read(p []byte) (int, error)  { return f.outReader.Read(p) }
func (f *fakeSession) Write(p []byte) (int, error) { return len(p), nil }
func (f *fakeSession) Resize(cols, rows int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resizes = append(f.resizes, [2]int{cols, rows})
	return nil
}
func (f *fakeSession) Done() <-chan struct{} { return f.done }
func (f *fakeSession) Err() error            { return nil }
func (f *fakeSession) Close() error {
	f.once.Do(func() {
		f.mu.Lock()
		f.closed = true
		f.mu.Unlock()
		close(f.done)
		f.outReader.Close()
	})
	return nil
}

// say makes the program write, as a shell's prompt does.
func (f *fakeSession) say(s string) { io.WriteString(f.out, s) }

func (f *fakeSession) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

// fakeTerminal is a cluster that runs programs in containers, over scripted
// sessions, and lists the containers of a pod as the log fake does.
type fakeTerminal struct {
	*fakeLogs
	err error

	mu       sync.Mutex
	opened   []kube.ExecOptions
	sessions []*fakeSession
}

func (f *fakeTerminal) Exec(_ context.Context, o kube.ExecOptions) (kube.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, o)
	if f.err != nil {
		return nil, f.err
	}
	session := newFakeSession()
	f.sessions = append(f.sessions, session)
	return session, nil
}

func (f *fakeTerminal) openedSessions() []kube.ExecOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]kube.ExecOptions(nil), f.opened...)
}

func (f *fakeTerminal) session(i int) *fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i < 0 || i >= len(f.sessions) {
		return nil
	}
	return f.sessions[i]
}

// fakeScreen stands in for the terminal widget, which needs the emulator's
// native library: it draws a word and remembers being closed.
type fakeScreen struct {
	mu     sync.Mutex
	closed bool
}

func (s *fakeScreen) view(c *ui.Context) ui.Element { return ui.Text(c, "TERMINAL SCREEN") }
func (s *fakeScreen) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}
func (s *fakeScreen) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// screens collects what the dock built, for the test to read.
type screens struct {
	mu    sync.Mutex
	built []*fakeScreen
}

func (s *screens) all() []*fakeScreen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*fakeScreen(nil), s.built...)
}

// useFakeTerminalScreen makes the dock build a stand-in terminal, and returns
// what it built.
func useFakeTerminalScreen(t *testing.T) *screens {
	t.Helper()
	built := &screens{}
	old := newTerminalScreen
	newTerminalScreen = func(kube.Session, bool) (terminalScreen, error) {
		screen := &fakeScreen{}
		built.mu.Lock()
		built.built = append(built.built, screen)
		built.mu.Unlock()
		return screen, nil
	}
	t.Cleanup(func() { newTerminalScreen = old })
	return built
}

// testTerminalState is a live window over a cluster whose pod can run programs.
func testTerminalState(t *testing.T) (*State, *fakeTerminal) {
	t.Helper()
	src := &fakeTerminal{fakeLogs: &fakeLogs{
		fakeSource: &fakeSource{rows: testPods(), namespaces: []string{"default", "kube-system"}},
		containers: []kube.Container{
			{Name: "app", Image: "ghcr.io/example/app:1"},
			{Name: "sidecar", Image: "ghcr.io/example/sidecar:1", Ready: true},
		},
	}}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Cluster: "dev"}}, "dev", nil
	}, (&logsDialer{src: src}).connect)
	s.Start()
	waitLive(t, s)
	return s, src
}

// waitTerms flushes what the background brought until done answers true.
func waitTerms(t *testing.T, s *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the terminal did not open")
}

func TestTheTerminalButtonRunsTheShellInTheChosenPod(t *testing.T) {
	s, src := testTerminalState(t)
	built := useFakeTerminalScreen(t)
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Terminal"); err != nil {
		t.Fatal(err)
	}
	waitTerms(t, s, func() bool { return len(src.openedSessions()) == 1 && !s.currentTab().(*termTab).opening })

	opened := src.openedSessions()[0]
	if opened.Namespace != "default" || opened.Pod != "api-7d9f2c-2kx" || opened.Container != "app" {
		t.Errorf("opened %+v, want the chosen pod's first container", opened)
	}
	if len(opened.Command) != 1 || opened.Command[0] != defaultShell {
		t.Errorf("command %q, want the default shell", opened.Command)
	}
	if tab := s.currentTab().(*termTab); tab.term == nil {
		t.Error("the tab has no terminal to draw")
	}
	if screens := built.all(); len(screens) != 1 || screens[0].isClosed() {
		t.Fatalf("%d screens built, want one open", len(screens))
	}
	if got := s.currentTab().tabLabel(); got != "Terminal · api-7d9f2c-2kx/app" {
		t.Errorf("tab label %q", got)
	}
}

func TestATerminalSaysWhyTheClusterRefusedIt(t *testing.T) {
	s, src := testTerminalState(t)
	useFakeTerminalScreen(t)
	src.err = errors.New(`exec into default/api-7d9f2c-2kx [app]: OCI runtime exec failed: exec: "sh": executable file not found in $PATH`)
	s.openTerminal("default", "api-7d9f2c-2kx")
	tab := s.currentTab().(*termTab)
	waitTerms(t, s, func() bool { return !tab.opening })

	if !strings.Contains(tab.err, "executable file not found") {
		t.Errorf("the tab says %q, want the cluster's message", tab.err)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("executable file not found in $PATH") {
		t.Errorf("the dock does not show the cluster's message; texts %q", tt.Texts())
	}
	if !tt.HasText("Try again") {
		t.Errorf("the dock offers no way to try again; texts %q", tt.Texts())
	}
}

func TestClosingATerminalEndsTheSession(t *testing.T) {
	s, src := testTerminalState(t)
	built := useFakeTerminalScreen(t)
	s.openTerminal("default", "api-7d9f2c-2kx")
	tab := s.currentTab().(*termTab)
	waitTerms(t, s, func() bool { return tab.term != nil })

	s.closeTab(0)
	if !src.session(0).isClosed() {
		t.Error("the session outlives the tab that ran it")
	}
	if screens := built.all(); len(screens) != 1 || !screens[0].isClosed() {
		t.Error("the terminal widget outlives the tab")
	}
	if len(s.tabs) != 0 || s.dockOpen {
		t.Errorf("after closing the tab: %d tabs, dock %v", len(s.tabs), s.dockOpen)
	}
}

func TestChoosingAnotherContainerRunsAnotherSession(t *testing.T) {
	s, src := testTerminalState(t)
	useFakeTerminalScreen(t)
	s.openTerminal("default", "api-7d9f2c-2kx")
	tab := s.currentTab().(*termTab)
	waitTerms(t, s, func() bool { return tab.term != nil })

	tab.container = "sidecar"
	s.applyTermControls(tab)
	waitTerms(t, s, func() bool { return len(src.openedSessions()) == 2 && tab.term != nil })

	if got := src.openedSessions()[1].Container; got != "sidecar" {
		t.Errorf("the second session runs in %q, want sidecar", got)
	}
	if !src.session(0).isClosed() {
		t.Error("the session of the container left behind is still open")
	}
	if got := tab.tabLabel(); got != "Terminal · api-7d9f2c-2kx/sidecar" {
		t.Errorf("tab label %q", got)
	}
}

func TestReconnectRunsTheCommandAsTyped(t *testing.T) {
	s, src := testTerminalState(t)
	useFakeTerminalScreen(t)
	s.openTerminal("default", "api-7d9f2c-2kx")
	tab := s.currentTab().(*termTab)
	waitTerms(t, s, func() bool { return tab.term != nil })

	tab.command = "bash -l"
	s.startTerminal(tab, tab.container, tab.command)
	waitTerms(t, s, func() bool { return len(src.openedSessions()) == 2 })
	if got := src.openedSessions()[1].Command; len(got) != 2 || got[0] != "bash" || got[1] != "-l" {
		t.Errorf("the second session runs %q, want the command as typed", got)
	}
	if got := tab.tabLabel(); got != "Terminal · api-7d9f2c-2kx/app · bash -l" {
		t.Errorf("tab label %q", got)
	}
}

func TestAnEndedSessionSaysSo(t *testing.T) {
	s, src := testTerminalState(t)
	useFakeTerminalScreen(t)
	s.openTerminal("default", "api-7d9f2c-2kx")
	tab := s.currentTab().(*termTab)
	waitTerms(t, s, func() bool { return tab.term != nil })

	src.session(0).Close()
	waitTerms(t, s, func() bool { return tab.ended })
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("ended") {
		t.Errorf("the dock does not say the program ended; texts %q", tt.Texts())
	}
}

func TestCtrlJTogglesTheDock(t *testing.T) {
	s, _ := testTerminalState(t)
	useFakeTerminalScreen(t)
	s.openTerminal("default", "api-7d9f2c-2kx")
	waitTerms(t, s, func() bool { return s.currentTab().(*termTab).term != nil })

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyJ)
	if s.dockOpen {
		t.Error("Ctrl+J left the dock open")
	}
	tt = ui.NewTester(s.View, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyJ)
	if !s.dockOpen {
		t.Error("Ctrl+J did not show the dock again")
	}
}

func TestLogsAndTerminalsShareTheDock(t *testing.T) {
	s, _ := testTerminalState(t)
	useFakeTerminalScreen(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	s.closeTab(0)
	s.openLogs("default", "api-7d9f2c-2kx")
	s.openTerminal("default", "api-7d9f2c-2kx")
	s.flush()
	if len(s.tabs) != 2 {
		t.Fatalf("%d tabs, want the log and the terminal", len(s.tabs))
	}
	if _, ok := s.tabs[0].(*logTab); !ok {
		t.Errorf("tab 0 is %T, want the log", s.tabs[0])
	}
	if _, ok := s.tabs[1].(*termTab); !ok {
		t.Errorf("tab 1 is %T, want the terminal", s.tabs[1])
	}
	s.closeTab(1)
	if len(s.tabs) != 1 {
		t.Errorf("%d tabs after closing the terminal, want the log", len(s.tabs))
	}
}

func TestLocalTerminalOpensInDockAndCloses(t *testing.T) {
	s, _ := testTerminalState(t)
	built := &screens{}
	old := newLocalTerminalScreen
	newLocalTerminalScreen = func(bool) (terminalScreen, error) {
		screen := &fakeScreen{}
		built.mu.Lock()
		built.built = append(built.built, screen)
		built.mu.Unlock()
		return screen, nil
	}
	t.Cleanup(func() { newLocalTerminalScreen = old })

	s.openLocalTerminal()
	if !s.dockOpen || len(s.tabs) != 1 {
		t.Fatalf("dockOpen=%v tabs=%d, want 1 local terminal tab", s.dockOpen, len(s.tabs))
	}
	if got := s.tabs[0].tabLabel(); got != "Local shell" {
		t.Fatalf("tabLabel=%q, want Local shell", got)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("host terminal") {
		t.Errorf("local shell view missing host terminal label; texts %q", tt.Texts())
	}

	s.closeTab(0)
	if screens := built.all(); len(screens) != 1 || !screens[0].isClosed() {
		t.Fatalf("expected local terminal screen closed on closeTab; got %+v", screens)
	}
}
