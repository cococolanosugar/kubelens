package kube

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/xushc/kubelens/internal/model"
)

// The window changes a cluster in three ways: it deletes, it sets replicas and
// it rolls. Each goes through the client of the connection and says what the
// cluster said.

func actionsConnection(t *testing.T) (*Connection, *fake.Clientset) {
	t.Helper()
	client := fake.NewClientset(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "default"}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
			Spec:       appsv1.DeploymentSpec{Replicas: ptr(int32(2))},
		},
	)
	return &Connection{client: client}, client
}

func TestDeleteRemovesTheObject(t *testing.T) {
	conn, client := actionsConnection(t)
	if err := conn.Delete(context.Background(), KindPods, "default", "api"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := client.CoreV1().Pods("default").Get(context.Background(), "api", metav1.GetOptions{}); err == nil {
		t.Error("the pod is still there after the delete")
	}
	// The object it could not find is an error the dialog shows, not silence.
	if err := conn.Delete(context.Background(), KindPods, "default", "api"); err == nil {
		t.Error("deleting a pod that is gone said nothing")
	}
}

func TestScaleSetsTheReplicas(t *testing.T) {
	conn, client := actionsConnection(t)
	if err := conn.Scale(context.Background(), KindDeployments, "default", "web", 5); err != nil {
		t.Fatalf("scale: %v", err)
	}
	replicas, err := conn.Replicas(context.Background(), KindDeployments, "default", "web")
	if err != nil {
		t.Fatalf("read replicas: %v", err)
	}
	if replicas != 5 {
		t.Errorf("the deployment runs %d replicas, want 5", replicas)
	}
	if object, err := client.AppsV1().Deployments("default").Get(context.Background(), "web", metav1.GetOptions{}); err != nil || *object.Spec.Replicas != 5 {
		t.Errorf("the deployment's spec is %v, want 5", object)
	}
	if err := conn.Scale(context.Background(), KindPods, "default", "api", 2); err == nil ||
		!strings.Contains(err.Error(), "cannot be scaled") {
		t.Errorf("scaling a pod said %v, want it refused", err)
	}
}

func TestRestartStampsThePodTemplate(t *testing.T) {
	conn, client := actionsConnection(t)
	if err := conn.Restart(context.Background(), KindDeployments, "default", "web"); err != nil {
		t.Fatalf("restart: %v", err)
	}
	object, err := client.AppsV1().Deployments("default").Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment: %v", err)
	}
	stamp := object.Spec.Template.Annotations[restartAnnotation]
	if stamp == "" {
		t.Fatalf("the pod template has no restart stamp: %v", object.Spec.Template.Annotations)
	}
	if _, err := time.Parse(time.RFC3339, stamp); err != nil {
		t.Errorf("the restart stamp %q is not a time: %v", stamp, err)
	}
	if err := conn.Restart(context.Background(), KindPods, "default", "api"); err == nil ||
		!strings.Contains(err.Error(), "cannot be restarted") {
		t.Errorf("restarting a pod said %v, want it refused", err)
	}
}

