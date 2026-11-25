package app

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterPortForward reaches a pod's HTTP server through a forward on
// this machine, on both loopbacks, from the dock: the tab, the cluster's
// stream and the listener, and the plain refusal of a port already taken.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterPortForward -v

func TestRealClusterPortForward(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	namespace, pod := startHTTP(t, client)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 1, 60*time.Second)

	// The dock's own path: the chosen pod, its port, and the session it opens.
	s.rowIdx = 0
	s.selectRow()
	s.openForwardSelected()
	tab, ok := s.currentTab().(*forwardTab)
	if !ok {
		t.Fatalf("the dock shows %T, want the port forwards", s.currentTab())
	}
	tab.remote = "8080"
	s.startForwardFromForm(tab)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if tab.err != "" {
			t.Fatalf("the forward failed: %s", tab.err)
		}
		if len(tab.sessions) == 1 && tab.sessions[0].forward != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	session := tab.sessions[0]
	if session.forward == nil {
		t.Fatal("the forward never opened")
	}
	local := session.local
	t.Logf("forwarding %d -> %s/%s:8080", local, namespace, pod)

	// Both loopbacks the forward binds reach the pod, as kubectl's do.
	for _, address := range []string{"127.0.0.1", "::1"} {
		body := getThrough(t, fmt.Sprintf("http://%s/hello.txt", net.JoinHostPort(address, fmt.Sprint(local))))
		if !strings.Contains(body, "kubelens-forward") {
			t.Errorf("%s got %q, want the file the pod serves", address, body)
		}
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-forward.png", s)
	}

	// A local port that is taken is refused before any stream opens.
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer taken.Close()
	busy := taken.Addr().(*net.TCPAddr).Port
	src, ok := s.src.(ForwardSource)
	if !ok {
		t.Fatalf("the live connection cannot forward ports: %T", s.src)
	}
	_, err = src.Forward(s.ctx, kube.ForwardOptions{
		Namespace: namespace, Pod: pod, RemotePort: 8080, LocalPort: busy,
	})
	if err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Errorf("forwarding to a taken port said %v, want it plainly", err)
	}

	// Stopping from the dock ends the listener: the port stops answering.
	if err := session.forward.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	select {
	case <-session.forward.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the forward outlived its stop")
	}
	if _, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(local)), time.Second); err == nil {
		t.Error("the local port still answers after the forward stopped")
	}
}

// getThrough reads an HTTP body through a forwarded port.
func getThrough(t *testing.T, url string) string {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err != nil {
		t.Fatalf("reading %s: %v", url, err)
	}
	return string(body)
}
