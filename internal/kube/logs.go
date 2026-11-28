package kube

import (
	"context"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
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
	// SinceSeconds limits returned logs to the most recent duration when > 0.
	SinceSeconds int64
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
	// CPURequest and CPULimit are in cores, 0 when the container names none:
	// they are where a metric chart draws the lines the usage is judged by.
	CPURequest, CPULimit float64
	// MemoryRequest and MemoryLimit are in bytes, 0 when none is named.
	MemoryRequest, MemoryLimit float64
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
			container := Container{
				Name:     spec.Name,
				Image:    spec.Image,
				Ready:    s.Ready,
				Restarts: s.RestartCount,
				Init:     init,
			}
			// A quantity that is not there is a nil pointer, which is not the
			// same as zero: zero asks for nothing, absent asks for nothing but
			// is also not a line to draw.
			if request := spec.Resources.Requests; request != nil {
				container.CPURequest = coresOf(request[corev1.ResourceCPU])
				container.MemoryRequest = float64(request.Memory().Value())
			}
			if limit := spec.Resources.Limits; limit != nil {
				container.CPULimit = coresOf(limit[corev1.ResourceCPU])
				container.MemoryLimit = float64(limit.Memory().Value())
			}
			containers = append(containers, container)
		}
	}
	read(pod.Spec.InitContainers, true)
	read(pod.Spec.Containers, false)
	return containers, nil
}

// coresOf reads a CPU quantity in cores, as the metrics count it: 250m is a
// quarter of a core.
func coresOf(q resource.Quantity) float64 {
	return float64(q.MilliValue()) / 1000
}

// OpenLogs opens a following stream of one container's logs, stamped with the
// time each line was written. The caller cancels ctx to stop reading; the
// stream ends by itself when the container stops, and reports the failure when
// the cluster refuses to stream it, as for a pod that has not started.
func (c *Connection) OpenLogs(ctx context.Context, o LogOptions) (io.ReadCloser, error) {
	opts := &corev1.PodLogOptions{
		Container:  o.Container,
		Follow:     true,
		Previous:   o.Previous,
		Timestamps: true,
	}
	if o.SinceSeconds > 0 {
		since := o.SinceSeconds
		opts.SinceSeconds = &since
	} else {
		tail := o.TailLines
		opts.TailLines = &tail
	}
	req := c.client.CoreV1().Pods(o.Namespace).GetLogs(o.Pod, opts)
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

// CanWorkloadLogs reports whether kind owns pods whose logs can be aggregated.
func CanWorkloadLogs(kind string) bool {
	switch kind {
	case KindDeployments, KindStatefulSets, KindDaemonSets, KindReplicaSets, KindJobs:
		return true
	default:
		return false
	}
}

// WorkloadPods lists pod names currently matching a workload controller's selector.
func (c *Connection) WorkloadPods(ctx context.Context, kind, namespace, name string) ([]string, error) {
	var sel *metav1.LabelSelector
	switch kind {
	case KindDeployments:
		d, err := c.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("read deployment %s/%s: %w", namespace, name, err)
		}
		sel = d.Spec.Selector
	case KindStatefulSets:
		s, err := c.client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("read statefulset %s/%s: %w", namespace, name, err)
		}
		sel = s.Spec.Selector
	case KindDaemonSets:
		ds, err := c.client.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("read daemonset %s/%s: %w", namespace, name, err)
		}
		sel = ds.Spec.Selector
	case KindReplicaSets:
		rs, err := c.client.AppsV1().ReplicaSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("read replicaset %s/%s: %w", namespace, name, err)
		}
		sel = rs.Spec.Selector
	case KindJobs:
		j, err := c.client.BatchV1().Jobs(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("read job %s/%s: %w", namespace, name, err)
		}
		sel = j.Spec.Selector
	default:
		return nil, fmt.Errorf("workload logs: unsupported kind %s", kind)
	}
	if sel == nil {
		return nil, nil
	}
	selector, err := metav1.LabelSelectorAsSelector(sel)
	if err != nil {
		return nil, fmt.Errorf("selector for %s %s/%s: %w", kind, namespace, name, err)
	}
	pods, err := c.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: selector.String(),
	})
	if err != nil {
		return nil, fmt.Errorf("list pods for %s %s/%s: %w", kind, namespace, name, err)
	}
	out := make([]string, 0, len(pods.Items))
	for i := range pods.Items {
		if selector.Matches(labels.Set(pods.Items[i].Labels)) {
			out = append(out, pods.Items[i].Name)
		}
	}
	return out, nil
}
