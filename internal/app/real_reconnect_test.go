package app

import (
	"testing"
	"time"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterReconnect puts the real cluster's table back with F5: the rows
// leave while the window dials again, and come back from the new connection.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterReconnect -v

func TestRealClusterReconnect(t *testing.T) {
	realClusterSkip(t)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.setKind(kube.KindPods)
	s.flush()
	waitAnyRows(t, s, 60*time.Second)
	before := len(s.shown)
	context := s.active

	s.reconnect()
	if s.phase != phaseConnecting {
		t.Fatalf("reconnect left the phase %v, want connecting", s.phase)
	}
	if len(s.shown) != 0 {
		t.Errorf("the table kept %d rows of the connection left behind", len(s.shown))
	}
	if got := s.phaseName(); got != "connecting" {
		t.Errorf("the status bar says %q, want connecting", got)
	}

	waitSynced(t, s, 30*time.Second)
	waitAnyRows(t, s, 30*time.Second)
	if len(s.shown) != before {
		t.Errorf("the reconnect shows %d pods, want the %d it showed before", len(s.shown), before)
	}
	if s.active != context {
		t.Errorf("the reconnect landed on %q, want %q", s.active, context)
	}
	t.Logf("reconnected to %s: %d pods again", context, len(s.shown))
}

// waitAnyRows drives the state until the table holds a row, or fails: a real
// cluster's count is not the test's to choose.
func waitAnyRows(t *testing.T, s *State, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if s.phase == phaseError {
			t.Fatalf("connection failed: %s", s.connErr)
		}
		if len(s.shown) > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the table stayed empty for %s", timeout)
}
