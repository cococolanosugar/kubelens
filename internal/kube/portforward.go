package kube

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"

	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
)

// ForwardOptions choose a port of a pod to reach from this machine. LocalPort
// zero asks the system for a free one; a port that is taken is an error, not a
// silent failure.
type ForwardOptions struct {
	Namespace  string
	Pod        string
	RemotePort int
	LocalPort  int
}

// Forwarder is one running port forward: the local port it listens on, the way
// to stop it and how it ended.
type Forwarder interface {
	// LocalPort is the port the forward listens on, now that it is ready.
	LocalPort() int
	// Stop closes the listener and the stream the cluster opened for it.
	Stop() error
	// Done closes when the forward stopped, by Stop or by a failure.
	Done() <-chan struct{}
	// Err is why it stopped by itself, nil when it was stopped on purpose.
	Err() error
}

// Forward forwards a port of a pod to this machine, on the loopback of both
// address families where the system has them, as kubectl port-forward does.
func (c *Connection) Forward(ctx context.Context, o ForwardOptions) (Forwarder, error) {
	if c.rest == nil {
		return nil, fmt.Errorf("forward to %s/%s: the connection has no configuration", o.Namespace, o.Pod)
	}
	if o.RemotePort <= 0 || o.RemotePort > 65535 {
		return nil, fmt.Errorf("forward to %s/%s: %d is not a port", o.Namespace, o.Pod, o.RemotePort)
	}
	if o.LocalPort < 0 || o.LocalPort > 65535 {
		return nil, fmt.Errorf("forward to %s/%s: %d is not a local port", o.Namespace, o.Pod, o.LocalPort)
	}
	if o.LocalPort > 0 {
		// Say it plainly before the stream opens: a port in use is the most
		// common reason a forward fails, and the cluster's error would not
		// mention it.
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(o.LocalPort)))
		if err != nil {
			return nil, fmt.Errorf("local port %d is already in use: %w", o.LocalPort, err)
		}
		listener.Close()
	}

	req := c.client.CoreV1().RESTClient().Post().
		Resource("pods").Namespace(o.Namespace).Name(o.Pod).SubResource("portforward")
	transport, upgrader, err := spdy.RoundTripperFor(c.rest)
	if err != nil {
		return nil, fmt.Errorf("forward to %s/%s: %w", o.Namespace, o.Pod, err)
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, "POST", req.URL())

	stop := make(chan struct{})
	ready := make(chan struct{})
	var errOut syncBuffer
	ports := []string{fmt.Sprintf("%d:%d", o.LocalPort, o.RemotePort)}
	fw, err := portforward.NewOnAddresses(dialer, forwardAddresses(), ports, stop, ready, io.Discard, &errOut)
	if err != nil {
		return nil, fmt.Errorf("forward to %s/%s: %w", o.Namespace, o.Pod, err)
	}
	f := &forwarder{fw: fw, stop: stop, done: make(chan struct{}), out: &errOut}
	go func() {
		defer close(f.done)
		f.err = fw.ForwardPorts()
	}()
	select {
	case <-ready:
	case <-f.done:
		// It failed before it was ready: the pod is not running, the cluster
		// refused, or the port went away between the probe and now.
		return nil, fmt.Errorf("forward to %s/%s port %d: %s", o.Namespace, o.Pod, o.RemotePort, f.reason())
	case <-ctx.Done():
		close(stop)
		return nil, fmt.Errorf("forward to %s/%s: %w", o.Namespace, o.Pod, ctx.Err())
	}
	forwarded, err := fw.GetPorts()
	if err != nil {
		close(stop)
		return nil, fmt.Errorf("forward to %s/%s: %w", o.Namespace, o.Pod, err)
	}
	if len(forwarded) > 0 {
		f.local = int(forwarded[0].Local)
	}
	return f, nil
}

// forwardAddresses are the addresses the forward listens on: the loopback of
// both families, so a client that says localhost reaches it whichever it
// resolves to, as kubectl binds them.
func forwardAddresses() []string {
	addresses := []string{"127.0.0.1"}
	if probe, err := net.Listen("tcp", "[::1]:0"); err == nil {
		probe.Close()
		// The forwarder takes bare addresses and brackets them itself.
		addresses = append(addresses, "::1")
	}
	return addresses
}

// forwarder is the Forwarder over client-go's: it reports the port once the
// forward is ready, and keeps what the forward said when it stopped.
type forwarder struct {
	fw    *portforward.PortForwarder
	stop  chan struct{}
	done  chan struct{}
	out   *syncBuffer
	local int
	err   error
	once  sync.Once
}

func (f *forwarder) LocalPort() int        { return f.local }
func (f *forwarder) Done() <-chan struct{} { return f.done }
func (f *forwarder) Err() error            { return f.err }
func (f *forwarder) Stop() error {
	f.once.Do(func() { close(f.stop) })
	return nil
}

// reason says why a forward that never became ready failed, in the words of the
// port forwarder when it had any: "lost connection to pod" says more than a
// timeout.
func (f *forwarder) reason() string {
	if said := f.out.String(); said != "" {
		return said
	}
	if f.err != nil {
		return f.err.Error()
	}
	return "the pod did not answer"
}

// syncBuffer collects what the port forwarder prints, from its own goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
