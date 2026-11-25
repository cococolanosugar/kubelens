package kube

import (
	"context"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// LogOptions choose the stream of one container's logs.
type LogOptions struct {
	Namespace string
	Pod       string
	Container string
	// TailLines is how much of what the container already wrote a stream
	// starts with, before it follows what it writes next.
	TailLines int64
	// Previous reads the logs of the container's last run rather than the one
	// running now, which is what a crash loop needs: the run that died.
	Previous bool
}

// Container is one container of a pod, as a log tab lists them: its name and
// the image and restart count that explain what it is doing. Init containers
// are listed first, marked as such: their logs say why a pod never got to run
// the containers it is meant to serve with.
type Container struct {
	Name     string
	Image    string
	Ready    bool
	Restarts int32
	// Init reports an init container rather than one of the pod's own.
	Init bool
}

// PodContainers reads a pod's containers from the API server rather than from
// the watch: the watch may be pointed at another kind, and the log tab needs
// the containers of the pod it reads.
func (c *Connection) PodContainers(ctx context.Context, namespace, name string) ([]Container, error) {
	pod, err := c.client.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	status := map[string]corev1.ContainerStatus{}
	for _, s := range pod.Status.InitContainerStatuses {
		status[s.Name] = s
	}
	for _, s := range pod.Status.ContainerStatuses {
		status[s.Name] = s
	}
	containers := make([]Container, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers))
	read := func(specs []corev1.Container, init bool) {
		for _, spec := range specs {
			s := status[spec.Name]
			containers = append(containers, Container{
				Name:     spec.Name,
				Image:    spec.Image,
				Ready:    s.Ready,
				Restarts: s.RestartCount,
				Init:     init,
			})
		}
	}
	read(pod.Spec.InitContainers, true)
	read(pod.Spec.Containers, false)
	return containers, nil
}

// OpenLogs opens a following stream of one container's logs, stamped with the
// time each line was written. The caller cancels ctx to stop reading; the
// stream ends by itself when the container stops, and reports the failure when
// the cluster refuses to stream it, as for a pod that has not started.
func (c *Connection) OpenLogs(ctx context.Context, o LogOptions) (io.ReadCloser, error) {
	tail := o.TailLines
	req := c.client.CoreV1().Pods(o.Namespace).GetLogs(o.Pod, &corev1.PodLogOptions{
		Container:  o.Container,
		Follow:     true,
		Previous:   o.Previous,
		Timestamps: true,
		TailLines:  &tail,
	})
	stream, err := req.Stream(ctx)
	if err != nil {
		// client-go leaves a failed stream open: close it so the connection
		// does not leak, then say which pod and container failed.
		if stream != nil {
			stream.Close()
		}
		return nil, fmt.Errorf("logs of %s/%s [%s]: %w", o.Namespace, o.Pod, o.Container, err)
	}
	return stream, nil
}
