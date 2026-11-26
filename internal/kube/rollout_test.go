package kube

import (
	"context"
	"strconv"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

// A deployment keeps the ReplicaSets of its revisions until revisionHistoryLimit
// deletes them. The history reads them, a rollback writes one revision's pod
// template back, and a pause patches one field. Each goes through the client of
// the connection and says what the cluster said.

// rolloutConnection builds a deployment on revision 3 with three ReplicaSets, the
// way the deployment controller leaves them: numbered by annotation, owned by the
// deployment, one image per revision.
func rolloutConnection(t *testing.T) (*Connection, *fake.Clientset) {
	t.Helper()
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web",
			Namespace: "default",
			UID:       "deployment-uid",
			Labels:    map[string]string{"app": "web"},
			Annotations: map[string]string{
				revisionAnnotation:    "3",
				changeCauseAnnotation: "the deployment itself",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Selector:             &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Replicas:             ptr(int32(2)),
			RevisionHistoryLimit: ptr(int32(2)),
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "web", Image: "web:v3"}},
				},
			},
		},
	}
	client := fake.NewClientset(deployment)
	sets := []*appsv1.ReplicaSet{
		rolloutSet("web-1", "deployment-uid", 1, "web:v1", "first deploy"),
		rolloutSet("web-2", "deployment-uid", 2, "web:v2", "second deploy"),
		rolloutSet("web-3", "deployment-uid", 3, "web:v3", "third deploy"),
		// Another deployment's set, and one the controller has not numbered:
		// neither is a revision of this deployment.
		rolloutSet("other-1", "other-uid", 1, "other:v1", ""),
		{
			ObjectMeta: metav1.ObjectMeta{
				Name: "web-unnumbered", Namespace: "default",
				OwnerReferences: []metav1.OwnerReference{{
					Kind: "Deployment", Name: "web", UID: types.UID("deployment-uid"),
				}},
			},
		},
	}
	for _, set := range sets {
		if _, err := client.AppsV1().ReplicaSets("default").Create(context.Background(), set, metav1.CreateOptions{}); err != nil {
			t.Fatalf("create replica set %s: %v", set.Name, err)
		}
	}
	return &Connection{client: client}, client
}

// rolloutSet builds the ReplicaSet of one revision.
func rolloutSet(name, owner string, revision int, image, cause string) *appsv1.ReplicaSet {
	annotations := map[string]string{revisionAnnotation: strconv.Itoa(revision)}
	if cause != "" {
		annotations[changeCauseAnnotation] = cause
	}
	return &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "default",
			Annotations:     annotations,
			OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "web", UID: types.UID(owner)}},
		},
		Spec: appsv1.ReplicaSetSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "web", Image: image}},
				},
			},
		},
	}
}

func TestRevisionsReadTheSetsTheControllerKept(t *testing.T) {
	conn, _ := rolloutConnection(t)
	rollout, err := conn.Revisions(context.Background(), "default", "web")
	if err != nil {
		t.Fatalf("revisions: %v", err)
	}
	if rollout.Current != 3 {
		t.Errorf("current revision %d, want 3", rollout.Current)
	}
	if rollout.HistoryLimit != 2 {
		t.Errorf("history limit %d, want the 2 the deployment says", rollout.HistoryLimit)
	}
	if rollout.Paused {
		t.Error("the deployment is paused, want running")
	}
	if len(rollout.Revisions) != 3 {
		t.Fatalf("%d revisions, want 3: %+v", len(rollout.Revisions), rollout.Revisions)
	}
	for i, revision := range rollout.Revisions {
		want := i + 1
		if revision.Revision != want {
			t.Errorf("revision %d at position %d, want oldest first", revision.Revision, i)
		}
		if revision.Current != (want == 3) {
			t.Errorf("revision %d says current=%t", want, revision.Current)
		}
	}
	if got := rollout.Revisions[0].Images; got != "web:v1" {
		t.Errorf("revision 1 runs %q, want web:v1", got)
	}
	if got := rollout.Revisions[1].ChangeCause; got != "second deploy" {
		t.Errorf("revision 2 says %q, want its change cause", got)
	}
	if got := rollout.Revisions[0].ReplicaSet; got != "web-1" {
		t.Errorf("revision 1 is %q, want web-1", got)
	}
}

func TestRevisionsSkipOtherOwnersAndUnnumberedSets(t *testing.T) {
	conn, _ := rolloutConnection(t)
	rollout, err := conn.Revisions(context.Background(), "default", "web")
	if err != nil {
		t.Fatalf("revisions: %v", err)
	}
	for _, revision := range rollout.Revisions {
		if revision.ReplicaSet == "other-1" || revision.ReplicaSet == "web-unnumbered" {
			t.Errorf("%s is not a revision of this deployment", revision.ReplicaSet)
		}
	}
}

