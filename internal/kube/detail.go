package kube

import (
	"fmt"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/duration"
	sigyaml "sigs.k8s.io/yaml"

	"github.com/xushc/kubelens/internal/model"
)

// PodDetail reads the panel's view of one pod, including its YAML. The caller
// builds it once when the panel opens: marshalling an object is not work for a
// frame (DESIGN §4.2).
func PodDetail(pod *corev1.Pod) model.PodDetail {
	ready, total, restarts := podCounts(pod)
	age := duration.HumanDuration(time.Since(pod.CreationTimestamp.Time))
	detail := model.PodDetail{
		Namespace:      pod.Namespace,
		Name:           pod.Name,
		Status:         podStatus(pod),
		Ready:          fmt.Sprintf("%d/%d", ready, total),
		Restarts:       restarts,
		Node:           orNone(pod.Spec.NodeName),
		PodIP:          orNone(pod.Status.PodIP),
		HostIP:         orNone(pod.Status.HostIP),
		QoS:            orNone(string(pod.Status.QOSClass)),
		ServiceAccount: orNone(pod.Spec.ServiceAccountName),
		Created:        pod.CreationTimestamp.Time,
		Age:            age,
		Labels:         podLabels(pod),
		Containers:     containerDetails(pod),
		Conditions:     conditionDetails(pod),
		YAML:           podYAML(pod),
	}
	return detail
}

// orNone shows an empty field as kubectl does, rather than as a blank.
func orNone(s string) string {
	if s == "" {
		return "<none>"
	}
	return s
}

// podLabels lists the labels by name.
func podLabels(pod *corev1.Pod) []model.Label {
	labels := make([]model.Label, 0, len(pod.Labels))
	for name, value := range pod.Labels {
		labels = append(labels, model.Label{Name: name, Value: value})
	}
	sort.Slice(labels, func(i, j int) bool { return labels[i].Name < labels[j].Name })
	return labels
}

// containerDetails describes each container of the pod, its image and where it
// stands.
func containerDetails(pod *corev1.Pod) []model.ContainerDetail {
	statuses := make(map[string]corev1.ContainerStatus, len(pod.Status.ContainerStatuses))
	for _, status := range pod.Status.ContainerStatuses {
		statuses[status.Name] = status
	}
	details := make([]model.ContainerDetail, 0, len(pod.Spec.Containers))
	for _, container := range pod.Spec.Containers {
		status := statuses[container.Name]
		details = append(details, model.ContainerDetail{
			Name:     container.Name,
			Image:    container.Image,
			State:    containerState(status),
			Ready:    status.Ready,
			Restarts: status.RestartCount,
		})
	}
	return details
}

// containerState says where a container stands, as kubectl describes it.
func containerState(status corev1.ContainerStatus) string {
	switch {
	case status.State.Running != nil:
		return "Running since " + duration.HumanDuration(time.Since(status.State.Running.StartedAt.Time))
	case status.State.Waiting != nil:
		if reason := status.State.Waiting.Reason; reason != "" {
			return "Waiting: " + reason
		}
		return "Waiting"
	case status.State.Terminated != nil:
		if reason := status.State.Terminated.Reason; reason != "" {
			return "Terminated: " + reason
		}
		return "Terminated"
	default:
		return "Unknown"
	}
}

// conditionDetails describes each condition the cluster reports.
func conditionDetails(pod *corev1.Pod) []model.ConditionDetail {
	details := make([]model.ConditionDetail, 0, len(pod.Status.Conditions))
	for _, condition := range pod.Status.Conditions {
		details = append(details, model.ConditionDetail{
			Type:   string(condition.Type),
			Status: string(condition.Status),
			Reason: condition.Reason,
		})
	}
	return details
}

// podYAML is the object as the cluster holds it, the way `kubectl get -o yaml`
// prints it, for the read-only tab. The typed client leaves the item's kind and
// version empty, so they are set here: a YAML without them is not the object.
func podYAML(pod *corev1.Pod) string {
	object := pod.DeepCopy()
	object.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}
	data, err := sigyaml.Marshal(object)
	if err != nil {
		return "# the object could not be written as YAML: " + err.Error()
	}
	return string(data)
}
