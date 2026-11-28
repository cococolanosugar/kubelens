package kube

import (
	"context"
	"strings"
	"testing"
	"time"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	nodev1 "k8s.io/api/node/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	schedulingv1 "k8s.io/api/scheduling/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/xushc/kubelens/internal/model"
)

// testObjects builds one object of every kind the window browses, for the tests
// that walk the registry.
func testObjects() map[string]any {
	created := metav1.NewTime(time.Now().Add(-time.Hour))
	meta := func(name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Namespace: "default", Name: name, CreationTimestamp: created}
	}
	labels := map[string]string{"app": "api"}
	image := corev1.Container{Name: "app", Image: "ghcr.io/example/app:1"}

	replicas := int32(2)
	return map[string]any{
		KindPods: testPod("default", "api-7d9", "Running", true, 0),
		KindDeployments: &appsv1.Deployment{
			ObjectMeta: meta("api"),
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: labels},
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{image}}},
			},
			Status: appsv1.DeploymentStatus{
				Replicas: 1, ReadyReplicas: 1, AvailableReplicas: 1, UpdatedReplicas: 1,
				Conditions: []appsv1.DeploymentCondition{
					{Type: appsv1.DeploymentAvailable, Status: corev1.ConditionTrue},
				},
			},
		},
		KindStatefulSets: &appsv1.StatefulSet{
			ObjectMeta: meta("db"),
			Spec: appsv1.StatefulSetSpec{
				Replicas:    &replicas,
				ServiceName: "db",
				Template:    corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{image}}},
			},
			Status: appsv1.StatefulSetStatus{Replicas: 2, ReadyReplicas: 2, CurrentReplicas: 2},
		},
		KindDaemonSets: &appsv1.DaemonSet{
			ObjectMeta: meta("agent"),
			Spec: appsv1.DaemonSetSpec{
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{image}}},
			},
			Status: appsv1.DaemonSetStatus{
				DesiredNumberScheduled: 3, CurrentNumberScheduled: 3, NumberReady: 2, NumberAvailable: 2,
			},
		},
		KindJobs: &batchv1.Job{
			ObjectMeta: meta("backup"),
			Spec: batchv1.JobSpec{
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{image}}},
			},
			Status: batchv1.JobStatus{
				Succeeded: 1,
				StartTime: &created,
				Conditions: []batchv1.JobCondition{
					{Type: batchv1.JobComplete, Status: corev1.ConditionTrue},
				},
			},
		},
		KindCronJobs: &batchv1.CronJob{
			ObjectMeta: meta("nightly"),
			Spec: batchv1.CronJobSpec{
				Schedule: "0 3 * * *",
				JobTemplate: batchv1.JobTemplateSpec{
					Spec: batchv1.JobSpec{
						Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{image}}},
					},
				},
			},
		},
		KindServices: &corev1.Service{
			ObjectMeta: meta("api"),
			Spec: corev1.ServiceSpec{
				Type:      corev1.ServiceTypeNodePort,
				ClusterIP: "10.0.0.10",
				Ports: []corev1.ServicePort{
					{Port: 80, NodePort: 30080, Protocol: corev1.ProtocolTCP},
					{Port: 443, Protocol: corev1.ProtocolTCP},
				},
				Selector: labels,
			},
		},
		KindIngresses: &networkingv1.Ingress{
			ObjectMeta: meta("web"),
			Spec: networkingv1.IngressSpec{
				IngressClassName: ptr("nginx"),
				Rules: []networkingv1.IngressRule{{
					Host: "example.com",
					IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
						Paths: []networkingv1.HTTPIngressPath{{
							Path: "/",
							Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
								Name: "api", Port: networkingv1.ServiceBackendPort{Number: 80},
							}},
						}},
					}},
				}},
			},
		},
		KindNodes: &corev1.Node{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "worker-1",
				CreationTimestamp: created,
				Labels:            map[string]string{"node-role.kubernetes.io/worker": ""},
			},
			Spec: corev1.NodeSpec{Unschedulable: false},
			Status: corev1.NodeStatus{
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
				Addresses:  []corev1.NodeAddress{{Type: corev1.NodeInternalIP, Address: "10.0.0.5"}},
				NodeInfo:   corev1.NodeSystemInfo{KubeletVersion: "v1.31.0", ContainerRuntimeVersion: "containerd://2.0.0"},
			},
		},
		KindEvents: &corev1.Event{
			ObjectMeta: meta("api-7d9.18f2"),
			Type:       corev1.EventTypeWarning,
			Reason:     "BackOff",
			Message:    "Back-off restarting failed container",
			Count:      5,
			InvolvedObject: corev1.ObjectReference{
				Kind: "Pod", Name: "api-7d9", Namespace: "default", APIVersion: "v1",
			},
			LastTimestamp: metav1.NewTime(time.Now().Add(-5 * time.Minute)),
		},
		KindReplicaSets: &appsv1.ReplicaSet{
			ObjectMeta: meta("api-7d9"),
			Spec: appsv1.ReplicaSetSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{image}}},
			},
			Status: appsv1.ReplicaSetStatus{Replicas: 2, ReadyReplicas: 2},
		},
		KindConfigMaps: &corev1.ConfigMap{
			ObjectMeta: meta("app-config"),
			Data:       map[string]string{"ENV": "prod"},
		},
		KindSecrets: &corev1.Secret{
			ObjectMeta: meta("app-secret"),
			Type:       corev1.SecretTypeOpaque,
			Data:       map[string][]byte{"token": []byte("s3cr3t")},
		},
		KindHPAs: &autoscalingv2.HorizontalPodAutoscaler{
			ObjectMeta: meta("api-hpa"),
			Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
				ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{Kind: "Deployment", Name: "api"},
				MaxReplicas:    10,
			},
		},
		KindPVCs: &corev1.PersistentVolumeClaim{
			ObjectMeta: meta("data-pvc"),
			Spec: corev1.PersistentVolumeClaimSpec{
				AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
				VolumeName:  "pv-01",
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase:    corev1.ClaimBound,
				Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")},
			},
		},
		KindPVs: &corev1.PersistentVolume{
			ObjectMeta: metav1.ObjectMeta{Name: "pv-01", CreationTimestamp: created},
			Spec: corev1.PersistentVolumeSpec{
				Capacity:                      corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")},
				AccessModes:                   []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
				PersistentVolumeReclaimPolicy: corev1.PersistentVolumeReclaimRetain,
			},
			Status: corev1.PersistentVolumeStatus{Phase: corev1.VolumeBound},
		},
		KindStorageClasses: &storagev1.StorageClass{
			ObjectMeta:  metav1.ObjectMeta{Name: "standard", CreationTimestamp: created},
			Provisioner: "kubernetes.io/no-provisioner",
		},
		KindServiceAccounts: &corev1.ServiceAccount{
			ObjectMeta: meta("sa-api"),
		},
		KindRoles: &rbacv1.Role{
			ObjectMeta: meta("pod-reader"),
			Rules:      []rbacv1.PolicyRule{{Verbs: []string{"get"}, Resources: []string{"pods"}}},
		},
		KindRoleBindings: &rbacv1.RoleBinding{
			ObjectMeta: meta("read-pods"),
			RoleRef:    rbacv1.RoleRef{Kind: "Role", Name: "pod-reader"},
			Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Name: "sa-api", Namespace: "default"}},
		},
		KindClusterRoles: &rbacv1.ClusterRole{
			ObjectMeta: metav1.ObjectMeta{Name: "view-all", CreationTimestamp: created},
			Rules:      []rbacv1.PolicyRule{{Verbs: []string{"list"}, Resources: []string{"nodes"}}},
		},
		KindClusterRoleBindings: &rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "view-all-binding", CreationTimestamp: created},
			RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "view-all"},
			Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Name: "sa-api", Namespace: "default"}},
		},
		KindNamespaces: &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: "default", CreationTimestamp: created},
			Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
		},
		KindPDBs: &policyv1.PodDisruptionBudget{
			ObjectMeta: meta("api-pdb"),
			Spec: policyv1.PodDisruptionBudgetSpec{
				MinAvailable: ptr(intstr.FromInt32(1)),
				Selector:     &metav1.LabelSelector{MatchLabels: labels},
			},
			Status: policyv1.PodDisruptionBudgetStatus{DisruptionsAllowed: 1, CurrentHealthy: 2, DesiredHealthy: 1, ExpectedPods: 2},
		},
		KindResourceQuotas: &corev1.ResourceQuota{
			ObjectMeta: meta("ns-quota"),
			Spec:       corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{corev1.ResourcePods: resource.MustParse("20")}},
			Status: corev1.ResourceQuotaStatus{
				Hard: corev1.ResourceList{corev1.ResourcePods: resource.MustParse("20")},
				Used: corev1.ResourceList{corev1.ResourcePods: resource.MustParse("4")},
			},
		},
		KindLimitRanges: &corev1.LimitRange{
			ObjectMeta: meta("ns-limits"),
			Spec: corev1.LimitRangeSpec{
				Limits: []corev1.LimitRangeItem{{
					Type:    corev1.LimitTypeContainer,
					Default: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")},
				}},
			},
		},
		KindEndpoints: &corev1.Endpoints{
			ObjectMeta: meta("api"),
			Subsets: []corev1.EndpointSubset{{
				Addresses: []corev1.EndpointAddress{{IP: "10.0.0.5"}},
				Ports:     []corev1.EndpointPort{{Port: 8080}},
			}},
		},
		KindEndpointSlices: &discoveryv1.EndpointSlice{
			ObjectMeta:  meta("api-slice"),
			AddressType: discoveryv1.AddressTypeIPv4,
			Endpoints:   []discoveryv1.Endpoint{{Addresses: []string{"10.0.0.5"}}},
			Ports:       []discoveryv1.EndpointPort{{Port: ptr(int32(8080))}},
		},
		KindNetworkPolicies: &networkingv1.NetworkPolicy{
			ObjectMeta: meta("deny-all"),
			Spec: networkingv1.NetworkPolicySpec{
				PodSelector: metav1.LabelSelector{MatchLabels: labels},
				PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			},
		},
		KindIngressClasses: &networkingv1.IngressClass{
			ObjectMeta: metav1.ObjectMeta{Name: "nginx", CreationTimestamp: created},
			Spec:       networkingv1.IngressClassSpec{Controller: "k8s.io/ingress-nginx"},
		},
		KindPriorityClasses: &schedulingv1.PriorityClass{
			ObjectMeta: metav1.ObjectMeta{Name: "high-priority", CreationTimestamp: created},
			Value:      100000,
		},
		KindRuntimeClasses: &nodev1.RuntimeClass{
			ObjectMeta: metav1.ObjectMeta{Name: "gvisor", CreationTimestamp: created},
			Handler:    "runsc",
		},
		KindLeases: &coordinationv1.Lease{
			ObjectMeta: meta("leader-lock"),
			Spec:       coordinationv1.LeaseSpec{HolderIdentity: ptr("ctrl-0")},
		},
		KindMutatingWebhooks: &admissionv1.MutatingWebhookConfiguration{
			ObjectMeta: metav1.ObjectMeta{Name: "inject-sidecar", CreationTimestamp: created},
			Webhooks:   []admissionv1.MutatingWebhook{{Name: "sidecar.example.com"}},
		},
		KindValidatingWebhooks: &admissionv1.ValidatingWebhookConfiguration{
			ObjectMeta: metav1.ObjectMeta{Name: "validate-policy", CreationTimestamp: created},
			Webhooks:   []admissionv1.ValidatingWebhook{{Name: "policy.example.com"}},
		},
		KindVolumeAttachments: &storagev1.VolumeAttachment{
			ObjectMeta: metav1.ObjectMeta{Name: "va-01", CreationTimestamp: created},
			Spec: storagev1.VolumeAttachmentSpec{
				Attacher: "ebs.csi.aws.com",
				NodeName: "worker-1",
				Source:   storagev1.VolumeAttachmentSource{PersistentVolumeName: ptr("pv-01")},
			},
			Status: storagev1.VolumeAttachmentStatus{Attached: true},
		},
	}
}

