package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// TestRealClusterActions changes a real cluster from the panel: scale a
// deployment up, roll it, and delete it, each after the dialog that asks about
// it, and each watched in the table as the cluster does it.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real.png mise exec -- go test ./internal/app -run TestRealClusterActions -v

func TestRealClusterActions(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	namespace := fmt.Sprintf("kubelens-actions-%d", time.Now().UnixNano()%1000000)
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: namespace},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	t.Cleanup(func() {
		police := metav1.DeletePropagationForeground
		if err := client.CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{PropagationPolicy: &police}); err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})
	name := "worker"
	replicas := int32(1)
	if _, err := client.AppsV1().Deployments(namespace).Create(ctx, &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": name}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{
					Name: "worker", Image: "busybox:1.36", Command: []string{"sh", "-c", "sleep 3600"},
				}}},
			},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create deployment: %v", err)
	}

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.setKind(kube.KindDeployments)
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 1, 60*time.Second)

	s.rowIdx = 0
	s.selectRow()
	s.openDetail()
	if !s.detailOpen {
		t.Fatal("the panel did not open on the deployment")
	}

	// Scale: the panel's form asks, the cluster answers, the table follows.
	s.askScale()
	if s.target.Replicas != "1" {
		t.Errorf("the form starts at %q, want the replicas it runs", s.target.Replicas)
	}
	s.target.Replicas = "2"
	s.runScale()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	waitRowValue(t, s, model.KeyReadyReplicas, "2/2", 90*time.Second)
	t.Logf("scaled to %s ready", s.shown[0].Value(model.KeyReadyReplicas))
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-scale.png", s)
	}

	// Restart: the pod template gets a new stamp, which is what rolls the pods.
	s.askRestart()
	s.runRestart()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	var stamp string
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		object, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("read the deployment: %v", err)
		}
		stamp = object.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"]
		if stamp != "" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if stamp == "" {
		t.Fatal("the restart left no stamp on the pod template")
	}
	t.Logf("restarted at %s", stamp)

	// Delete: the name typed is the confirmation, and the table loses the row.
	s.askDelete()
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-delete.png", s)
	}
	s.typed = "wrong-name"
	s.runDelete()
	if s.actionErr == "" {
		t.Error("a wrong name was taken as confirmation")
	}
	s.typed = name
	s.runDelete()
	waitActions(t, s, func() bool { return s.confirm == confirmNone })
	deadline = time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if len(s.shown) == 0 {
			t.Log("the deleted deployment left the table")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the deleted deployment is still in the table: %d rows", len(s.shown))
}

// waitRowValue drives the state until the table's only row holds value in the
// column key.
func waitRowValue(t *testing.T, s *State, key, value string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if len(s.shown) == 1 && s.shown[0].Value(key) == value {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := ""
	if len(s.shown) > 0 {
		got = s.shown[0].Value(key)
	}
	t.Fatalf("after %s the row shows %q in %s, want %q", timeout, got, key, value)
}
