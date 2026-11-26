package app

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// Attach is the other half of a terminal: exec starts a program, attach follows
// the one the container already runs, and leaving it ends nothing.

// fakeAttach is a cluster that can both run programs and follow the one running.
type fakeAttach struct {
	*fakeTerminal
	err error

	mu       sync.Mutex
	attached []kube.AttachOptions
}

func (f *fakeAttach) Attach(_ context.Context, o kube.AttachOptions) (kube.Session, error) {
	f.mu.Lock()
	f.attached = append(f.attached, o)
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	session := newFakeSession()
	f.fakeTerminal.mu.Lock()
	f.fakeTerminal.sessions = append(f.fakeTerminal.sessions, session)
	f.fakeTerminal.mu.Unlock()
	return session, nil
}

func (f *fakeAttach) attachers() []kube.AttachOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]kube.AttachOptions(nil), f.attached...)
}

func testAttachState(t *testing.T) (*State, *fakeAttach) {
	t.Helper()
	src := &fakeAttach{fakeTerminal: &fakeTerminal{fakeLogs: &fakeLogs{
		fakeSource: &fakeSource{rows: testPods(), namespaces: []string{"default", "kube-system"}},
		containers: []kube.Container{
			{Name: "app", Image: "ghcr.io/example/app:1", Ready: true},
			{Name: "sidecar", Image: "ghcr.io/example/sidecar:1"},
		},
	}}}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Cluster: "dev"}}, "dev", nil
	}, (&logsDialer{src: src}).connect)
	s.Start()
	waitLive(t, s)
	fakeTerminalScreens(t)
	return s, src
}

// fakeTerminalScreens replaces the native terminal with a stand-in for the
// length of one test: the real one loads libghostty-vt.
func fakeTerminalScreens(t *testing.T) {
	t.Helper()
	old := newTerminalScreen
	newTerminalScreen = func(kube.Session, bool) (terminalScreen, error) { return &fakeScreen{}, nil }
	t.Cleanup(func() { newTerminalScreen = old })
}

func TestAttachFollowsTheProgramTheContainerRuns(t *testing.T) {
	s, src := testAttachState(t)
	s.openAttach("default", "api-7d9f2c-2kx")
	tab, ok := s.currentTab().(*termTab)
	if !ok {
		t.Fatalf("the dock shows %T, want an attach tab", s.currentTab())
	}
	waitTerms(t, s, func() bool { return tab.session != nil })

	asked := src.attachers()
	if len(asked) != 1 {
		t.Fatalf("asked the cluster to attach %d times, want once", len(asked))
	}
	if asked[0].Namespace != "default" || asked[0].Pod != "api-7d9f2c-2kx" || asked[0].Container != "app" {
		t.Errorf("attached to %+v, want the pod's first container", asked[0])
	}
	// Attaching runs nothing: no program was started in the container.
	if opened := src.openedSessions(); len(opened) != 0 {
		t.Errorf("attaching ran %d programs: %+v", len(opened), opened)
	}
	if got := tab.tabLabel(); got != "Attach · api-7d9f2c-2kx/app" {
		t.Errorf("the tab is %q, want it to name the container it follows", got)
	}
	if got := tab.summary(); got != "attached" {
		t.Errorf("the tab says %q, want attached", got)
	}

	// The program's own output comes through the session as it is written.
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("Detach") {
		t.Errorf("the attach tab offers no Detach; texts %q", tt.Texts())
	}
	if tt.HasText("Command") {
		t.Error("the attach tab asks for a command, which attaching does not run")
	}
}

func TestDetachingLeavesTheTabThatFollowed(t *testing.T) {
	s, src := testAttachState(t)
	s.openAttach("default", "api-7d9f2c-2kx")
	tab := s.currentTab().(*termTab)
	waitTerms(t, s, func() bool { return tab.session != nil })

	tab.detach()
	if !src.session(0).isClosed() {
		t.Error("detaching left the cluster's stream open")
	}
	if !s.hasTab(tab) {
		t.Error("detaching closed the tab, want it to stay with a Reconnect")
	}
	if got := tab.summary(); got != "detached" {
		t.Errorf("the tab says %q, want detached", got)
	}
	if tab.err != "" {
		t.Errorf("detaching reported %q, want it to be a choice rather than a failure", tab.err)
	}
	if tab.term != nil {
		t.Error("the screen outlived the attach it showed")
	}

	// Reconnecting follows the program again, without a second tab.
	tab.command = defaultShell
	s.startTerminal(tab, "app", defaultShell)
	waitTerms(t, s, func() bool { return tab.session != nil })
	if len(src.attachers()) != 2 {
		t.Errorf("attached %d times, want the reconnect to attach again", len(src.attachers()))
	}
	if all := len(s.tabs); all != 1 {
		t.Errorf("the dock holds %d tabs, want the one attach", all)
	}
}

func TestATerminalAndAnAttachAreDifferentTabs(t *testing.T) {
	s, _ := testAttachState(t)
	s.openTerminal("default", "api-7d9f2c-2kx")
	s.openAttach("default", "api-7d9f2c-2kx")
	if len(s.tabs) != 2 {
		t.Fatalf("the dock holds %d tabs, want a terminal and an attach", len(s.tabs))
	}
	labels := []string{}
	for _, tab := range s.tabs {
		labels = append(labels, tab.tabLabel())
	}
	joined := strings.Join(labels, " | ")
	if !strings.Contains(joined, "Terminal · api-7d9f2c-2kx") || !strings.Contains(joined, "Attach · api-7d9f2c-2kx") {
		t.Errorf("the dock holds %q, want both an attach and a terminal", joined)
	}
	// Opening the same one again shows the tab it has rather than a third.
	s.openAttach("default", "api-7d9f2c-2kx")
	s.openTerminal("default", "api-7d9f2c-2kx")
	if len(s.tabs) != 2 {
		t.Errorf("opening them again made %d tabs, want the two", len(s.tabs))
	}
}

func TestAnAttachTheClusterRefusedSaysWhy(t *testing.T) {
	s, src := testAttachState(t)
	src.err = &attachRefusal{"attach to default/api: container app is not running"}
	s.openAttach("default", "api-7d9f2c-2kx")
	tab := s.currentTab().(*termTab)
	waitTerms(t, s, func() bool { return tab.err != "" })
	if !strings.Contains(tab.err, "not running") {
		t.Errorf("the tab says %q, want the cluster's reason", tab.err)
	}
	if got := tab.summary(); got != "failed" {
		t.Errorf("the tab says %q, want failed", got)
	}
}

// attachRefusal is the cluster refusing to attach.
type attachRefusal struct{ said string }

func (a *attachRefusal) Error() string { return a.said }
