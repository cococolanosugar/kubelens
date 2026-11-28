package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// A connection that stopped answering is started over with F5: the window says
// where it is, and comes back with the rows once the cluster answers.

// unsyncedSource is a connection whose watch has not listed yet.
type unsyncedSource struct{ *fakeSource }

func (u *unsyncedSource) Synced() bool { return false }

func (u *unsyncedSource) SyncedOf(string, string) bool { return false }

func TestF5StartsTheConnectionOver(t *testing.T) {
	refused := true
	release := make(chan struct{})
	dials := 0
	s := newState(
		func() ([]kube.Context, string, error) {
			return []kube.Context{{Name: "dev", Cluster: "dev", Current: true}}, "dev", nil
		},
		func(_ context.Context, _ string) (Source, error) {
			dials++
			if refused {
				return nil, errors.New("dial tcp 127.0.0.1:1:connect: connection refused")
			}
			// The second dial waits for the test, so the window can be seen in
			// the middle of it rather than only after it answered.
			<-release
			return &fakeSource{namespaces: []string{"default"}, rows: testPods()}, nil
		},
	)
	s.Start()
	waitTable(t, s, 5*time.Second, "the refused dial", func() bool { return s.phase == phaseError })
	if !strings.Contains(s.connErr, "connection refused") {
		t.Fatalf("the window says %q, want the cluster's words", s.connErr)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("Could not reach dev") || !tt.HasText("F5 starts the connection over") {
		t.Errorf("the error page does not say what to do; texts %q", tt.Texts())
	}
	if s.phaseName() != "offline" {
		t.Errorf("the status bar says %q, want offline", s.phaseName())
	}

	refused = false
	tt.Key(0, ui.KeyF5)
	if s.phase != phaseConnecting {
		t.Errorf("F5 left the phase %v, want connecting", s.phase)
	}
	if !strings.Contains(s.status, "reconnecting to dev") {
		t.Errorf("the status says %q, want it to say what is being dialled", s.status)
	}
	if got := s.phaseName(); got != "connecting" {
		t.Errorf("the status bar says %q, want connecting", got)
	}
	close(release)
	waitTable(t, s, 5*time.Second, "the second dial", func() bool { return s.phase == phaseLive })
	waitTable(t, s, 5*time.Second, "the rows of the second dial", func() bool { return len(s.shown) == len(testPods()) })
	if dials != 2 {
		t.Errorf("the window dialled %d times, want two", dials)
	}
	if s.connErr != "" {
		t.Errorf("the error of the failed dial is still %q", s.connErr)
	}
}

func TestTheStatusBarNamesTheStageOfAConnection(t *testing.T) {
	s := newState(func() ([]kube.Context, string, error) { return nil, "", nil }, nil)

	s.phase = phaseConnecting
	s.connectingAt = time.Now()
	if got := s.phaseName(); got != "connecting" {
		t.Errorf("a dial just started says %q, want connecting", got)
	}
	s.connectingAt = time.Now().Add(-3 * time.Second)
	if got := s.phaseName(); got != "connecting 3s" {
		t.Errorf("a dial three seconds in says %q, want connecting 3s", got)
	}

	// The connection answered, the watch has not listed yet.
	s.phase = phaseLive
	s.src = &unsyncedSource{fakeSource: &fakeSource{}}
	if got := s.phaseName(); got != "syncing" {
		t.Errorf("a watch that has not listed yet says %q, want syncing", got)
	}
	s.src = &fakeSource{}
	if got := s.phaseName(); got != "live" {
		t.Errorf("a listed watch says %q, want live", got)
	}

	s.phase = phaseError
	if got := s.phaseName(); got != "offline" {
		t.Errorf("a refused dial says %q, want offline", got)
	}
}

func TestReconnectWithoutAContextSaysSo(t *testing.T) {
	s := newState(func() ([]kube.Context, string, error) { return nil, "", nil }, nil)
	s.active = ""
	s.reconnect()
	if !strings.Contains(s.status, "no context") {
		t.Errorf("the status says %q, want it to say there is no context", s.status)
	}
}