func ptr[T any](v T) *T { return &v }

func TestKindsCarryWhatTheSidebarNeeds(t *testing.T) {
	seen := map[string]bool{}
	for _, kind := range kinds {
		if kind.Name == "" || kind.Group == "" || kind.Object == nil || kind.Watch == nil ||
			kind.Row == nil || kind.Detail == nil {
			t.Errorf("kind %+v is incomplete", kind)
		}
		if seen[kind.Name] {
			t.Errorf("kind %q is listed twice", kind.Name)
		}
		seen[kind.Name] = true
	}
	if got := len(KindNames()); got != len(kinds) {
		t.Errorf("KindNames lists %d kinds, want %d", got, len(kinds))
	}
}

func TestEveryKindReadsARowAndADetail(t *testing.T) {
	objects := testObjects()
	for _, kind := range kinds {
		obj, ok := objects[kind.Name]
		if !ok {
			t.Fatalf("no test object for %s", kind.Name)
		}
		row := kind.Row(obj)
		if row.Name == "" || row.Status == "" || row.Value(model.KeyAge) == "" {
			t.Errorf("%s: row %+v needs a name, a status and an age", kind.Name, row)
		}
		detail := kind.Detail(obj)
		if detail.Kind == "" || detail.Name == "" || len(detail.Fields) == 0 {
			t.Errorf("%s: detail %+v is incomplete", kind.Name, detail)
		}
		for _, want := range []string{"apiVersion: ", "kind: "} {
			if !strings.Contains(detail.YAML, want) {
				t.Errorf("%s: YAML has no %q", kind.Name, want)
			}
		}
	}
}

