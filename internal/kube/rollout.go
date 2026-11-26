package kube

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// A Deployment keeps the ReplicaSets of the revisions it went through, and each
// one carries a number the deployment controller wrote. Rollout history reads
// them, a rollback writes one revision's pod template back into the Deployment,
// and pause lets a rolling update be stopped where it is (DESIGN §8.7).

const (
	// revisionAnnotation is the number the deployment controller writes on the
	// ReplicaSet of a revision and on the Deployment itself, naming the revision
	// its pods are on.
	revisionAnnotation = "deployment.kubernetes.io/revision"
	// changeCauseAnnotation is what `kubectl annotate --record` writes to say
	// why a revision exists, which the history shows as its description.
	changeCauseAnnotation = "kubernetes.io/change-cause"
	// defaultHistoryLimit is how many old ReplicaSets the controller keeps when
	// the Deployment says nothing, which is the ten kubectl describes.
	defaultHistoryLimit int32 = 10
)

// Revision is one ReplicaSet a Deployment left behind: the images it ran, why it
// ran them, and whether the pods now are its.
type Revision struct {
	// Revision is the number the controller gave it.
	Revision int
	// ReplicaSet names the ReplicaSet that holds it.
	ReplicaSet string
	// Images are the container images of its pod template, as the images
	// column of a table words them.
	Images string
	// ChangeCause is what the change-cause annotation says, or empty.
	ChangeCause string
	// Created is when the ReplicaSet was made.
	Created time.Time
	// Current says the Deployment's pods are this revision.
	Current bool
}

// Rollout is a Deployment's history, as the panel shows it: the revisions its
// ReplicaSets remember, the revision its pods are on, whether the controller is
// paused, and how many revisions it was told to keep.
type Rollout struct {
	Deployment   string
	Current      int
	Paused       bool
	HistoryLimit int32
	// Revisions are the revisions the ReplicaSets still hold, oldest first.
	Revisions []Revision
}

// Revisions reads a Deployment's rollout history: every ReplicaSet it owns,
// with the revision number, images and change cause that explain it.
//
// The history is only as long as spec.revisionHistoryLimit lets it be: the
// controller deletes the ReplicaSets past that count, and their revisions go
// with them. The Rollout says the limit so the panel can explain a short list
// rather than pretend it is the whole story.
func (c *Connection) Revisions(ctx context.Context, namespace, name string) (Rollout, error) {
	deployment, err := c.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return Rollout{}, fmt.Errorf("read revisions of %s: %w", qualified(namespace, name), err)
	}
	sets, err := c.client.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return Rollout{}, fmt.Errorf("read the replica sets of %s: %w", qualified(namespace, name), err)
	}
	rollout := Rollout{
		Deployment:   name,
		Current:      revisionOfObject(deployment),
		Paused:       deployment.Spec.Paused,
		HistoryLimit: historyLimitOf(deployment),
	}
	for i := range sets.Items {
		set := &sets.Items[i]
		if !ownedBy(set, deployment) {
			continue
		}
		revision, ok := revisionOf(set)
		if !ok {
			// A ReplicaSet the controller has not numbered yet is not a
			// revision: it is the one being made.
			continue
		}
		rollout.Revisions = append(rollout.Revisions, Revision{
			Revision:    revision,
			ReplicaSet:  set.Name,
			Images:      images(set.Spec.Template.Spec.Containers),
			ChangeCause: set.Annotations[changeCauseAnnotation],
			Created:     set.CreationTimestamp.Time,
			Current:     revision == rollout.Current,
		})
	}
	sort.Slice(rollout.Revisions, func(i, j int) bool {
		return rollout.Revisions[i].Revision < rollout.Revisions[j].Revision
	})
	return rollout, nil
}