func TestRollbackWritesTheRevisionsTemplate(t *testing.T) {
	conn, client := rolloutConnection(t)
	if err := conn.Rollback(context.Background(), "default", "web", 1); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	deployment, err := client.AppsV1().Deployments("default").Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment back: %v", err)
	}
	if got := deployment.Spec.Template.Spec.Containers[0].Image; got != "web:v1" {
		t.Errorf("the pod template runs %q, want the image of revision 1", got)
	}
	if _, ok := deployment.Annotations[revisionAnnotation]; ok {
		// The controller numbers the rollback as a new revision only when the
		// deployment does not keep saying which one it is.
		t.Error("the deployment still carries a revision annotation")
	}
	if got := deployment.Annotations[changeCauseAnnotation]; got != "the deployment itself" {
		t.Errorf("the rollback changed the deployment's own annotation to %q", got)
	}
	if got := deployment.Labels["app"]; got != "web" {
		t.Errorf("the rollback changed the deployment's labels: %v", deployment.Labels)
	}
	if deployment.Spec.Replicas == nil || *deployment.Spec.Replicas != 2 {
		t.Error("the rollback changed the replicas")
	}
}

func TestRollbackToAGoneRevisionSaysWhy(t *testing.T) {
	conn, _ := rolloutConnection(t)
	err := conn.Rollback(context.Background(), "default", "web", 9)
	if err == nil {
		t.Fatal("a rollback to a revision that is gone said nothing")
	}
	if !strings.Contains(err.Error(), "no revision 9") ||
		!strings.Contains(err.Error(), "revisionHistoryLimit") {
		t.Errorf("the error is %q, want it to name the revision and the limit", err)
	}
}

func TestSetPausedPatchesTheField(t *testing.T) {
	conn, client := rolloutConnection(t)
	if err := conn.SetPaused(context.Background(), "default", "web", true); err != nil {
		t.Fatalf("pause: %v", err)
	}
	deployment, err := client.AppsV1().Deployments("default").Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment back: %v", err)
	}
	if !deployment.Spec.Paused {
		t.Error("the deployment is not paused after the patch")
	}
	if err := conn.SetPaused(context.Background(), "default", "web", false); err != nil {
		t.Fatalf("resume: %v", err)
	}
	deployment, err = client.AppsV1().Deployments("default").Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the deployment back: %v", err)
	}
	if deployment.Spec.Paused {
		t.Error("the deployment is still paused after the resume")
	}
}

func TestOnlyADeploymentRollsBackOrPauses(t *testing.T) {
	for _, kind := range []string{KindPods, KindStatefulSets, KindDaemonSets, KindJobs} {
		if CanRollback(kind) || CanPause(kind) {
			t.Errorf("%s offers a rollout action it has no revisions for", kind)
		}
	}
	if !CanRollback(KindDeployments) || !CanPause(KindDeployments) {
		t.Error("a deployment offers neither a rollback nor a pause")
	}
}

func TestARowAndADetailSayWhetherARolloutIsPaused(t *testing.T) {
	running := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: "web", Namespace: "default",
			Annotations: map[string]string{revisionAnnotation: "4"},
		},
	}
	if row := deploymentRow(running); row.Paused {
		t.Error("a running deployment's row says it is paused")
	}
	detail := deploymentDetail(running)
	if detail.Paused {
		t.Error("a running deployment's panel says it is paused")
	}
	if detail.Revision != 4 {
		t.Errorf("the panel reads revision %d, want 4", detail.Revision)
	}
	for _, field := range detail.Fields {
		if field.Name == "Rollout" {
			t.Errorf("a running deployment's panel has a %q field", field.Name)
		}
	}

	paused := running.DeepCopy()
	paused.Spec.Paused = true
	if row := deploymentRow(paused); !row.Paused {
		t.Error("a paused deployment's row does not say so, and its menu offers a pause")
	}
	detail = deploymentDetail(paused)
	if !detail.Paused {
		t.Error("a paused deployment's panel does not say so")
	}
	found := false
	for _, field := range detail.Fields {
		if field.Name == "Rollout" && field.Value == "paused" {
			found = true
		}
	}
	if !found {
		// The status column keeps saying what the deployment does: the pause is
		// said here instead.
		t.Errorf("a paused deployment's panel has no pause field: %+v", detail.Fields)
	}
}
