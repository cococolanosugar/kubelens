package kube

import (
	"context"
	"io"
	"testing"
	"time"

	"k8s.io/client-go/tools/remotecommand"
)

// A session is the terminal's end of a program in a container: what the program
// writes, what the user types and the size of the screen, over a stream that
// tests supply instead of SPDY.

func TestASessionCarriesOutputInAndKeysOut(t *testing.T) {
	sizes := make(chan remotecommand.TerminalSize, 1)
	typed := make(chan string, 1)
	s := newSession(context.Background(), func(ctx context.Context, stdin io.Reader, stdout io.Writer, queue remotecommand.TerminalSizeQueue) error {
		if _, err := io.WriteString(stdout, "ready\r\n"); err != nil {
			return err
		}
		if size := queue.Next(); size != nil {
			sizes <- *size
		}
		buf := make([]byte, 64)
		n, err := stdin.Read(buf)
		if n > 0 {
			typed <- string(buf[:n])
		}
		return err
	})

	line := make([]byte, len("ready\r\n"))
	if _, err := io.ReadFull(s, line); err != nil {
		t.Fatalf("reading what the program wrote: %v", err)
	}
	if string(line) != "ready\r\n" {
		t.Errorf("read %q, want what the program wrote", line)
	}

	if err := s.Resize(120, 40); err != nil {
		t.Fatalf("resize: %v", err)
	}
	select {
	case size := <-sizes:
		if size.Width != 120 || size.Height != 40 {
			t.Errorf("the stream got %dx%d, want 120x40", size.Width, size.Height)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the size never reached the stream")
	}

	if _, err := s.Write([]byte("ls\n")); err != nil {
		t.Fatalf("writing keys: %v", err)
	}
	select {
	case got := <-typed:
		if got != "ls\n" {
			t.Errorf("the program read %q, want the keys typed", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the keys never reached the program")
	}

	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the session did not end after Close")
	}
	if err := s.Err(); err != nil {
		t.Errorf("a session closed on purpose ended with %v", err)
	}
}

// TestAWriteAfterCloseSaysTheSessionIsGone: the terminal keeps typing for a
// frame after the tab closed; that must fail rather than block or panic.
func TestAWriteAfterCloseIsRefused(t *testing.T) {
	s := newSession(context.Background(), func(ctx context.Context, stdin io.Reader, stdout io.Writer, queue remotecommand.TerminalSizeQueue) error {
		<-ctx.Done()
		return ctx.Err()
	})
	s.Close()
	<-s.Done()
	if _, err := s.Write([]byte("x")); err == nil {
		t.Fatal("a closed session took a keystroke")
	}
	if err := s.Resize(80, 24); err != nil {
		t.Errorf("resize after close: %v", err)
	}
}

// TestResizeKeepsTheNewestSize: dragging the window asks for many sizes, and a
// program that is slow to read them needs the last one, not the first.
func TestResizeKeepsTheNewestSize(t *testing.T) {
	s := newSession(context.Background(), func(ctx context.Context, stdin io.Reader, stdout io.Writer, queue remotecommand.TerminalSizeQueue) error {
		<-ctx.Done()
		return nil
	})
	defer s.Close()
	for _, size := range [][2]int{{10, 10}, {20, 20}, {120, 40}} {
		if err := s.Resize(size[0], size[1]); err != nil {
			t.Fatalf("resize %v: %v", size, err)
		}
	}
	impl := s
	select {
	case got := <-impl.sizes:
		if got.Width != 120 || got.Height != 40 {
			t.Errorf("the queue holds %dx%d, want the newest size", got.Width, got.Height)
		}
	default:
		t.Fatal("no size is waiting for the stream")
	}
	// A size of zero cells is what a hidden dock reports: it is not a size.
	if err := s.Resize(0, 0); err != nil {
		t.Errorf("resize to zero: %v", err)
	}
	select {
	case got := <-impl.sizes:
		t.Errorf("a zero size was queued: %dx%d", got.Width, got.Height)
	default:
	}
}
