package kube

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/duration"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"

	"github.com/xushc/kubelens/internal/model"
)

// Kind is one resource kind the window can show: how its watch is built, how a
// table row reads it, and how the detail panel describes it.
type Kind struct {
	// Name is the unique kind identifier: "Pods", "Deployments", "Workloads overview".
	Name string
	// Label optionally overrides Name in the sidebar navigation tree (for example
	// showing "Overview" inside Workloads while keeping Name globally unique).
	Label string
	// KindName is the kind as the API names it: "Pod", "Deployment". An event
	// names what it is about by this, so its page can open that object.
	KindName string
	// Group is the sidebar heading it sits under.
	Group string
	// ClusterScoped kinds have no namespace, so the filter does not apply.
	ClusterScoped bool
	// Object is a zero value of the kind, which the informer decodes into.
	Object runtime.Object
	// Watch builds the list and watch the informer runs against one namespace
	// (empty for every namespace).
	Watch func(ctx context.Context, client kubernetes.Interface, namespace string) cache.ListerWatcher
	// Row is what a table shows of one object of the kind.
	Row func(any) model.Row
	// Detail is what the panel shows of one object of the kind.
	Detail func(any) model.Detail
	// Resource is where the API serves the kind, for the calls that are not
	// typed: server-side apply reads and writes almost anything by it.
	Resource schema.GroupVersionResource
	// Dynamic marks a kind the cluster defines rather than one Kubelens ships:
	// its watch, its rows and its detail run on unstructured objects through
	// the dynamic client.
	Dynamic bool
	// Columns are the columns a cluster-defined kind declares. The kinds
	// Kubelens ships name theirs in the window (internal/app).
	Columns []Column
	// sliceAlloc is the claim-allocation index Resource Slice rows read.
	// Only that kind sets it. Copies of the kind share the pointer, so a
	// later listing of ResourceClaims can fill Allocated without rebuilding
	// the kind.
	sliceAlloc *atomic.Pointer[sliceAllocIndex]
}

// DisplayName returns the sidebar label for this kind, defaulting to Name.
func (k Kind) DisplayName() string {
	if k.Label != "" {
		return k.Label
	}
	return k.Name
}

// Sidebar headings, in Lens top-to-bottom catalog order.
const (
	GroupCluster         = "Cluster"
	GroupWorkloads       = "Workloads"
	GroupConfig          = "Config"
	GroupNetwork         = "Network"
	GroupGatewayAPI      = "Gateway API"
	GroupDeviceResources = "Device Resources"
	GroupStorage         = "Storage"
	GroupAccess          = "Access Control"
)

// Kind names, as the sidebar shows them (aligned with Lens 2024).
const (
	KindNodes                  = "Nodes"
	KindNamespaces             = "Namespaces"
	KindEvents                 = "Events"
	KindPods                   = "Pods"
	KindDeployments            = "Deployments"
	KindDaemonSets             = "Daemon Sets"
	KindStatefulSets           = "Stateful Sets"
	KindReplicaSets            = "Replica Sets"
	KindJobs                   = "Jobs"
	KindCronJobs               = "Cron Jobs"
	KindConfigMaps             = "ConfigMaps"
	KindSecrets                = "Secrets"
	KindResourceQuotas         = "Resource Quotas"
	KindLimitRanges            = "Limit Ranges"
	KindHPAs                   = "Horizontal Pod Autoscalers"
	KindPDBs                   = "Pod Disruption Budgets"
	KindPriorityClasses        = "Priority Classes"
	KindRuntimeClasses         = "Runtime Classes"
	KindLeases                 = "Leases"
	KindMutatingWebhooks       = "Mutating Webhooks"
	KindValidatingWebhooks     = "Validating Webhooks"
	KindServices               = "Services"
	KindEndpoints              = "Endpoints"
	KindEndpointSlices         = "Endpoint Slices"
	KindIngresses              = "Ingresses"
	KindIngressClasses         = "Ingress Classes"
	KindNetworkPolicies        = "Network Policies"
	KindPVCs                   = "Persistent Volume Claims"
	KindPVs                    = "Persistent Volumes"
	KindStorageClasses         = "Storage Classes"
	KindVolumeAttachments      = "Volume Attachments"
	KindServiceAccounts        = "Service Accounts"
	KindClusterRoles           = "Cluster Roles"
	KindRoles                  = "Roles"
	KindClusterRoleBindings    = "Cluster Role Bindings"
	KindRoleBindings           = "Role Bindings"
	KindResourceClaims         = "Resource Claims"
	KindResourceClaimTemplates = "Resource Claim Templates"
	KindDeviceClasses          = "Device Classes"
	KindResourceSlices         = "Resource Slices"
)

