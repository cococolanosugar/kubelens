package model

import "time"

// PodDetail is what the detail panel shows of one pod. The data layer fills it
// once when the panel opens, rather than per frame, so the view only lays out
// strings it was given.
type PodDetail struct {
	Namespace string
	Name      string

	// Headline state, as the table's status column shows it.
	Status   string
	Ready    string
	Restarts int32

	Node           string
	PodIP          string
	HostIP         string
	QoS            string
	ServiceAccount string

	Created time.Time
	Age     string

	Labels     []Label
	Containers []ContainerDetail
	Conditions []ConditionDetail

	// YAML is the object as the cluster holds it, for the read-only tab.
	YAML string
}

// Label is one of the object's labels, in the order the panel shows them.
type Label struct {
	Name  string
	Value string
}

// ContainerDetail is one container of a pod.
type ContainerDetail struct {
	Name     string
	Image    string
	State    string // Running, Waiting: CrashLoopBackOff, Terminated: Completed
	Ready    bool
	Restarts int32
}

// ConditionDetail is one of a pod's conditions.
type ConditionDetail struct {
	Type   string
	Status string
	Reason string
}
