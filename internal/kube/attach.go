package kube

import (
	"context"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
)

// AttachOptions choose the container of a pod whose running program is
// followed. Attach is not exec: it connects to what the container already runs
// rather than starting something, so it has no command, and leaving it drops
// the stream without touching the program.
type AttachOptions struct {
	Namespace string
	Pod       string
	Container string
}

// Attach follows the program running in a container: what it prints is read
// from the session, what the user types is written to it. The container has no
// terminal in this mode, so its output is plain text rather than a screen the
// program redraws, and closing the session detaches rather than ends anything.
//
// Attaching needs a program that writes: an image that prints nothing gives a
// session that opens and stays quiet, which is the container's answer, not a
// failure of the connection.
func (c *Connection) Attach(ctx context.Context, o AttachOptions) (Session, error) {
	if c.rest == nil {
		return nil, fmt.Errorf("attach to %s/%s: the connection has no configuration", o.Namespace, o.Pod)
	}
	req := c.client.CoreV1().RESTClient().Post().
		Resource("pods").Name(o.Pod).Namespace(o.Namespace).SubResource("attach").
		VersionedParams(&corev1.PodAttachOptions{
			Container: o.Container,
			Stdin:     true,
			Stdout:    true,
			Stderr:    true,
			// No TTY: the program is already running and may not have one, and
			// a terminal asked for it is an error the cluster would refuse.
			TTY: false,
		}, scheme.ParameterCodec)
	attach, err := remotecommand.NewSPDYExecutor(c.rest, "POST", req.URL())
	if err != nil {
		return nil, fmt.Errorf("attach to %s/%s [%s]: %w", o.Namespace, o.Pod, o.Container, err)
	}
	return newSession(ctx, func(ctx context.Context, stdin io.Reader, stdout io.Writer, sizes remotecommand.TerminalSizeQueue) error {
		// Without a TTY the cluster keeps the two outputs apart; both are the
		// session's text, so they share the screen in the order they arrive.
		return attach.StreamWithContext(ctx, remotecommand.StreamOptions{
			Stdin:  stdin,
			Stdout: stdout,
			Stderr: stdout,
			Tty:    false,
		})
	}), nil
}