// TestYAMLOfLeavesOutManagedFields: the server's bookkeeping is not the object,
// and on a pod several controllers have touched it buries the spec.
func TestYAMLOfLeavesOutManagedFields(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "api",
			Namespace: "default",
			ManagedFields: []metav1.ManagedFieldsEntry{{
				Manager:    "kube-controller-manager",
				Operation:  metav1.ManagedFieldsOperationApply,
				APIVersion: "v1",
				FieldsType: "FieldsV1",
				FieldsV1:   &metav1.FieldsV1{Raw: []byte(`{"f:metadata":{"f:labels":{}}}`)},
			}},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "api", Image: "api:1.4.2"}}},
	}

	text := yamlOf(pod, "v1", "Pod")
	for _, unwanted := range []string{"managedFields", "kube-controller-manager"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("YAML keeps %q:\n%s", unwanted, text)
		}
	}
	for _, want := range []string{"apiVersion: v1", "kind: Pod", "image: api:1.4.2"} {
		if !strings.Contains(text, want) {
			t.Errorf("YAML has no %q:\n%s", want, text)
		}
	}
	// The informer still holds the object: writing the panel's YAML must not
	// take its managed fields away.
	if len(pod.ManagedFields) != 1 {
		t.Errorf("the object lost its managed fields: %+v", pod.ManagedFields)
	}
}