// kinds are every resource kind the window browses, in Lens 2024 sidebar order.
var kinds = []Kind{
	{Name: KindNodes, KindName: "Node", Group: GroupCluster, ClusterScoped: true, Object: &corev1.Node{}, Resource: corev1.SchemeGroupVersion.WithResource("nodes"),
		Watch: watchNodes, Row: nodeRow, Detail: nodeDetail},

	{Name: KindPods, KindName: "Pod", Group: GroupWorkloads, Object: &corev1.Pod{}, Resource: corev1.SchemeGroupVersion.WithResource("pods"),
		Watch: watchPods, Row: podRow, Detail: podDetail},
	{Name: KindDeployments, KindName: "Deployment", Group: GroupWorkloads, Object: &appsv1.Deployment{}, Resource: appsv1.SchemeGroupVersion.WithResource("deployments"),
		Watch: watchDeployments, Row: deploymentRow, Detail: deploymentDetail},
	{Name: KindDaemonSets, KindName: "DaemonSet", Group: GroupWorkloads, Object: &appsv1.DaemonSet{}, Resource: appsv1.SchemeGroupVersion.WithResource("daemonsets"),
		Watch: watchDaemonSets, Row: daemonSetRow, Detail: daemonSetDetail},
	{Name: KindStatefulSets, KindName: "StatefulSet", Group: GroupWorkloads, Object: &appsv1.StatefulSet{}, Resource: appsv1.SchemeGroupVersion.WithResource("statefulsets"),
		Watch: watchStatefulSets, Row: statefulSetRow, Detail: statefulSetDetail},
	{Name: KindReplicaSets, KindName: "ReplicaSet", Group: GroupWorkloads, Object: &appsv1.ReplicaSet{}, Resource: appsv1.SchemeGroupVersion.WithResource("replicasets"),
		Watch: watchReplicaSets, Row: replicaSetRow, Detail: replicaSetDetail},
	{Name: KindJobs, KindName: "Job", Group: GroupWorkloads, Object: &batchv1.Job{}, Resource: batchv1.SchemeGroupVersion.WithResource("jobs"),
		Watch: watchJobs, Row: jobRow, Detail: jobDetail},
	{Name: KindCronJobs, KindName: "CronJob", Group: GroupWorkloads, Object: &batchv1.CronJob{}, Resource: batchv1.SchemeGroupVersion.WithResource("cronjobs"),
		Watch: watchCronJobs, Row: cronJobRow, Detail: cronJobDetail},

	{Name: KindConfigMaps, KindName: "ConfigMap", Group: GroupConfig, Object: &corev1.ConfigMap{}, Resource: corev1.SchemeGroupVersion.WithResource("configmaps"),
		Watch: watchConfigMaps, Row: configMapRow, Detail: configMapDetail},
	{Name: KindSecrets, KindName: "Secret", Group: GroupConfig, Object: &corev1.Secret{}, Resource: corev1.SchemeGroupVersion.WithResource("secrets"),
		Watch: watchSecrets, Row: secretRow, Detail: secretDetail},
	{Name: KindResourceQuotas, KindName: "ResourceQuota", Group: GroupConfig, Object: &corev1.ResourceQuota{}, Resource: corev1.SchemeGroupVersion.WithResource("resourcequotas"),
		Watch: watchResourceQuotas, Row: resourceQuotaRow, Detail: resourceQuotaDetail},
	{Name: KindLimitRanges, KindName: "LimitRange", Group: GroupConfig, Object: &corev1.LimitRange{}, Resource: corev1.SchemeGroupVersion.WithResource("limitranges"),
		Watch: watchLimitRanges, Row: limitRangeRow, Detail: limitRangeDetail},
	{Name: KindHPAs, KindName: "HorizontalPodAutoscaler", Group: GroupConfig, Object: hpaObject(), Resource: hpaGVR,
		Watch: watchHPAs, Row: hpaRow, Detail: hpaDetail},
	{Name: KindPDBs, KindName: "PodDisruptionBudget", Group: GroupConfig, Object: pdbObject(), Resource: pdbGVR,
		Watch: watchPDBs, Row: pdbRow, Detail: pdbDetail},
	{Name: KindPriorityClasses, KindName: "PriorityClass", Group: GroupConfig, ClusterScoped: true, Object: priorityClassObject(), Resource: priorityClassGVR,
		Watch: watchPriorityClasses, Row: priorityClassRow, Detail: priorityClassDetail},
	{Name: KindRuntimeClasses, KindName: "RuntimeClass", Group: GroupConfig, ClusterScoped: true, Object: runtimeClassObject(), Resource: runtimeClassGVR,
		Watch: watchRuntimeClasses, Row: runtimeClassRow, Detail: runtimeClassDetail},
	{Name: KindLeases, KindName: "Lease", Group: GroupConfig, Object: leaseObject(), Resource: leaseGVR,
		Watch: watchLeases, Row: leaseRow, Detail: leaseDetail},
	{Name: KindMutatingWebhooks, KindName: "MutatingWebhookConfiguration", Group: GroupConfig, ClusterScoped: true, Object: mutatingWebhookObject(), Resource: mutatingWebhookGVR,
		Watch: watchMutatingWebhooks, Row: mutatingWebhookRow, Detail: mutatingWebhookDetail},
	{Name: KindValidatingWebhooks, KindName: "ValidatingWebhookConfiguration", Group: GroupConfig, ClusterScoped: true, Object: validatingWebhookObject(), Resource: validatingWebhookGVR,
		Watch: watchValidatingWebhooks, Row: validatingWebhookRow, Detail: validatingWebhookDetail},

	{Name: KindServices, KindName: "Service", Group: GroupNetwork, Object: &corev1.Service{}, Resource: corev1.SchemeGroupVersion.WithResource("services"),
		Watch: watchServices, Row: serviceRow, Detail: serviceDetail},
	{Name: KindEndpoints, KindName: "Endpoints", Group: GroupNetwork, Object: &corev1.Endpoints{}, Resource: corev1.SchemeGroupVersion.WithResource("endpoints"),
		Watch: watchEndpoints, Row: endpointsRow, Detail: endpointsDetail},
	{Name: KindEndpointSlices, KindName: "EndpointSlice", Group: GroupNetwork, Object: endpointSliceObject(), Resource: endpointSliceGVR,
		Watch: watchEndpointSlices, Row: endpointSliceRow, Detail: endpointSliceDetail},
	{Name: KindIngresses, KindName: "Ingress", Group: GroupNetwork, Object: &networkingv1.Ingress{}, Resource: networkingv1.SchemeGroupVersion.WithResource("ingresses"),
		Watch: watchIngresses, Row: ingressRow, Detail: ingressDetail},
	{Name: KindIngressClasses, KindName: "IngressClass", Group: GroupNetwork, ClusterScoped: true, Object: ingressClassObject(), Resource: ingressClassGVR,
		Watch: watchIngressClasses, Row: ingressClassRow, Detail: ingressClassDetail},
	{Name: KindNetworkPolicies, KindName: "NetworkPolicy", Group: GroupNetwork, Object: &networkingv1.NetworkPolicy{}, Resource: networkingv1.SchemeGroupVersion.WithResource("networkpolicies"),
		Watch: watchNetworkPolicies, Row: networkPolicyRow, Detail: networkPolicyDetail},

	{Name: KindPVCs, KindName: "PersistentVolumeClaim", Group: GroupStorage, Object: &corev1.PersistentVolumeClaim{}, Resource: corev1.SchemeGroupVersion.WithResource("persistentvolumeclaims"),
		Watch: watchPVCs, Row: pvcRow, Detail: pvcDetail},
	{Name: KindPVs, KindName: "PersistentVolume", Group: GroupStorage, ClusterScoped: true, Object: &corev1.PersistentVolume{}, Resource: corev1.SchemeGroupVersion.WithResource("persistentvolumes"),
		Watch: watchPVs, Row: pvRow, Detail: pvDetail},
	{Name: KindStorageClasses, KindName: "StorageClass", Group: GroupStorage, ClusterScoped: true, Object: storageClassObject(), Resource: storageClassGVR,
		Watch: watchStorageClasses, Row: storageClassRow, Detail: storageClassDetail},
	{Name: KindVolumeAttachments, KindName: "VolumeAttachment", Group: GroupStorage, ClusterScoped: true, Object: volumeAttachmentObject(), Resource: volumeAttachmentGVR,
		Watch: watchVolumeAttachments, Row: volumeAttachmentRow, Detail: volumeAttachmentDetail},

	{Name: KindNamespaces, KindName: "Namespace", Group: GroupCluster, ClusterScoped: true, Object: &corev1.Namespace{}, Resource: corev1.SchemeGroupVersion.WithResource("namespaces"),
		Watch: watchNamespaces, Row: namespaceRow, Detail: namespaceDetail},
	{Name: KindEvents, KindName: "Event", Group: GroupCluster, Object: &corev1.Event{}, Resource: corev1.SchemeGroupVersion.WithResource("events"),
		Watch: watchEvents, Row: eventRow, Detail: eventDetail},

	{Name: KindServiceAccounts, KindName: "ServiceAccount", Group: GroupAccess, Object: &corev1.ServiceAccount{}, Resource: corev1.SchemeGroupVersion.WithResource("serviceaccounts"),
		Watch: watchServiceAccounts, Row: serviceAccountRow, Detail: serviceAccountDetail},
	{Name: KindClusterRoles, KindName: "ClusterRole", Group: GroupAccess, ClusterScoped: true, Object: clusterRoleObject(), Resource: clusterRoleGVR,
		Watch: watchClusterRoles, Row: clusterRoleRow, Detail: clusterRoleDetail},
	{Name: KindRoles, KindName: "Role", Group: GroupAccess, Object: roleObject(), Resource: roleGVR,
		Watch: watchRoles, Row: roleRow, Detail: roleDetail},
	{Name: KindClusterRoleBindings, KindName: "ClusterRoleBinding", Group: GroupAccess, ClusterScoped: true, Object: clusterRoleBindingObject(), Resource: clusterRoleBindingGVR,
		Watch: watchClusterRoleBindings, Row: clusterRoleBindingRow, Detail: clusterRoleBindingDetail},
	{Name: KindRoleBindings, KindName: "RoleBinding", Group: GroupAccess, Object: roleBindingObject(), Resource: roleBindingGVR,
		Watch: watchRoleBindings, Row: roleBindingRow, Detail: roleBindingDetail},
}

