package kube

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"

	"github.com/xushc/kubelens/internal/model"
)

// podRow is what a table shows of one pod, the way kubectl shows it.
func podRow(obj any) model.Row {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return model.Row{}
	}
	return podRowOf(pod, time.Now())
}

// podRowOf builds the row of a pod, its age from now.
func podRowOf(pod *corev1.Pod, now time.Time) model.Row {
	ready, total, restarts := podCounts(pod)
	status := podStatus(pod)
	node := pod.Spec.NodeName
	if node == "" {
		node = "<none>"
	}
	return rowOf(pod, status, pod.CreationTimestamp.Time, map[string]string{
		model.KeyReady:    fmt.Sprintf("%d/%d", ready, total),
		model.KeyRestarts: fmt.Sprint(restarts),
		model.KeyNode:     node,
	})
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