func TestCordonFlipsTheSchedulableField(t *testing.T) {
	client := fake.NewClientset(&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-1"}})
	conn := &Connection{client: client}
	ctx := context.Background()

	if err := conn.Cordon(ctx, "node-1", true); err != nil {
		t.Fatalf("cordon: %v", err)
	}
	node, err := client.CoreV1().Nodes().Get(ctx, "node-1", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the node: %v", err)
	}
	if !node.Spec.Unschedulable {
		t.Error("the node is still schedulable after the cordon")
	}

	// The other direction is the same field, and the pods on the node are not
	// touched by either.
	if err := conn.Cordon(ctx, "node-1", false); err != nil {
		t.Fatalf("uncordon: %v", err)
	}
	node, err = client.CoreV1().Nodes().Get(ctx, "node-1", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the node again: %v", err)
	}
	if node.Spec.Unschedulable {
		t.Error("the node takes no pods after the uncordon")
	}

	// A node that is not there is the cluster's answer, in the verb asked for.
	if err := conn.Cordon(ctx, "missing", true); err == nil || !strings.Contains(err.Error(), "cordon missing") {
		t.Errorf("cordoning a node that is not there said %v", err)
	}
	if err := conn.Cordon(ctx, "missing", false); err == nil || !strings.Contains(err.Error(), "uncordon missing") {
		t.Errorf("uncordoning a node that is not there said %v", err)
	}
}

func TestTheKindsSayWhatCanChange(t *testing.T) {
	if !CanScale(KindDeployments) || !CanScale(KindStatefulSets) || CanScale(KindDaemonSets) || CanScale(KindPods) {
		t.Error("the scale check is wrong")
	}
	if !CanRestart(KindDeployments) || !CanRestart(KindStatefulSets) || !CanRestart(KindDaemonSets) || CanRestart(KindPods) {
		t.Error("the restart check is wrong")
	}
	if !CanCordon(KindNodes) || CanCordon(KindPods) {
		t.Error("the cordon check is wrong")
	}
}

func TestDeleteSupportsAllExtendedBuiltInKinds(t *testing.T) {
	ctx := context.Background()
	client := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}},
		&appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "rs-1", Namespace: "default"}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "cm-1", Namespace: "default"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "sec-1", Namespace: "default"}},
		&autoscalingv2.HorizontalPodAutoscaler{ObjectMeta: metav1.ObjectMeta{Name: "hpa-1", Namespace: "default"}},
		&corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "pvc-1", Namespace: "default"}},
		&corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: "pv-1"}},
		&storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: "sc-1"}},
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "sa-1", Namespace: "default"}},
		&rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "role-1", Namespace: "default"}},
		&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "rb-1", Namespace: "default"}},
		&rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: "cr-1"}},
		&rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "crb-1"}},
	)
	conn := &Connection{client: client}

	cases := []struct {
		kind, ns, name string
	}{
		{KindNamespaces, "", "team-a"},
		{KindReplicaSets, "default", "rs-1"},
		{KindConfigMaps, "default", "cm-1"},
		{KindSecrets, "default", "sec-1"},
		{KindHPAs, "default", "hpa-1"},
		{KindPVCs, "default", "pvc-1"},
		{KindPVs, "", "pv-1"},
		{KindStorageClasses, "", "sc-1"},
		{KindServiceAccounts, "default", "sa-1"},
		{KindRoles, "default", "role-1"},
		{KindRoleBindings, "default", "rb-1"},
		{KindClusterRoles, "", "cr-1"},
		{KindClusterRoleBindings, "", "crb-1"},
	}
	for _, tc := range cases {
		if err := conn.Delete(ctx, tc.kind, tc.ns, tc.name); err != nil {
			t.Errorf("delete %s %s/%s: %v", tc.kind, tc.ns, tc.name, err)
		}
	}
}

func TestDrainCordonsAndEvictsNonDaemonSetPods(t *testing.T) {
	ctx := context.Background()
	client := fake.NewClientset(
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-1"}},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "default"},
			Spec:       corev1.PodSpec{NodeName: "node-1"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "ds-agent",
				Namespace: "kube-system",
				OwnerReferences: []metav1.OwnerReference{{
					Kind:       "DaemonSet",
					Name:       "agent",
					Controller: ptr(true),
				}},
			},
			Spec:   corev1.PodSpec{NodeName: "node-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "kube-apiserver-node-1",
				Namespace:   "kube-system",
				Annotations: map[string]string{corev1.MirrorPodAnnotationKey: "mirror"},
			},
			Spec:   corev1.PodSpec{NodeName: "node-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "other-pod", Namespace: "default"},
			Spec:       corev1.PodSpec{NodeName: "node-2"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)
	conn := &Connection{client: client}
	evicted, err := conn.Drain(ctx, "node-1", true)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if evicted != 1 {
		t.Fatalf("evicted %d pods, want 1", evicted)
	}
	node, err := client.CoreV1().Nodes().Get(ctx, "node-1", metav1.GetOptions{})
	if err != nil || !node.Spec.Unschedulable {
		t.Fatalf("node-1 should be cordoned after drain, err=%v node=%+v", err, node)
	}
}

func TestScaleReplicaSetAndTriggerCronJob(t *testing.T) {
	ctx := context.Background()
	client := fake.NewClientset(
		&appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{Name: "web-rs", Namespace: "default"},
			Spec:       appsv1.ReplicaSetSpec{Replicas: ptr(int32(1))},
		},
		&batchv1.CronJob{
			ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "default"},
			Spec: batchv1.CronJobSpec{
				Schedule: "0 0 * * *",
				JobTemplate: batchv1.JobTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "nightly"}},
					Spec: batchv1.JobSpec{
						Template: corev1.PodTemplateSpec{
							Spec: corev1.PodSpec{
								RestartPolicy: corev1.RestartPolicyNever,
								Containers:    []corev1.Container{{Name: "job", Image: "busybox"}},
							},
						},
					},
				},
			},
		},
	)
	conn := &Connection{client: client}

	if err := conn.Scale(ctx, KindReplicaSets, "default", "web-rs", 3); err != nil {
		t.Fatalf("scale replicaset: %v", err)
	}
	got, err := conn.Replicas(ctx, KindReplicaSets, "default", "web-rs")
	if err != nil || got != 3 {
		t.Fatalf("replicaset replicas=%d err=%v, want 3", got, err)
	}

	jobName, err := conn.TriggerCronJob(ctx, "default", "nightly")
	if err != nil {
		t.Fatalf("trigger cronjob: %v", err)
	}
	job, err := client.BatchV1().Jobs("default").Get(ctx, jobName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get triggered job: %v", err)
	}
	if job.Annotations["cronjob.kubernetes.io/instantiate"] != "manual" {
		t.Errorf("missing manual instantiate annotation: %v", job.Annotations)
	}
	if len(job.OwnerReferences) != 1 || job.OwnerReferences[0].Name != "nightly" {
		t.Errorf("unexpected ownerReferences: %+v", job.OwnerReferences)
	}
}