func TestKindRowsReadLikeKubectl(t *testing.T) {
	objects := testObjects()

	deployment := objects[KindDeployments].(*appsv1.Deployment)
	row := deploymentRow(deployment)
	if row.Status != "Available" || row.Value(model.KeyReadyReplicas) != "1/2" {
		t.Errorf("deployment row %+v, want Available with 1/2 ready", row)
	}

	daemonSet := objects[KindDaemonSets].(*appsv1.DaemonSet)
	if row := daemonSetRow(daemonSet); row.Status != "NotReady" {
		t.Errorf("daemonset status %q, want NotReady", row.Status)
	}

	job := objects[KindJobs].(*batchv1.Job)
	if row := jobRow(job); row.Status != "Complete" || row.Value(model.KeyCompletions) != "1/1" {
		t.Errorf("job row %+v, want Complete 1/1", row)
	}

	service := objects[KindServices].(*corev1.Service)
	row = serviceRow(service)
	if row.Status != "NodePort" || row.Value(model.KeyClusterIP) != "10.0.0.10" ||
		row.Value(model.KeyPorts) != "80:30080/TCP,443/TCP" {
		t.Errorf("service row %+v, want its type, IP and ports", row)
	}

	ingress := objects[KindIngresses].(*networkingv1.Ingress)
	row = ingressRow(ingress)
	if row.Status != "nginx" || row.Value(model.KeyHosts) != "example.com" {
		t.Errorf("ingress row %+v, want nginx for example.com", row)
	}

	node := objects[KindNodes].(*corev1.Node)
	row = nodeRow(node)
	if row.Status != "Ready" || row.Value(model.KeyRoles) != "worker" ||
		row.Value(model.KeyVersion) != "v1.31.0" || row.Value(model.KeyInternalIP) != "10.0.0.5" {
		t.Errorf("node row %+v, want Ready worker v1.31.0 10.0.0.5", row)
	}

	event := objects[KindEvents].(*corev1.Event)
	row = eventRow(event)
	if row.Status != "Warning" || row.Value(model.KeyObject) != "Pod/api-7d9" || row.Value(model.KeyCount) != "5" {
		t.Errorf("event row %+v, want Warning Pod/api-7d9 count 5", row)
	}
	if row.Value(model.KeyLastSeen) == "" || row.Created.IsZero() {
		t.Errorf("event row %+v has no last sighting", row)
	}
	// The page opens the object the event is about, so the row names it the
	// way the API does: kind, version, name and the namespace it sits in.
	if row.Value(model.KeyObjectKind) != "Pod" || row.Value(model.KeyObjectAPI) != "v1" ||
		row.Value(model.KeyObjectName) != "api-7d9" || row.Value(model.KeyObjectNamespace) != "default" {
		t.Errorf("event row %+v, want the object it is about", row)
	}
}

