package app

import (
	"context"
	"fmt"

	"github.com/xushc/kubelens/internal/kube"
)

// RolloutSource is the part of a connection that reads a Deployment's rollout
// history and changes it: a rollback to one of its revisions, and the pause that
// stops a rolling update where it is. The window takes the connection as one
// when it reads or answers these, so a test source without them cannot change a
// rollout.
type RolloutSource interface {
	// Revisions reads the revisions the Deployment's ReplicaSets remember.
	Revisions(ctx context.Context, namespace, name string) (kube.Rollout, error)
	// Rollback sets the Deployment's pod template back to one revision's.
	Rollback(ctx context.Context, namespace, name string, revision int) error
	// SetPaused stops the controller where it is, or lets it go on.
	SetPaused(ctx context.Context, namespace, name string, paused bool) error
}

// rolloutAnswer is what the background read of a Deployment's history brought
// back to the main thread.
type rolloutAnswer struct {
	gen     int
	target  actionTarget
	rollout kube.Rollout
	err     error
}

// openRollout opens the rollout history of the Deployment the panel shows. The
// history lives in the ReplicaSets the controller keeps, which the watch does
// not hold, so the background reads it and the dialog says what it is doing
// until the answer comes.
func (s *State) openRollout() {
	detail := s.detail
	if detail == nil {
		return
	}
	source, ok := s.src.(RolloutSource)
	if !ok {
		s.status = "rollout history needs a live connection"
		return
	}
	s.rolloutTarget = actionTarget{
		Kind: detail.Kind, Plural: s.kind, Namespace: detail.Namespace, Name: detail.Name,
		CurrentRevision: detail.Revision,
	}
	s.rollout = kube.Rollout{}
	s.rolloutErr, s.rolloutBusy = "", false
	s.rolloutOpen, s.rolloutLoading = true, true
	s.loadRollout(source)
}

// loadRollout reads the deployment's revisions in the background, keeping what
// it brings for the dialog.
func (s *State) loadRollout(source RolloutSource) {
	s.rolloutLoading, s.rolloutErr = true, ""
	gen, ctx, target := s.gen, s.ctx, s.rolloutTarget
	go func() {
		rollout, err := source.Revisions(ctx, target.Namespace, target.Name)
		s.rolloutAnswers <- rolloutAnswer{gen: gen, target: target, rollout: rollout, err: err}
		s.wakeUp()
	}()
}

// flushRollout takes the histories the background read.
func (s *State) flushRollout() {
	for drained := false; !drained; {
		select {
		case answer := <-s.rolloutAnswers:
			s.applyRolloutAnswer(answer)
		default:
			drained = true
		}
	}
}

// applyRolloutAnswer takes one read of a history, dropping an answer for another
// connection, another deployment, or a dialog that was closed meanwhile.
func (s *State) applyRolloutAnswer(answer rolloutAnswer) {
	if answer.gen != s.gen || !s.rolloutOpen {
		return
	}
	if answer.target.Name != s.rolloutTarget.Name || answer.target.Namespace != s.rolloutTarget.Namespace {
		return
	}
	s.rolloutLoading = false
	if answer.err != nil {
		s.rolloutErr = answer.err.Error()
		return
	}
	s.rollout, s.rolloutErr = answer.rollout, ""
	// The panel's own reading of the deployment may be older than this: a
	// rollback or a pause the dialog read now is the truth of the row.
	if answer.rollout.Current > 0 {
		s.rolloutTarget.CurrentRevision = answer.rollout.Current
	}
}

// closeRollout drops the history dialog.
func (s *State) closeRollout() {
	s.rolloutOpen, s.rolloutLoading, s.rolloutBusy = false, false, false
	s.rollout, s.rolloutErr = kube.Rollout{}, ""
	s.rolloutTarget = actionTarget{}
}

// askRollback asks before taking the deployment back to a revision the history
// showed.
func (s *State) askRollback(revision kube.Revision) {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{
		Kind:            detail.Kind,
		Plural:          s.kind,
		Namespace:       detail.Namespace,
		Name:            detail.Name,
		Revision:        revision.Revision,
		CurrentRevision: s.rollout.Current,
		Images:          revision.Images,
	}
	s.actionErr = ""
	s.closeRollout()
	s.confirm, s.modalOpen = confirmRollback, true
}

// runRolloutUndo takes the deployment back to the revision the dialog asks about.
func (s *State) runRolloutUndo() {
	source, ok := s.src.(RolloutSource)
	if !ok {
		s.actionErr = "changing the cluster needs a live connection"
		return
	}
	target, ctx, gen := s.target, s.ctx, s.gen
	s.actionErr = ""
	go func() {
		err := source.Rollback(ctx, target.Namespace, target.Name, target.Revision)
		s.actions <- actionResult{
			gen:  gen,
			what: fmt.Sprintf("rolled %s %s back to revision %d", target.Kind, target.Name, target.Revision),
			err:  err,
		}
		s.wakeUp()
	}()
}

// askPause asks before stopping the deployment's rolling update where it is, or
// letting it go on. The panel's reading of the deployment says which of the two
// it is now.
func (s *State) askPause() {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{
		Kind:      detail.Kind,
		Plural:    s.kind,
		Namespace: detail.Namespace,
		Name:      detail.Name,
		Paused:    !detail.Paused,
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmPause, true
}

// runPause stops the controller, or lets it go on.
func (s *State) runPause() {
	source, ok := s.src.(RolloutSource)
	if !ok {
		s.actionErr = "changing the cluster needs a live connection"
		return
	}
	target, ctx, gen := s.target, s.ctx, s.gen
	what := "paused " + target.Kind + " " + target.Name
	if !target.Paused {
		what = "resumed " + target.Kind + " " + target.Name
	}
	s.actionErr = ""
	go func() {
		err := source.SetPaused(ctx, target.Namespace, target.Name, target.Paused)
		s.actions <- actionResult{gen: gen, what: what, err: err}
		s.wakeUp()
	}()
}
