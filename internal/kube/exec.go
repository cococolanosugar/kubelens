package kube

import (
	"context"
	"fmt"
	"io"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
)

// ExecOptions choose the program one container runs for a terminal. The
// command has to be in the container: an image without a shell, as some are,
// fails with the cluster's own message, which the terminal shows as it came.
type ExecOptions struct {
	Namespace string
	Pod       string
	Container string
	Command   []string
}

// Session is one program running in a container, as the two ends of a
// terminal: what the program writes is read from it, what the user types is
// written to it, and Resize tells the cluster how big the screen is. Nothing
// reads the cluster in the main thread: a write never waits on the network, and
// a stalled stream costs keystrokes rather than the window.
type Session interface {
	io.ReadWriteCloser
	// Resize tells the cluster the size of the terminal, in cells.
	Resize(cols, rows int) error
	// Done closes when the program ended or the session was closed.
	Done() <-chan struct{}
	// Err is why the session ended, nil when it ended cleanly. Read it after
	// Done.
	Err() error
}

// streamFn is one stream from the terminal to the cluster, as a test supplies
// it instead of SPDY: it reads what the user typed, writes what the program
// printed, and returns when the stream ends.
type streamFn func(ctx context.Context, stdin io.Reader, stdout io.Writer, sizes remotecommand.TerminalSizeQueue) error

// Exec starts a program in a container of a pod and follows it. Cancelling ctx,
// or closing the session, stops it: the SPDY connection is dropped with it.
func (c *Connection) Exec(ctx context.Context, o ExecOptions) (Session, error) {
	if c.rest == nil {
		return nil, fmt.Errorf("exec into %s/%s: the connection has no configuration", o.Namespace, o.Pod)
	}
	req := c.client.CoreV1().RESTClient().Post().
		Resource("pods").Name(o.Pod).Namespace(o.Namespace).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: o.Container,
			Command:   o.Command,
			Stdin:     true,
			Stdout:    true,
			// A terminal is one stream: with a TTY the cluster writes stderr
			// into stdout, as kubectl -t does, and refuses a separate one.
			TTY: true,
		}, scheme.ParameterCodec)
	exec, err := remotecommand.NewSPDYExecutor(c.rest, "POST", req.URL())
	if err != nil {
		return nil, fmt.Errorf("exec into %s/%s [%s]: %w", o.Namespace, o.Pod, o.Container, err)
	}
	return newSession(ctx, func(ctx context.Context, stdin io.Reader, stdout io.Writer, sizes remotecommand.TerminalSizeQueue) error {
		return exec.StreamWithContext(ctx, remotecommand.StreamOptions{
			Stdin:             stdin,
			Stdout:            stdout,
			Stderr:            nil,
			Tty:               true,
			TerminalSizeQueue: sizes,
		})
	}), nil
}

// newSession runs one stream behind a Session: it adds the pipes and the queue
// of sizes a terminal talks over, so the stream itself is the only thing the
// cluster decides.
func newSession(ctx context.Context, run streamFn) *session {
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(ctx)
	s := &session{
		keys:   newKeyQueue(),
		out:    outR,
		sizes:  make(chan remotecommand.TerminalSize, 1),
		cancel: cancel,
		done:   make(chan struct{}),
	}
	go func() {
		defer close(s.done)
		s.err = run(ctx, s.keys, outW, s)
		outW.Close()
	}()
	return s
}

// session is a Session over one stream.
type session struct {
	keys   *keyQueue
	out    *io.PipeReader
	sizes  chan remotecommand.TerminalSize
	cancel context.CancelFunc
	done   chan struct{}
	err    error
	once   sync.Once
}

// Read reads what the program wrote.
func (s *session) Read(p []byte) (int, error) { return s.out.Read(p) }

// Write writes what the user typed.
func (s *session) Write(p []byte) (int, error) { return s.keys.Write(p) }

// Resize tells the cluster the size of the screen. The newest size wins: a drag
// of the window asks for many, and the program needs only the last.
func (s *session) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 || cols > 0xffff || rows > 0xffff {
		return nil
	}
	size := remotecommand.TerminalSize{Width: uint16(cols), Height: uint16(rows)}
	select {
	case <-s.sizes:
	default:
	}
	select {
	case s.sizes <- size:
	default:
	}
	return nil
}

// Next is what the stream asks for sizes with. It ends when the session does,
// which ends the stream's watcher.
func (s *session) Next() *remotecommand.TerminalSize {
	select {
	case size := <-s.sizes:
		return &size
	case <-s.done:
		return nil
	}
}

// Done closes when the program ended or the session was closed.
func (s *session) Done() <-chan struct{} { return s.done }

// Err is why the session ended, nil when it ended cleanly.
func (s *session) Err() error { return s.err }

// Close ends the session: the command is dropped and the stream closed, and
// with it the SPDY connection the cluster opened for it.
func (s *session) Close() error {
	s.once.Do(func() {
		s.cancel()
		s.keys.Close()
		s.out.Close()
	})
	return nil
}

// keyQueue is the terminal's side of the program's input: writes land in a
// queue and are read by the stream, so typing on the main thread never waits
// for the cluster. A queue nobody reads for a long time drops keystrokes rather
// than grow: the stream is gone by then.
type keyQueue struct {
	ch    chan []byte
	dead  chan struct{}
	once  sync.Once
	rest  []byte // a write a Read did not take whole
	mutex sync.Mutex
}

// keyQueueDepth is how many writes may wait for the stream.
const keyQueueDepth = 256

func newKeyQueue() *keyQueue {
	return &keyQueue{ch: make(chan []byte, keyQueueDepth), dead: make(chan struct{})}
}

// Write queues what the user typed.
func (q *keyQueue) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	buf := make([]byte, len(p))
	copy(buf, p)
	// A closed queue takes nothing: checked first, because a send to a queue
	// with room and a closed queue's signal are both ready at once.
	select {
	case <-q.dead:
		return 0, io.ErrClosedPipe
	default:
	}
	select {
	case q.ch <- buf:
		return len(p), nil
	case <-q.dead:
		return 0, io.ErrClosedPipe
	default:
	}
	return len(p), nil
}

// Read hands the stream what was typed, waiting for it when there is nothing.
func (q *keyQueue) Read(p []byte) (int, error) {
	q.mutex.Lock()
	if len(q.rest) > 0 {
		n := copy(p, q.rest)
		q.rest = q.rest[n:]
		q.mutex.Unlock()
		return n, nil
	}
	q.mutex.Unlock()
	for {
		select {
		case buf := <-q.ch:
			q.mutex.Lock()
			n := copy(p, buf)
			q.rest = buf[n:]
			q.mutex.Unlock()
			return n, nil
		case <-q.dead:
			return 0, io.EOF
		}
	}
}

// Close ends the queue: a write after it fails, and a read returns EOF.
func (q *keyQueue) Close() {
	q.once.Do(func() { close(q.dead) })
}