// Rollback takes a Deployment back to a revision, as
// `kubectl rollout undo --to-revision` does: the pod template of that revision's
// ReplicaSet becomes the Deployment's, and the Deployment's own revision
// annotation is dropped so the controller counts the rollback as a new revision
// rather than reusing the old one.
//
// Only the pod template is copied: the Deployment keeps its own labels,
// annotations and selectors, which is what makes the rollback a change of the
// workload rather than a replacement of it.
func (c *Connection) Rollback(ctx context.Context, namespace, name string, revision int) error {
	deployment, err := c.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("roll back %s: %w", qualified(namespace, name), err)
	}
	sets, err := c.client.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("roll back %s: %w", qualified(namespace, name), err)
	}
	var target *appsv1.ReplicaSet
	for i := range sets.Items {
		set := &sets.Items[i]
		if !ownedBy(set, deployment) {
			continue
		}
		if got, ok := revisionOf(set); ok && got == revision {
			target = set
			break
		}
	}
	if target == nil {
		// The controller deletes the ReplicaSets past revisionHistoryLimit, so
		// a revision that is gone cannot be rolled back to. Say why rather than
		// falling back to the oldest one there is.
		return fmt.Errorf("%s has no revision %d: its ReplicaSets keep the last %d revisions (spec.revisionHistoryLimit)",
			qualified(namespace, name), revision, historyLimitOf(deployment))
	}
	rolled := deployment.DeepCopy()
	rolled.Spec.Template = *target.Spec.Template.DeepCopy()
	delete(rolled.Annotations, revisionAnnotation)
	if _, err := c.client.AppsV1().Deployments(namespace).Update(ctx, rolled, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("roll back %s to revision %d: %w", qualified(namespace, name), revision, err)
	}
	return nil
}

// SetPaused stops a Deployment's rolling update where it is, or lets it go on,
// as `kubectl rollout pause` and `resume` patch spec.paused. The pods already
// running stay untouched: a paused controller makes no new pods and deletes
// none, which is what makes stopping a bad rollout cheap.
func (c *Connection) SetPaused(ctx context.Context, namespace, name string, paused bool) error {
	patch := fmt.Sprintf(`{"spec":{"paused":%t}}`, paused)
	if _, err := c.client.AppsV1().Deployments(namespace).Patch(ctx, name,
		types.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{}); err != nil {
		verb := "pause"
		if !paused {
			verb = "resume"
		}
		return fmt.Errorf("%s %s: %w", verb, qualified(namespace, name), err)
	}
	return nil
}

// CanRollback reports whether a kind keeps revisions a rollback can go back to,
// which only a Deployment does.
func CanRollback(kind string) bool { return kind == KindDeployments }

// CanPause reports whether a kind's controller can be paused, which only a
// Deployment's can.
func CanPause(kind string) bool { return kind == KindDeployments }

// ownedBy reports whether the controller of deployment owns set.
func ownedBy(set *appsv1.ReplicaSet, deployment *appsv1.Deployment) bool {
	for _, owner := range set.OwnerReferences {
		if owner.UID == deployment.UID && owner.Kind == "Deployment" {
			return true
		}
	}
	return false
}

// revisionOf reads the revision number a ReplicaSet carries.
func revisionOf(set *appsv1.ReplicaSet) (int, bool) {
	value, ok := set.Annotations[revisionAnnotation]
	if !ok || value == "" {
		return 0, false
	}
	revision, err := strconv.Atoi(value)
	if err != nil || revision <= 0 {
		return 0, false
	}
	return revision, true
}

// revisionOfObject reads the revision a Deployment says its pods are on.
func revisionOfObject(deployment *appsv1.Deployment) int {
	revision, err := strconv.Atoi(deployment.Annotations[revisionAnnotation])
	if err != nil || revision <= 0 {
		return 0
	}
	return revision
}

// historyLimitOf reads how many old revisions a Deployment keeps, which is ten
// when it says nothing.
func historyLimitOf(deployment *appsv1.Deployment) int32 {
	if deployment.Spec.RevisionHistoryLimit == nil {
		return defaultHistoryLimit
	}
	return *deployment.Spec.RevisionHistoryLimit
}
