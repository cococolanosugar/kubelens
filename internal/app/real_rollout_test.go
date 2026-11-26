package app

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// TestRealClusterRollout reads a real deployment's revisions, rolls it back to
// one of them, and pauses and resumes its rollout, each from the dialog that
// asks about it, and each checked against the cluster afterwards.
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-rollout.png mise exec -- go test ./internal/app -run TestRealClusterRollout -v

func TestRealClusterRollout(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	namespace := fmt.Sprintf("kubelens-rollout-%d", time.Now().UnixNano()%1000000)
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
	if _, err := client.AppsV1().Deployments(namespace).Create(ctx, deploymentForRevisions(namespace, name, 1),
		metav1.CreateOptions{}); err != nil {
		t.Fatalf("create deployment: %v", err)
	}
	waitDeployment(t, client, namespace, name, 2*time.Minute, func(d *appsv1.Deployment) bool {
		return d.Status.ReadyReplicas == 1 && deploymentRevision(d) == 1
	})
	// Two more changes to the pod template, each its own revision, with the
	// change cause kubectl records.
	for revision := 2; revision <= 3; revision++ {
		patchRevision(t, client, namespace, name, revision)
		waitDeployment(t, client, namespace, name, 2*time.Minute, func(d *appsv1.Deployment) bool {
			return d.Status.ReadyReplicas == 1 && deploymentRevision(d) == revision
		})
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
	if !s.detailOpen || s.detail.Revision != 3 {
		t.Fatalf("the panel shows revision %d, want 3", s.detail.Revision)
	}

	// The history: three revisions, the third one current.
	s.openRollout()
	waitActions(t, s, func() bool { return !s.rolloutLoading })
	if s.rolloutErr != "" {
		t.Fatalf("read the rollout history: %s", s.rolloutErr)
	}
	if len(s.rollout.Revisions) != 3 {
		t.Fatalf("%d revisions, want three: %+v", len(s.rollout.Revisions), s.rollout.Revisions)
	}
	for i, revision := range s.rollout.Revisions {
		if revision.Revision != i+1 {
			t.Errorf("revision %d at position %d, want oldest first", revision.Revision, i)
		}
		if revision.ChangeCause != fmt.Sprintf("apply %d", i+1) {
			t.Errorf("revision %d says %q, want its change cause", revision.Revision, revision.ChangeCause)
		}
	}
	t.Logf("history: %s", revisionSummary(s.rollout))
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-history.png", s)
	}

	// Rollback to revision 1: the template goes back, and the controller counts
	// the rollback as a new revision.
	s.askRollback(s.rollout.Revisions[0])
	if s.confirm != confirmRollback {
		t.Fatalf("the dialog is %v, want a rollback question", s.confirm)
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-rollback.png", s)
	}
	s.runRolloutUndo()
	waitActions(t, s, func() bool { return s.confirm != confirmRollback })
	waitDeployment(t, client, namespace, name, 2*time.Minute, func(d *appsv1.Deployment) bool {
		return d.Status.ReadyReplicas == 1 && deploymentRevision(d) == 4
	})
	rolled, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment back: %v", err)
	}
	if got := rolled.Spec.Template.Annotations["kubelens.test/build"]; got != "1" {
		t.Errorf("the pod template is build %q, want the first one", got)
	}
	if got := deploymentRevision(rolled); got != 4 {
		t.Errorf("the deployment is on revision %d, want a new one past the rollback", got)
	}
	t.Logf("rolled back to the first template, now on revision %d", deploymentRevision(rolled))

	// Pause: a template change made while paused makes no new revision, and no
	// new ReplicaSet; resume lets the rollout go on.
	s.refreshDetail()
	s.askPause()
	if !s.target.Paused {
		t.Fatal("a running deployment asks to pause it")
	}
	s.runPause()
	waitActions(t, s, func() bool { return s.confirm != confirmPause })
	waitDeployment(t, client, namespace, name, time.Minute, func(d *appsv1.Deployment) bool {
		return d.Spec.Paused
	})
	before := replicaSetCount(t, client, namespace, name)
	patchRevision(t, client, namespace, name, 5)
	time.Sleep(3 * time.Second)
	paused, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the paused deployment: %v", err)
	}
	if got := deploymentRevision(paused); got != 4 {
		t.Errorf("a paused deployment went to revision %d, want it to stay at 4", got)
	}
	if after := replicaSetCount(t, client, namespace, name); after != before {
		t.Errorf("a paused rollout made %d replica sets, want the %d it had", after, before)
	}

	// Resume: the change made while paused now becomes its own revision.
	s.detail = deploymentDetailForTest(paused)
	s.askPause()
	if s.target.Paused {
		t.Error("a paused deployment asks to pause it again")
	}
	s.runPause()
	waitActions(t, s, func() bool { return s.confirm != confirmPause })
	waitDeployment(t, client, namespace, name, 2*time.Minute, func(d *appsv1.Deployment) bool {
		return !d.Spec.Paused && d.Status.ReadyReplicas == 1 && deploymentRevision(d) == 5
	})
	t.Logf("resumed, now on revision 5")

	// A revision the controller no longer keeps cannot be rolled back to.
	conn, ok := s.src.(*kube.Connection)
	if !ok {
		t.Fatal("the window is not on a kube connection")
	}
	if err := conn.Rollback(context.Background(), namespace, name, 99); err == nil {
		t.Error("a rollback to a revision that is gone said nothing")
	} else if !strings.Contains(err.Error(), "no revision 99") {
		t.Errorf("the error is %q, want it to name the revision", err)
	}
}

