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
	// Annotations are the object's annotations, sorted by name.
	Annotations []Label
	// Links are related cluster objects (owners, scheduled node, backend
	// services, PVCs) that the detail panel can navigate to directly.
	Links []Link
	// SecretData holds Secret keys and decoded values; Overview masks values by
	// default until explicitly revealed by the user.
	SecretData []SecretEntry
	// ConfigData holds non-sensitive ConfigMap entries for Overview preview.
	ConfigData []Label
	// Ports lists container or service ports available for one-click forwarding.
	Ports []PortDetail
	// Volumes lists a pod's configured volumes (PVC, ConfigMap, Secret, EmptyDir, etc.).
	Volumes []VolumeDetail
	// Scheduling holds Pod scheduling attributes (NodeSelector, PriorityClass, RuntimeClass, etc.).
	Scheduling []Label
	// Tolerations holds formatted Pod tolerations (key=value:Effect).
	Tolerations []string
	// Taints holds Node taints (Key, Value, Effect).
	Taints []TaintDetail
	// IngressRules holds structured HTTP routing rules on an Ingress.
	IngressRules []IngressRuleDetail
	// NetworkPolicyRules summarizes Ingress and Egress rules on a NetworkPolicy.
	NetworkPolicyRules []string
	// PolicyRules holds permission rules on a Role or ClusterRole.
	PolicyRules []PolicyRuleDetail
	// ReleaseNotes holds Helm release status notes shown in Overview.
	ReleaseNotes string
	// Selector carries label selectors for workloads and services so the detail
	// panel can list matching pods directly.
	Selector map[string]string
	// PodClaims are the DRA claims a pod references. Empty when it uses none.
	PodClaims []PodClaim
	// DRADevices are devices a ResourceClaim was allocated, or that a
	// ResourceSlice publishes. A node's devices are loaded separately.
	DRADevices []DRADevice

	// YAML is the object as the cluster holds it, for the read-only tab.
	YAML string

	// Paused and Revision describe a rollout, and are zero for every other
	// kind: a Deployment's controller can be paused, and its pods are on a
	// revision the controller counts.
	Paused   bool
	Revision int
}

// PodClaim is one Dynamic Resource Allocation claim a pod uses.
type PodClaim struct {
	// Name is the pod-local name (spec.resourceClaims[].name).
	Name string
	// Source is "claim" when the pod names a ResourceClaim, or "template"
	// when it names a ResourceClaimTemplate.
	Source string
	// Ref is that object's name.
	Ref string
	// Claim is the ResourceClaim object. A template leaves it empty until the
	// control plane writes the generated name into pod status.
	Claim string
	// Containers lists the containers that request this claim, comma-separated.
	Containers string
	// State is Pending, Allocated, or Allocated (reserved: N) when the claim
	// object has been read. Empty until then.
	State string
}

// DRADevice is one device published by a ResourceSlice or allocated to a claim.
type DRADevice struct {
	Name       string
	Driver     string
	Pool       string
	Attributes string
	Capacity   string
	Taints     string
	Claim      string
	ClaimNS    string
	Health     string
}

// Link identifies a related Kubernetes object reachable from the detail panel.
type Link struct {
	Label     string
	Kind      string
	Namespace string
	Name      string
}

// SecretEntry holds one key of a Secret with its decoded value and byte size.
type SecretEntry struct {
	Key   string
	Value string
	Size  int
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
	Init     bool
	Mounts   []VolumeMountDetail
	EnvRefs  []EnvRefDetail
	Probes   []string
}

// VolumeMountDetail describes one volume mount inside a container.
type VolumeMountDetail struct {
	Name      string
	MountPath string
	ReadOnly  bool
}

// EnvRefDetail describes an environment variable or envFrom source on a container.
type EnvRefDetail struct {
	Name    string
	Source  string
	Kind    string // "ConfigMap", "Secret", or ""
	RefName string
}

// VolumeDetail describes a volume attached to a pod.
type VolumeDetail struct {
	Name    string
	Source  string
	Kind    string // "PersistentVolumeClaim", "ConfigMap", "Secret", or ""
	RefName string
}

// ConditionDetail is one of a pod's conditions.
type ConditionDetail struct {
	Type   string
	Status string
	Reason string
}

// PortDetail describes a Pod container port or Service port shown in Overview.
type PortDetail struct {
	Name     string
	Port     int32
	Target   string
	Protocol string
}

// ClusterCapacity summarizes requested/limited CPU and memory from Pod specs
// against node allocatable capacity without requiring Prometheus.
type ClusterCapacity struct {
	CPUCapacityMillis    int64
	CPUAllocatableMillis int64
	CPURequestMillis     int64
	CPULimitMillis       int64
	MemCapacityBytes     int64
	MemAllocatableBytes  int64
	MemRequestBytes      int64
	MemLimitBytes        int64
	PodCapacity          int64
	PodCount             int
}

// ResourceUsage records live CPU (milli-cores) and memory (bytes) usage from Metrics Server.
type ResourceUsage struct {
	CPUMillis int64
	MemBytes  int64
}

// ClusterMetricsSnapshot holds live resource usage keyed by node name and "namespace/pod".
type ClusterMetricsSnapshot struct {
	Available bool
	Nodes     map[string]ResourceUsage
	Pods      map[string]ResourceUsage
}

// TaintDetail describes one Kubernetes Node taint.
type TaintDetail struct {
	Key    string
	Value  string
	Effect string
}

// IngressRuleDetail describes one HTTP path rule on an Ingress.
type IngressRuleDetail struct {
	Host        string
	Path        string
	PathType    string
	Backend     string
	ServiceName string
}

// PolicyRuleDetail describes one RBAC PolicyRule on a Role or ClusterRole.
type PolicyRuleDetail struct {
	APIGroups     string
	Resources     string
	ResourceNames string
	Verbs         string
}
