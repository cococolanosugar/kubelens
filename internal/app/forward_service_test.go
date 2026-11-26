package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// A service has no port of its own to forward: the dock asks the connection for
// one of the pods behind it, and shows the route so the two are not confused.

// fakeServiceForwards is a cluster that reaches a service through a pod, with a
// scripted answer.
type fakeServiceForwards struct {
	*fakeForwards
	err    error
	viaPod string
	local  int
}

func (f *fakeServiceForwards) ForwardService(ctx context.Context, o kube.ServiceForwardOptions) (kube.ServiceForwarder, error) {
	f.fakeForwards.mu.Lock()
	f.serviceAsked = append(f.serviceAsked, o)
	err, via, local := f.err, f.viaPod, f.local
	f.fakeForwards.mu.Unlock()
	if err != nil {
		return nil, err
	}
	forward := newFakeForwarder(local)
	f.fakeForwards.mu.Lock()
	f.started = append(f.started, forward)
	f.fakeForwards.mu.Unlock()
	return &fakeServiceForwarder{fakeForwarder: forward, pod: via}, nil
}

// fakeServiceForwarder is a forward that says which pod it went through.
type fakeServiceForwarder struct {
	*fakeForwarder
	pod string
}

func (f *fakeServiceForwarder) ViaPod() string { return f.pod }

func testServiceForwardState(t *testing.T) (*State, *fakeServiceForwards) {
	t.Helper()
	src := &fakeServiceForwards{
		fakeForwards: &fakeForwards{
			fakeLogs: &fakeLogs{
				fakeSource: &fakeSource{rows: testPods(), namespaces: []string{"default", "kube-system"}},
			},
			local: 18888,
		},
		viaPod: "web-1",
		local:  19100,
	}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Cluster: "dev"}}, "dev", nil
	}, (&logsDialer{src: src}).connect)
	s.Start()
	waitLive(t, s)
	return s, src
}

func TestTheForwardFormReachesAService(t *testing.T) {
	s, src := testServiceForwardState(t)
	tab := s.openForward()
	tab.pod = "svc/default/web"
	tab.remote = "http"
	s.startForwardFromForm(tab)
	waitForwards(t, s, func() bool { return len(tab.sessions) == 1 && tab.sessions[0].forward != nil })

	asked := src.serviceAsks()
	if len(asked) != 1 {
		t.Fatalf("asked the cluster %d times, want once", len(asked))
	}
	if asked[0].Namespace != "default" || asked[0].Service != "web" || asked[0].Port != "http" || asked[0].LocalPort != 0 {
		t.Errorf("asked to forward %+v, want service default/web port http on any local port", asked[0])
	}
	session := tab.sessions[0]
	// The dock names the service it asked for and the pod that carries it: the
	// difference is the point of a service forward.
	if got := session.target(); got != "svc default/web:http" {
		t.Errorf("the session reaches %q, want the service", got)
	}
	if got := session.route(); got != "via pod default/web-1" {
		t.Errorf("the session explains its route as %q", got)
	}
	if got := session.localAddress(); got != "127.0.0.1:19100" {
		t.Errorf("the session listens on %q", got)
	}
}

func TestAServiceForwardThatFailedSaysWhy(t *testing.T) {
	s, src := testServiceForwardState(t)
	src.err = errors.New("forward to service default/web: 2 pod(s) match its selector but none of them is ready")
	tab := s.openForward()
	tab.pod = "svc/default/web"
	tab.remote = "80"
	s.startForwardFromForm(tab)
	waitForwards(t, s, func() bool { return len(tab.sessions) == 1 && tab.sessions[0].ended })

	if !strings.Contains(tab.sessions[0].err, "none of them is ready") {
		t.Errorf("the session says %q, want the reason the service could not be reached", tab.sessions[0].err)
	}
	if !strings.Contains(tab.err, "none of them is ready") {
		t.Errorf("the form says %q, want the same reason", tab.err)
	}
	if got := tab.sessions[0].state(); got != "failed" {
		t.Errorf("the session is %q, want failed", got)
	}
}

func TestTheServiceRowOpensTheForwardForm(t *testing.T) {
	s, _ := testServiceForwardState(t)
	s.kind = kube.KindServices
	s.rows = []model.Row{{
		Namespace: "default",
		Name:      "web",
		Values:    map[string]string{model.KeyPorts: "80/TCP,443/TCP"},
	}}
	s.shown = s.rows
	s.rowIdx = 0
	s.openForwardSelected()

	tab, ok := s.currentTab().(*forwardTab)
	if !ok {
		t.Fatalf("the dock shows %T, want the port forwards", s.currentTab())
	}
	// The form says "svc/" so the dock knows to look behind the service, and
	// the first port of the service is what a forward usually wants.
	if tab.pod != "svc/default/web" {
		t.Errorf("the form holds %q, want the service", tab.pod)
	}
	if tab.remote != "80" {
		t.Errorf("the form's port is %q, want the service's first port", tab.remote)
	}
}

func TestFirstPortOfReadsThePortsColumn(t *testing.T) {
	cases := map[string]string{
		"80/TCP":               "80",
		"80/TCP,443/TCP":       "80",
		"20219:32643/TCP":      "20219",
		"":                     "",
		"<none>":               "",
		"http/TCP,https/TCP":   "",
		"443/TCP":              "443",
		"8080/UDP,9090/TCP":    "8080",
		"10/TCP,20/TCP,30/TCP": "10",
	}
	for cell, want := range cases {
		if got := firstPortOf(cell); got != want {
			t.Errorf("firstPortOf(%q) = %q, want %q", cell, got, want)
		}
	}
}

func TestTheForwardFormRefusesAServiceWithNoName(t *testing.T) {
	s, src := testServiceForwardState(t)
	tab := s.openForward()
	tab.pod = "svc/"
	tab.remote = "80"
	s.startForwardFromForm(tab)
	if !strings.Contains(tab.err, "name the service") {
		t.Errorf("the form says %q, want it to name the service", tab.err)
	}
	if len(src.serviceAsks()) != 0 {
		t.Error("a service was asked for without a name")
	}
}