// deploymentForRevisions builds the first version of the deployment the test
// rolls: a pod that sleeps, and the build it runs as an annotation, so each
// change to its template is a revision that can be told apart.
func deploymentForRevisions(namespace, name string, build int) *appsv1.Deployment {
	replicas := int32(1)
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   namespace,
			Annotations: map[string]string{"kubernetes.io/change-cause": "apply 1"},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      map[string]string{"app": name},
					Annotations: map[string]string{"kubelens.test/build": strconv.Itoa(build)},
				},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{
					Name: "worker", Image: "busybox:1.36",
					Command: []string{"sh", "-c", "sleep 3600"},
				}}},
			},
		},
	}
}

// patchRevision changes the pod template and the change cause, which is what
// makes a revision.
func patchRevision(t *testing.T, client kubernetes.Interface, namespace, name string, build int) {
	t.Helper()
	patch := fmt.Sprintf(`{"metadata":{"annotations":{"kubernetes.io/change-cause":"apply %d"}},`+
		`"spec":{"template":{"metadata":{"annotations":{"kubelens.test/build":"%d"}}}}}`, build, build)
	if _, err := client.AppsV1().Deployments(namespace).Patch(context.Background(), name,
		"application/strategic-merge-patch+json", []byte(patch), metav1.PatchOptions{}); err != nil {
		t.Fatalf("patch revision %d: %v", build, err)
	}
}

// waitDeployment polls the cluster until it stands as want says.
func waitDeployment(t *testing.T, client kubernetes.Interface, namespace, name string, timeout time.Duration,
	want func(*appsv1.Deployment) bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last *appsv1.Deployment
	for time.Now().Before(deadline) {
		deployment, err := client.AppsV1().Deployments(namespace).Get(context.Background(), name, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("read the deployment: %v", err)
		}
		last = deployment
		if want(deployment) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the deployment never stood as wanted: ready %d/%d revision %d paused %t",
		last.Status.ReadyReplicas, last.Status.Replicas, deploymentRevision(last), last.Spec.Paused)
}

// deploymentRevision reads the revision the deployment says its pods are on.
func deploymentRevision(deployment *appsv1.Deployment) int {
	revision, _ := strconv.Atoi(deployment.Annotations["deployment.kubernetes.io/revision"])
	return revision
}

// replicaSetCount counts the ReplicaSets the deployment owns.
func replicaSetCount(t *testing.T, client kubernetes.Interface, namespace, name string) int {
	t.Helper()
	sets, err := client.AppsV1().ReplicaSets(namespace).List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list the replica sets: %v", err)
	}
	count := 0
	for i := range sets.Items {
		for _, owner := range sets.Items[i].OwnerReferences {
			if owner.Kind == "Deployment" && owner.Name == name {
				count++
			}
		}
	}
	return count
}

// revisionSummary words a history for the test log.
func revisionSummary(rollout kube.Rollout) string {
	parts := make([]string, 0, len(rollout.Revisions))
	for _, revision := range rollout.Revisions {
		mark := ""
		if revision.Current {
			mark = "*"
		}
		parts = append(parts, fmt.Sprintf("r%d%s %s", revision.Revision, mark, revision.ChangeCause))
	}
	return strings.Join(parts, ", ")
}

// deploymentDetailForTest is the panel of a deployment the test reads back.
func deploymentDetailForTest(deployment *appsv1.Deployment) *model.Detail {
	return &model.Detail{
		Kind:      "Deployment",
		Namespace: deployment.Namespace,
		Name:      deployment.Name,
		Status:    "Available",
		Paused:    deployment.Spec.Paused,
		Revision:  deploymentRevision(deployment),
	}
}
