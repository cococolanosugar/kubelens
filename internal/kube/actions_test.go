package kube

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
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
