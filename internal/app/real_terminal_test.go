package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// This test runs the terminal's half of a session against a real cluster: the
// SPDY stream to a container of a real pod, the sizes sent down it, and the end
// of it when the tab closes. The widget itself is covered by the screenshot
// test and the dock's unit tests, so a failure here is the cluster or the
// stream, not the screen:
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterTerminal -v

// TestRealClusterTerminal runs a program in a real pod, reads what it writes,
// tells it the size of the terminal and closes it the way the dock does.
func TestRealClusterTerminal(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	namespace, pod := startTalker(t, client)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)

	src, ok := s.src.(ExecSource)
	if !ok {
		t.Fatalf("the live connection cannot run programs: %T", s.src)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	session, err := src.Exec(ctx, kube.ExecOptions{
		Namespace: namespace,
		Pod:       pod,
		Container: "app",
		Command:   []string{"sh", "-c", "echo kubelens-exec-ok; i=0; while true; do echo tick $i; i=$((i+1)); sleep 1; done"},
	})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	defer session.Close()

	out := readSession(t, session, "kubelens-exec-ok", 30*time.Second)
	t.Logf("the program wrote %q", out)

	// The size goes down the same stream; a program that draws a screen needs
	// it before it writes its first frame.
	if err := session.Resize(100, 30); err != nil {
		t.Fatalf("resize: %v", err)
	}
	if err := session.Resize(120, 40); err != nil {
		t.Fatalf("resize again: %v", err)
	}

	// Closing the tab must end the stream, and with it the SPDY connection.
	start := time.Now()
	if err := session.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case <-session.Done():
		t.Logf("the session ended %v after close", time.Since(start))
	case <-time.After(10 * time.Second):
		t.Fatal("the session outlived its close")
	}

	// A command that exits non-zero reports it, which is what the tab shows.
	second, err := src.Exec(ctx, kube.ExecOptions{
		Namespace: namespace,
		Pod:       pod,
		Container: "app",
		Command:   []string{"sh", "-c", "echo before-failing; exit 3"},
	})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	defer second.Close()
	readSession(t, second, "before-failing", 30*time.Second)
	select {
	case <-second.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("the failing command never ended")
	}
	if err := second.Err(); err == nil || !strings.Contains(err.Error(), "exit code 3") {
		t.Errorf("the failing command ended with %v, want the exit code", err)
	} else {
		t.Logf("the failing command said %q", err)
	}
}

// TestRealClusterTerminalShot draws the real terminal widget over a real
// session: the dock, the emulator and the cluster together, which is what the
// window shows. It needs KUBELENS_SHOT, as the other screenshot tests do:
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real.png mise exec -- go test ./internal/app -run TestRealClusterTerminalShot -v
func TestRealClusterTerminalShot(t *testing.T) {
	realClusterSkip(t)
	base := repoPath(os.Getenv("KUBELENS_SHOT"))
	if base == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to draw the window")
	}

	client := realClient(t)
	namespace, pod := startTalker(t, client)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 1, 60*time.Second)

	s.openTerminal(namespace, pod)
	tab := s.currentTab().(*termTab)
	deadline := time.Now().Add(60 * time.Second)
	var tt *ui.Tester
	for time.Now().Before(deadline) {
		tt = ui.NewTester(s.View, 1440, 900)
		if tab.err != "" {
			t.Fatalf("the terminal failed: %s", tab.err)
		}
		if tab.term != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if tab.term == nil {
		t.Fatal("the terminal never opened")
	}

	// The shell reads what the terminal writes, as a user's typing reaches it.
	for _, command := range []string{"export PS1='$ '", "echo kubelens exec in " + pod, "ls / | head -4"} {
		if _, err := tab.session.Write([]byte(command + "\n")); err != nil {
			t.Fatalf("typing %q: %v", command, err)
		}
		// Drawing is what the terminal's emulator reads its stream with: each
		// frame takes what arrived since the last.
		for i := 0; i < 20; i++ {
			tt = ui.NewTester(s.View, 1440, 900)
			time.Sleep(50 * time.Millisecond)
		}
	}
	if tab.ended || tab.err != "" {
		t.Fatalf("the terminal ended while typing: ended %v, error %q", tab.ended, tab.err)
	}
	if !tt.HasText("Terminal · ") {
		t.Errorf("the dock does not show the terminal's tab; texts %q", tt.Texts())
	}
	shot(t, strings.TrimSuffix(base, ".png")+"-terminal.png", s)
}

func readSession(t *testing.T, session kube.Session, want string, timeout time.Duration) string {
	t.Helper()
	type read struct {
		text string
		err  error
	}
	reads := make(chan read, 8)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := session.Read(buf)
			if n > 0 {
				reads <- read{text: string(buf[:n])}
			}
			if err != nil {
				reads <- read{err: err}
				return
			}
		}
	}()
	var seen strings.Builder
	deadline := time.After(timeout)
	for {
		select {
		case r := <-reads:
			if r.err != nil && r.text == "" {
				t.Fatalf("the session ended before writing %q: %v (read %q)", want, r.err, seen.String())
			}
			seen.WriteString(r.text)
			if strings.Contains(seen.String(), want) {
				return seen.String()
			}
		case <-deadline:
			t.Fatalf("no %q in %q", want, seen.String())
		}
	}
}
