package kube

import (
	"fmt"
	"sort"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/duration"
	"k8s.io/client-go/tools/cache"

	"github.com/xushc/kubelens/internal/model"
)

// podSource is the window's copy of the pods it watches. The watch goroutine
// writes it as events come, the window reads it once per frame: an event only
// marks the source changed, and Take rebuilds the rows, so a cluster that
// sends a thousand events a second still costs one rebuild per frame
// (DESIGN §4.2).
type podSource struct {
	mu      sync.Mutex
	objects map[string]*corev1.Pod
	changed bool
}

func newPodSource() *podSource {
	return &podSource{objects: map[string]*corev1.Pod{}}
}

// onAdd, onUpdate and onDelete are the informer's handlers. The objects they
// are given belong to the informer, which never changes one in place: a
// change arrives as a new object, so the source only keeps the pointer.
func (p *podSource) onAdd(obj any) { p.put(obj) }

func (p *podSource) onUpdate(_, obj any) { p.put(obj) }

func (p *podSource) onDelete(obj any) {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = tombstone.Obj
	}
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.objects, pod.Namespace+"/"+pod.Name)
	p.changed = true
}

// put records a pod, leaving a tombstoned (unknown) object out.
func (p *podSource) put(obj any) {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.objects[pod.Namespace+"/"+pod.Name] = pod
	p.changed = true
}

// get returns the pod the source holds, for the detail panel.
func (p *podSource) get(namespace, name string) (*corev1.Pod, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pod, ok := p.objects[namespace+"/"+name]
	return pod, ok
}

// take returns the rows of every pod the source holds and whether anything
// changed since the last call. It reports no rows when nothing changed, so the
// caller keeps the table it already has.
func (p *podSource) take() ([]model.Row, bool) {
	p.mu.Lock()
	changed := p.changed
	p.changed = false
	objects := make([]*corev1.Pod, 0, len(p.objects))
	if changed {
		for _, pod := range p.objects {
			objects = append(objects, pod)
		}
	}
	p.mu.Unlock()
	if !changed {
		return nil, false
	}

	now := time.Now()
	rows := make([]model.Row, 0, len(objects))
	for _, pod := range objects {
		rows = append(rows, podRow(pod, now))
	}
	// A stable order before the table sorts as the user asked, so the first
	// frame of a namespace switch is not in map order.
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Namespace != rows[j].Namespace {
			return rows[i].Namespace < rows[j].Namespace
		}
		return rows[i].Name < rows[j].Name
	})
	return rows, true
}

// podRow is what a table shows of one pod, the way kubectl shows it.
func podRow(pod *corev1.Pod, now time.Time) model.Row {
	ready, total, restarts := podCounts(pod)
	status := podStatus(pod)
	node := pod.Spec.NodeName
	if node == "" {
		node = "<none>"
	}
	return model.Row{
		Namespace: pod.Namespace,
		Name:      pod.Name,
		Status:    status,
		Created:   pod.CreationTimestamp.Time,
		Values: map[string]string{
			model.KeyName:      pod.Name,
			model.KeyNamespace: pod.Namespace,
			model.KeyReady:     fmt.Sprintf("%d/%d", ready, total),
			model.KeyStatus:    status,
			model.KeyRestarts:  fmt.Sprint(restarts),
			model.KeyAge:       duration.HumanDuration(now.Sub(pod.CreationTimestamp.Time)),
			model.KeyNode:      node,
		},
	}
}

// podCounts reports how many of the pod's containers are ready, how many it
// has, and how often its containers restarted in total.
func podCounts(pod *corev1.Pod) (ready, total int, restarts int32) {
	total = len(pod.Spec.Containers)
	for _, status := range pod.Status.ContainerStatuses {
		if status.Ready {
			ready++
		}
		restarts += status.RestartCount
	}
	return ready, total, restarts
}

// podStatus names the pod's state as kubectl does: a waiting container's
// reason, as CrashLoopBackOff, says more than the phase it happens in.
func podStatus(pod *corev1.Pod) string {
	if pod.DeletionTimestamp != nil {
		return "Terminating"
	}
	reason := string(pod.Status.Phase)
	if pod.Status.Reason != "" {
		reason = pod.Status.Reason
	}
	for _, status := range pod.Status.InitContainerStatuses {
		if waiting := status.State.Waiting; waiting != nil && waiting.Reason != "" {
			reason = waiting.Reason
		}
	}
	for _, status := range pod.Status.ContainerStatuses {
		if waiting := status.State.Waiting; waiting != nil && waiting.Reason != "" {
			reason = waiting.Reason
		}
	}
	if reason == "" {
		return "Unknown"
	}
	return reason
}
