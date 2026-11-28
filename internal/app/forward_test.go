package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// A port forward in the dock is a session the cluster opens and a row that says
// where it listens: these tests run that with a scripted cluster.

// fakeForwarder is one forward, as the dock sees it.
type fakeForwarder struct {
	mu      sync.Mutex
	local   int
	done    chan struct{}
	err     error
	stopped bool
	once    sync.Once
}

func newFakeForwarder(local int) *fakeForwarder {
	return &fakeForwarder{local: local, done: make(chan struct{})}
}

func (f *fakeForwarder) LocalPort() int { return f.local }
func (f *fakeForwarder) Done() <-chan struct{} {
	return f.done
}
func (f *fakeForwarder) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}
func (f *fakeForwarder) Stop() error {
	f.mu.Lock()
	f.stopped = true
	f.mu.Unlock()
	f.once.Do(func() { close(f.done) })
	return nil
}
func (f *fakeForwarder) isStopped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopped
}

// end makes a forward stop on its own, as a closed connection does.
func (f *fakeForwarder) end(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
	f.once.Do(func() { close(f.done) })
}

// fakeForwards is a cluster that forwards ports, with a scripted answer.
type fakeForwards struct {
	*fakeLogs
	err   error
	local int

	mu           sync.Mutex
	asked        []kube.ForwardOptions
	serviceAsked []kube.ServiceForwardOptions
	started      []*fakeForwarder
	wait         bool // a forward that never becomes ready, until its context ends
}

func (f *fakeForwards) Forward(ctx context.Context, o kube.ForwardOptions) (kube.Forwarder, error) {
	f.mu.Lock()
	f.asked = append(f.asked, o)
	err, wait, local := f.err, f.wait, f.local
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	forward := newFakeForwarder(local)
	f.mu.Lock()
	f.started = append(f.started, forward)
	f.mu.Unlock()
	return forward, nil
}

func (f *fakeForwards) askedFor() []kube.ForwardOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]kube.ForwardOptions(nil), f.asked...)
}

// serviceAsks is what the dock asked a service forward for, in order.
func (f *fakeForwards) serviceAsks() []kube.ServiceForwardOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]kube.ServiceForwardOptions(nil), f.serviceAsked...)
}

func (f *fakeForwards) forward(i int) *fakeForwarder {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i < 0 || i >= len(f.started) {
		return nil
	}
	return f.started[i]
}

func testForwardState(t *testing.T) (*State, *fakeForwards) {
	t.Helper()
	src := &fakeForwards{
		fakeLogs: &fakeLogs{
			fakeSource: &fakeSource{rows: testPods(), namespaces: []string{"default", "kube-system"}},
		},
		local: 18888,
	}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Cluster: "dev"}}, "dev", nil
	}, (&logsDialer{src: src}).connect)
	s.Start()
	waitLive(t, s)
	return s, src
}

// waitForwards flushes what the background brought until done answers true.
func waitForwards(t *testing.T, s *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the forward did not open")
}

func TestTheForwardButtonForwardsTheChosenPodsPort(t *testing.T) {
	s, src := testForwardState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Forward"); err != nil {
		t.Fatal(err)
	}
	tab, ok := s.currentTab().(*forwardTab)
	if !ok {
		t.Fatalf("the dock shows %T, want the port forwards", s.currentTab())
	}
	if tab.pod != "default/api-7d9f2c-2kx" {
		t.Errorf("the form holds pod %q, want the chosen one", tab.pod)
	}
	tab.remote = "8080"
	s.startForwardFromForm(tab)
	waitForwards(t, s, func() bool { return len(tab.sessions) == 1 && tab.sessions[0].forward != nil })

	asked := src.askedFor()[0]
	if asked.Namespace != "default" || asked.Pod != "api-7d9f2c-2kx" || asked.RemotePort != 8080 || asked.LocalPort != 0 {
		t.Errorf("asked to forward %+v, want the pod's 8080 on any local port", asked)
	}
	if got := tab.sessions[0].local; got != 18888 {
		t.Errorf("the session listens on %d, want the port the cluster gave", got)
	}
	if got := tab.tabLabel(); got != "Port forwards 1" {
		t.Errorf("tab label %q", got)
	}
	tt = ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"default/api-7d9f2c-2kx:8080", "127.0.0.1:18888", "listening"} {
		if !tt.HasText(want) {
			t.Errorf("the dock does not show %q; texts %q", want, tt.Texts())
		}
	}
}

