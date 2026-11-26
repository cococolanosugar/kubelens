package model

import "time"

// Detail is what the detail panel shows of one object, whatever kind it is: the
// parts every kind has, the fields that kind adds, and its YAML. The data layer
// fills it once when the panel opens, rather than per frame, so the view only
// lays out strings it was given.
type Detail struct {
	// Kind is the object's kind, as the panel titles it: "Pod", "Deployment".
	Kind      string
	Namespace string
	Name      string

	// Status is the headline state, as a table's status column shows it.
	Status string
	// Age is how long ago the object was created, and Created when.
	Age     string
	Created time.Time

	// Fields are the labelled values this kind shows, in order.
	Fields []Label
	// Containers and Conditions are a pod's own, empty for other kinds.
	Containers []ContainerDetail
	Conditions []ConditionDetail
	// Labels are the object's labels, by name.
	Labels []Label

	// YAML is the object as the cluster holds it, for the read-only tab.
	YAML string

	// Paused and Revision describe a rollout, and are zero for every other
	// kind: a Deployment's controller can be paused, and its pods are on a
	// revision the controller counts.
	Paused   bool
	Revision int
}

// Label is one named value: a field of a kind, or one of an object's labels.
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