func TestCordonedNodeSaysSo(t *testing.T) {
	node := testObjects()[KindNodes].(*corev1.Node)
	node.Spec.Unschedulable = true
	if got := nodeStatus(node); got != "Ready,SchedulingDisabled" {
		t.Errorf("cordoned node status %q, want Ready,SchedulingDisabled", got)
	}
}

// TestConnectionWatchesAnotherKind switches the watch from pods to deployments,
// which is what the sidebar does.
func TestConnectionWatchesAnotherKind(t *testing.T) {
	deployment := testObjects()[KindDeployments].(*appsv1.Deployment)
	client := fake.NewSimpleClientset(deployment)
	c, err := newConnection(context.Background(), client)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	c.SetKind(KindDeployments)
	if c.Kind().Name != KindDeployments {
		t.Fatalf("connection shows %q, want deployments", c.Kind().Name)
	}
	rows := waitRows(t, c, 1)
	if rows[0].Name != "api" || rows[0].Status != "Available" {
		t.Errorf("row %+v, want the deployment api Available", rows[0])
	}

	detail, ok := c.Detail("default", "api")
	if !ok || detail.Kind != "Deployment" || !strings.Contains(detail.YAML, "kind: Deployment") {
		t.Errorf("detail %+v (found %v), want the deployment with YAML", detail, ok)
	}
}