// Kinds lists every kind the window browses, in sidebar order.
func Kinds() []Kind { return append([]Kind(nil), kinds...) }

// kindNamed finds a kind by the name the sidebar shows.
func kindNamed(name string) (Kind, bool) {
	for _, k := range kinds {
		if k.Name == name {
			return k, true
		}
	}
	return Kind{}, false
}

// ── Watches ──────────────────────────────────────────────────────────────
//
// One per kind, because client-go's typed clients are: each lists and watches
// its own resource through listWatchOf, which keeps to list and watch.

func watchPods(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().Pods(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchDeployments(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.AppsV1().Deployments(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchStatefulSets(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.AppsV1().StatefulSets(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchDaemonSets(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.AppsV1().DaemonSets(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchJobs(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.BatchV1().Jobs(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchCronJobs(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.BatchV1().CronJobs(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchServices(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().Services(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchIngresses(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.NetworkingV1().Ingresses(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchNodes(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.CoreV1().Nodes()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchEvents(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().Events(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

// listWatchOf builds the informer's list and watch. The watch-list stream is
// newer than many clusters Kubelens meets, and a cluster that does not know it
// answers with an error that leaves the cache empty, so this asks for list and
// watch instead: the podListWatch below says so to client-go.
func listWatchOf(list func(metav1.ListOptions) (runtime.Object, error),
	watchFn func(metav1.ListOptions) (watch.Interface, error)) cache.ListerWatcher {
	return podListWatch{&cache.ListWatch{ListFunc: list, WatchFunc: watchFn}}
}

// podListWatch is a list watch that asks client-go to list and then watch,
// rather than to open the newer watch-list stream.
type podListWatch struct{ *cache.ListWatch }

func (podListWatch) IsWatchListSemanticsUnSupported() bool { return true }

// ── Rows ─────────────────────────────────────────────────────────────────

// Each kind's rows carry the same cells in the same order, so one schema holds
// that order for every row of the kind and a row keeps only its values.
var (
	PodsSchema         = model.NewSchema(model.KeyAge, model.KeyReady, model.KeyRestarts, model.KeyNode)
	DeploymentsSchema  = model.NewSchema(model.KeyAge, model.KeyReadyReplicas, model.KeyUpToDate, model.KeyAvailable, model.KeyImages)
	StatefulSetsSchema = model.NewSchema(model.KeyAge, model.KeyReadyReplicas, model.KeyCurrent, model.KeyImages)
	DaemonSetsSchema   = model.NewSchema(model.KeyAge, model.KeyDesired, model.KeyCurrent, model.KeyReadyReplicas, model.KeyUpToDate, model.KeyAvailable, model.KeyImages)
	JobsSchema         = model.NewSchema(model.KeyAge, model.KeyCompletions, model.KeyDuration, model.KeyImages)
	CronJobsSchema     = model.NewSchema(model.KeyAge, model.KeySchedule, model.KeySuspend, model.KeyActive, model.KeyLastSchedule)
	ServicesSchema     = model.NewSchema(model.KeyAge, model.KeyType, model.KeyClusterIP, model.KeyExternalIP, model.KeyPorts)
	IngressesSchema    = model.NewSchema(model.KeyAge, model.KeyClass, model.KeyHosts, model.KeyAddress)
	NodesSchema        = model.NewSchema(model.KeyAge, model.KeyRoles, model.KeyVersion, model.KeyInternalIP)
	EventsSchema       = model.NewSchema(model.KeyAge, model.KeyReason, model.KeyObject, model.KeyCount, model.KeyMessage,
		model.KeyLastSeen, model.KeyObjectKind, model.KeyObjectAPI, model.KeyObjectName, model.KeyObjectNamespace)
)

// rowOf fills the parts every kind's row shares, and the age cell each schema
// opens with. created is when the object came to be, or for an event when it
// last happened.
func rowOf(schema *model.Schema, object metav1.Object, status string, created time.Time, cells ...string) model.Row {
	all := make([]string, 0, len(cells)+1)
	all = append(all, ageOf(created))
	all = append(all, cells...)
	row := model.NewRow(schema, object.GetNamespace(), object.GetName(), status, created, all...)
	if labels := object.GetLabels(); len(labels) > 0 {
		row.Labels = labels
	}
	return row
}

// replicas reads a workload's wanted replicas, one when it says nothing, as
// Kubernetes does.
func replicas(want *int32) int32 {
	if want == nil {
		return 1
	}
	return *want
}

// images lists the images of a pod template, what kubectl's container images
// column shows.
func images(containers []corev1.Container) string {
	names := make([]string, 0, len(containers))
	for _, container := range containers {
		names = append(names, container.Image)
	}
	return strings.Join(names, ", ")
}

func deploymentRow(obj any) model.Row {
	deployment, ok := obj.(*appsv1.Deployment)
	if !ok {
		return model.Row{}
	}
	row := rowOf(DeploymentsSchema, deployment, deploymentStatus(deployment), deployment.CreationTimestamp.Time,
		fmt.Sprintf("%d/%d", deployment.Status.ReadyReplicas, replicas(deployment.Spec.Replicas)),
		fmt.Sprint(deployment.Status.UpdatedReplicas),
		fmt.Sprint(deployment.Status.AvailableReplicas),
		images(deployment.Spec.Template.Spec.Containers),
	)
	row.Paused = deployment.Spec.Paused
	return row
}

// deploymentStatus names how a deployment stands, from the conditions the
// deployment controller writes.
func deploymentStatus(deployment *appsv1.Deployment) string {
	for _, condition := range deployment.Status.Conditions {
		if condition.Type != appsv1.DeploymentAvailable {
			continue
		}
		if condition.Status == corev1.ConditionTrue {
			return "Available"
		}
		if condition.Reason != "" {
			return condition.Reason
		}
		return "Unavailable"
	}
	if deployment.Status.Replicas == 0 {
		return "Idle"
	}
	return "Progressing"
}

func statefulSetRow(obj any) model.Row {
	set, ok := obj.(*appsv1.StatefulSet)
	if !ok {
		return model.Row{}
	}
	want := replicas(set.Spec.Replicas)
	status := "Ready"
	switch {
	case want == 0:
		status = "Idle"
	case set.Status.ReadyReplicas < want:
		status = "NotReady"
	}
	return rowOf(StatefulSetsSchema, set, status, set.CreationTimestamp.Time,
		fmt.Sprintf("%d/%d", set.Status.ReadyReplicas, want),
		fmt.Sprint(set.Status.CurrentReplicas),
		images(set.Spec.Template.Spec.Containers),
	)
}

func daemonSetRow(obj any) model.Row {
	set, ok := obj.(*appsv1.DaemonSet)
	if !ok {
		return model.Row{}
	}
	desired := set.Status.DesiredNumberScheduled
	status := "Ready"
	switch {
	case desired == 0:
		status = "Idle"
	case set.Status.NumberReady < desired:
		status = "NotReady"
	}
	return rowOf(DaemonSetsSchema, set, status, set.CreationTimestamp.Time,
		fmt.Sprint(desired),
		fmt.Sprint(set.Status.CurrentNumberScheduled),
		fmt.Sprintf("%d/%d", set.Status.NumberReady, desired),
		fmt.Sprint(set.Status.UpdatedNumberScheduled),
		fmt.Sprint(set.Status.NumberAvailable),
		images(set.Spec.Template.Spec.Containers),
	)
}

func jobRow(obj any) model.Row {
	job, ok := obj.(*batchv1.Job)
	if !ok {
		return model.Row{}
	}
	want := int32(1)
	if job.Spec.Completions != nil {
		want = *job.Spec.Completions
	}
	return rowOf(JobsSchema, job, jobStatus(job), job.CreationTimestamp.Time,
		fmt.Sprintf("%d/%d", job.Status.Succeeded, want),
		jobDuration(job),
		images(job.Spec.Template.Spec.Containers),
	)
}

// jobStatus names how a job stands: its conditions first, as they are the
// controller's own verdict.
func jobStatus(job *batchv1.Job) string {
	for _, condition := range job.Status.Conditions {
		if condition.Status != corev1.ConditionTrue {
			continue
		}
		switch condition.Type {
		case batchv1.JobComplete:
			return "Complete"
		case batchv1.JobFailed:
			return "Failed"
		case batchv1.JobSuspended:
			return "Suspended"
		}
	}
	return "Running"
}

// jobDuration is how long a job ran, or has run so far.
func jobDuration(job *batchv1.Job) string {
	if job.Status.StartTime == nil {
		return "<none>"
	}
	end := time.Now()
	if job.Status.CompletionTime != nil {
		end = job.Status.CompletionTime.Time
	}
	return duration.HumanDuration(end.Sub(job.Status.StartTime.Time))
}

func cronJobRow(obj any) model.Row {
	job, ok := obj.(*batchv1.CronJob)
	if !ok {
		return model.Row{}
	}
	last := "<none>"
	if job.Status.LastScheduleTime != nil {
		last = ageOf(job.Status.LastScheduleTime.Time)
	}
	suspended := job.Spec.Suspend != nil && *job.Spec.Suspend
	status := "Active"
	switch {
	case suspended:
		status = "Suspended"
	case len(job.Status.Active) == 0:
		status = "Idle"
	}
	return rowOf(CronJobsSchema, job, status, job.CreationTimestamp.Time,
		job.Spec.Schedule,
		fmt.Sprint(suspended),
		fmt.Sprint(len(job.Status.Active)),
		last,
	)
}

func serviceRow(obj any) model.Row {
	service, ok := obj.(*corev1.Service)
	if !ok {
		return model.Row{}
	}
	clusterIP := service.Spec.ClusterIP
	if clusterIP == "" {
		clusterIP = "<none>"
	}
	return rowOf(ServicesSchema, service, string(service.Spec.Type), service.CreationTimestamp.Time,
		string(service.Spec.Type),
		clusterIP,
		externalAddresses(service),
		servicePorts(service.Spec.Ports),
	)
}

// externalAddresses lists what a service is reachable at from outside.
func externalAddresses(service *corev1.Service) string {
	addresses := append([]string(nil), service.Spec.ExternalIPs...)
	for _, ingress := range service.Status.LoadBalancer.Ingress {
		if ingress.IP != "" {
			addresses = append(addresses, ingress.IP)
		}
		if ingress.Hostname != "" {
			addresses = append(addresses, ingress.Hostname)
		}
	}
	if len(addresses) == 0 {
		return "<none>"
	}
	return strings.Join(addresses, ",")
}

// servicePorts writes ports as kubectl does: 80/TCP, or 80:30080/TCP when the
// service also opens a node port.
func servicePorts(ports []corev1.ServicePort) string {
	names := make([]string, 0, len(ports))
	for _, port := range ports {
		if port.NodePort != 0 {
			names = append(names, fmt.Sprintf("%d:%d/%s", port.Port, port.NodePort, port.Protocol))
			continue
		}
		names = append(names, fmt.Sprintf("%d/%s", port.Port, port.Protocol))
	}
	if len(names) == 0 {
		return "<none>"
	}
	return strings.Join(names, ",")
}

func ingressRow(obj any) model.Row {
	ingress, ok := obj.(*networkingv1.Ingress)
	if !ok {
		return model.Row{}
	}
	class := ingressClass(ingress)
	if class == "" {
		class = "<none>"
	}
	return rowOf(IngressesSchema, ingress, ingressClass(ingress), ingress.CreationTimestamp.Time,
		class,
		ingressHosts(ingress),
		ingressAddress(ingress),
	)
}

// ingressClass reads the class an ingress names, in the new field or the old
// annotation.
func ingressClass(ingress *networkingv1.Ingress) string {
	if ingress.Spec.IngressClassName != nil && *ingress.Spec.IngressClassName != "" {
		return *ingress.Spec.IngressClassName
	}
	return ingress.Annotations["kubernetes.io/ingress.class"]
}

// ingressHosts lists the hosts an ingress answers for.
func ingressHosts(ingress *networkingv1.Ingress) string {
	seen := map[string]bool{}
	hosts := make([]string, 0, len(ingress.Spec.Rules))
	for _, rule := range ingress.Spec.Rules {
		if rule.Host == "" || seen[rule.Host] {
			continue
		}
		seen[rule.Host] = true
		hosts = append(hosts, rule.Host)
	}
	if len(hosts) == 0 {
		return "*"
	}
	return strings.Join(hosts, ",")
}

// ingressAddress lists where an ingress answers.
func ingressAddress(ingress *networkingv1.Ingress) string {
	addresses := make([]string, 0, len(ingress.Status.LoadBalancer.Ingress))
	for _, ingress := range ingress.Status.LoadBalancer.Ingress {
		if ingress.IP != "" {
			addresses = append(addresses, ingress.IP)
		}
		if ingress.Hostname != "" {
			addresses = append(addresses, ingress.Hostname)
		}
	}
	if len(addresses) == 0 {
		return "<none>"
	}
	return strings.Join(addresses, ",")
}

func nodeRow(obj any) model.Row {
	node, ok := obj.(*corev1.Node)
	if !ok {
		return model.Row{}
	}
	return rowOf(NodesSchema, node, nodeStatus(node), node.CreationTimestamp.Time,
		nodeRoles(node),
		node.Status.NodeInfo.KubeletVersion,
		nodeAddress(node, corev1.NodeInternalIP),
	)
}

// nodeStatus names a node's readiness, and says when it is cordoned, as
// kubectl does.
func nodeStatus(node *corev1.Node) string {
	status := "Unknown"
	for _, condition := range node.Status.Conditions {
		if condition.Type != corev1.NodeReady {
			continue
		}
		if condition.Status == corev1.ConditionTrue {
			status = "Ready"
		} else {
			status = "NotReady"
		}
	}
	if node.Spec.Unschedulable && status == "Ready" {
		return "Ready,SchedulingDisabled"
	}
	return status
}

// nodeRoles lists the roles a node's labels give it.
func nodeRoles(node *corev1.Node) string {
	roles := make([]string, 0, 2)
	for name := range node.Labels {
		const prefix = "node-role.kubernetes.io/"
		if role, ok := strings.CutPrefix(name, prefix); ok && role != "" {
			roles = append(roles, role)
		}
	}
	if len(roles) == 0 {
		return "<none>"
	}
	sort.Strings(roles)
	return strings.Join(roles, ",")
}

// nodeAddress reads one address of a node, <none> when it has none.
func nodeAddress(node *corev1.Node, want corev1.NodeAddressType) string {
	for _, address := range node.Status.Addresses {
		if address.Type == want {
			return address.Address
		}
	}
	return "<none>"
}

func eventRow(obj any) model.Row {
	event, ok := obj.(*corev1.Event)
	if !ok {
		return model.Row{}
	}
	last := eventTime(event)
	return rowOf(EventsSchema, event, event.Type, last,
		event.Reason,
		event.InvolvedObject.Kind+"/"+event.InvolvedObject.Name,
		fmt.Sprint(event.Count),
		event.Message,
		ageOf(last),
		event.InvolvedObject.Kind,
		event.InvolvedObject.APIVersion,
		event.InvolvedObject.Name,
		event.InvolvedObject.Namespace,
	)
}

// eventTime is when an event last happened: the fields differ between events
// written by the newer API and those of the old.
func eventTime(event *corev1.Event) time.Time {
	switch {
	case !event.LastTimestamp.IsZero():
		return event.LastTimestamp.Time
	case !event.EventTime.IsZero():
		return event.EventTime.Time
	default:
		return event.CreationTimestamp.Time
	}
}