func TestAForwardThatFailedSaysWhy(t *testing.T) {
	s, src := testForwardState(t)
	src.err = errors.New("local port 8080 is already in use: bind: address already in use")
	s.openForward()
	tab := s.currentTab().(*forwardTab)
	tab.pod = "default/api-7d9f2c-2kx"
	tab.remote = "8080"
	tab.local = "8080"
	s.startForwardFromForm(tab)
	waitForwards(t, s, func() bool { return tab.sessions[0].ended })

	if !strings.Contains(tab.sessions[0].err, "already in use") {
		t.Errorf("the session says %q, want the reason", tab.sessions[0].err)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("already in use") {
		t.Errorf("the dock does not show the reason; texts %q", tt.Texts())
	}
	if got := tab.tabLabel(); got != "Port forwards" {
		t.Errorf("tab label %q, want no count for a failed forward", got)
	}
}

func TestStoppingAForwardClosesIt(t *testing.T) {
	s, src := testForwardState(t)
	s.openForward()
	tab := s.currentTab().(*forwardTab)
	tab.pod = "default/api-7d9f2c-2kx"
	tab.remote = "8080"
	s.startForwardFromForm(tab)
	waitForwards(t, s, func() bool { return tab.sessions[0].forward != nil })

	forward := src.forward(0)
	tab.sessions[0].forward.Stop()
	tab.sessions[0].stopped = true
	if !forward.isStopped() {
		t.Error("the session's forward is still open")
	}
	if got := tab.sessions[0].state(); got != "stopped" {
		t.Errorf("state %q, want stopped", got)
	}
	if got := tab.tabLabel(); got != "Port forwards" {
		t.Errorf("tab label %q, want no count once stopped", got)
	}
}

func TestAForwardThatEndedOnItsOwnSaysSo(t *testing.T) {
	s, src := testForwardState(t)
	s.openForward()
	tab := s.currentTab().(*forwardTab)
	tab.pod = "default/api-7d9f2c-2kx"
	tab.remote = "8080"
	s.startForwardFromForm(tab)
	waitForwards(t, s, func() bool { return tab.sessions[0].forward != nil })

	src.forward(0).end(errors.New("lost connection to pod"))
	waitForwards(t, s, func() bool { return tab.sessions[0].ended })
	if got := tab.sessions[0].state(); got != "failed" {
		t.Errorf("state %q, want failed", got)
	}
	if !strings.Contains(tab.sessions[0].err, "lost connection") {
		t.Errorf("the session says %q, want the reason", tab.sessions[0].err)
	}
}

func TestClosingTheDockStopsEveryForward(t *testing.T) {
	s, src := testForwardState(t)
	s.openForward()
	tab := s.currentTab().(*forwardTab)
	tab.pod = "default/api-7d9f2c-2kx"
	tab.remote = "8080"
	s.startForwardFromForm(tab)
	waitForwards(t, s, func() bool { return tab.sessions[0].forward != nil })

	s.closeTab(0)
	if !src.forward(0).isStopped() {
		t.Error("the forward outlives the tab that ran it")
	}
	if len(s.tabs) != 0 || s.dockOpen {
		t.Errorf("after closing the tab: %d tabs, dock %v", len(s.tabs), s.dockOpen)
	}
}

func TestTheFormRefusesAPortThatIsNotOne(t *testing.T) {
	s, _ := testForwardState(t)
	s.openForward()
	tab := s.currentTab().(*forwardTab)
	tab.pod = "default/api-7d9f2c-2kx"
	tab.remote = "http"
	s.startForwardFromForm(tab)
	if !strings.Contains(tab.err, "1 to 65535") {
		t.Errorf("the form says %q, want it to name the ports", tab.err)
	}
	if len(tab.sessions) != 0 {
		t.Error("a session was opened for a port that is not one")
	}
}

func TestForwardDetailPortStartsImmediatelyAndOpensURL(t *testing.T) {
	s, src := testForwardState(t)
	var opened string
	s.SetOpenURL(func(url string) { opened = url })

	podDetail := &model.Detail{
		Kind:      "Pod",
		Namespace: "default",
		Name:      "api-7d9f2c-2kx",
		Ports: []model.PortDetail{
			{Name: "http", Port: 8080, Target: "app", Protocol: "TCP"},
		},
	}
	s.forwardDetailPort(podDetail, podDetail.Ports[0])
	tab, ok := s.currentTab().(*forwardTab)
	if !ok {
		t.Fatalf("expected forward tab, got %T", s.currentTab())
	}
	waitForwards(t, s, func() bool { return len(tab.sessions) == 1 && tab.sessions[0].forward != nil })
	if len(src.asked) != 1 || src.asked[0].RemotePort != 8080 || src.asked[0].Pod != "api-7d9f2c-2kx" {
		t.Fatalf("unexpected forward request: %+v", src.asked)
	}

	s.openForwardBrowser(tab.sessions[0])
	if opened != "http://127.0.0.1:18888" {
		t.Fatalf("opened URL %q, want http://127.0.0.1:18888", opened)
	}
}