func TestSuspendCronJobAndEvictPod(t *testing.T) {
	ctx := context.Background()
	client := fake.NewClientset(
		&batchv1.CronJob{
			ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "default"},
			Spec:       batchv1.CronJobSpec{Schedule: "0 0 * * *"},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "default"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)
	conn := &Connection{client: client}

	if err := conn.SetCronJobSuspended(ctx, "default", "nightly", true); err != nil {
		t.Fatalf("suspend cronjob: %v", err)
	}
	cj, err := client.BatchV1().CronJobs("default").Get(ctx, "nightly", metav1.GetOptions{})
	if err != nil || cj.Spec.Suspend == nil || !*cj.Spec.Suspend {
		t.Fatalf("expected suspend=true, got %+v err=%v", cj.Spec.Suspend, err)
	}
	if err := conn.SetCronJobSuspended(ctx, "default", "nightly", false); err != nil {
		t.Fatalf("resume cronjob: %v", err)
	}
	cj, err = client.BatchV1().CronJobs("default").Get(ctx, "nightly", metav1.GetOptions{})
	if err != nil || cj.Spec.Suspend == nil || *cj.Spec.Suspend {
		t.Fatalf("expected suspend=false, got %+v err=%v", cj.Spec.Suspend, err)
	}

	if err := conn.EvictPod(ctx, "default", "api-1"); err != nil {
		t.Fatalf("evict pod: %v", err)
	}
}

func TestSaveSecretConfigMapAndNodeTaints(t *testing.T) {
	ctx := context.Background()
	client := fake.NewClientset(
		&corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "app-sec", Namespace: "default"},
			Data:       map[string][]byte{"old": []byte("123")},
		},
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "app-cfg", Namespace: "default"},
			Data:       map[string]string{"mode": "dev"},
		},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-1"}},
	)
	conn := &Connection{client: client}

	if err := conn.SaveSecretKeyValue(ctx, "default", "app-sec", "token", "s3cr3t", false); err != nil {
		t.Fatalf("save secret key: %v", err)
	}
	sec, _ := client.CoreV1().Secrets("default").Get(ctx, "app-sec", metav1.GetOptions{})
	if string(sec.Data["token"]) != "s3cr3t" || string(sec.Data["old"]) != "123" {
		t.Fatalf("unexpected secret data: %+v", sec.Data)
	}
	if err := conn.SaveSecretKeyValue(ctx, "default", "app-sec", "old", "", true); err != nil {
		t.Fatalf("delete secret key: %v", err)
	}
	sec, _ = client.CoreV1().Secrets("default").Get(ctx, "app-sec", metav1.GetOptions{})
	if _, exists := sec.Data["old"]; exists {
		t.Fatalf("expected old key deleted, got %+v", sec.Data)
	}

	if err := conn.SaveConfigMapKeyValue(ctx, "default", "app-cfg", "mode", "prod", false); err != nil {
		t.Fatalf("save configmap key: %v", err)
	}
	cm, _ := client.CoreV1().ConfigMaps("default").Get(ctx, "app-cfg", metav1.GetOptions{})
	if cm.Data["mode"] != "prod" {
		t.Fatalf("unexpected configmap data: %+v", cm.Data)
	}

	if err := conn.SaveNodeTaints(ctx, "node-1", []model.TaintDetail{{Key: "gpu", Value: "true", Effect: "NoSchedule"}}); err != nil {
		t.Fatalf("save node taints: %v", err)
	}
	n, _ := client.CoreV1().Nodes().Get(ctx, "node-1", metav1.GetOptions{})
	if len(n.Spec.Taints) != 1 || n.Spec.Taints[0].Key != "gpu" || n.Spec.Taints[0].Value != "true" {
		t.Fatalf("unexpected taints: %+v", n.Spec.Taints)
	}
}
