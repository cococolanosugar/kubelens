package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// ActionSource is a Source that changes the cluster: it deletes an object, sets
// a workload's replicas and rolls it. The window takes the connection as one
// when it answers these calls, so a test source without them cannot change
// anything.
type ActionSource interface {
	Delete(ctx context.Context, kind, namespace, name string) error
	Scale(ctx context.Context, kind, namespace, name string, replicas int32) error
	Restart(ctx context.Context, kind, namespace, name string) error
	Replicas(ctx context.Context, kind, namespace, name string) (int32, error)
	// Cordon keeps pods from being scheduled onto a node, or lets them again.
	Cordon(ctx context.Context, node string, unschedulable bool) error
}

// DrainSource is an ActionSource that can also cordon a node and evict its
// workloads cleanly.
type DrainSource interface {
	Drain(ctx context.Context, node string, ignoreDaemonSets bool) (int, error)
}

// TriggerSource can manually spawn a Job from a CronJob.
type TriggerSource interface {
	TriggerCronJob(ctx context.Context, namespace, name string) (string, error)
}

// confirm is what the dialog is asking about, if anything.
type confirm int

const (
	confirmNone confirm = iota
	confirmDelete
	confirmScale
	confirmRestart
	// confirmCordon is a node: the change is reversible, so it asks once rather
	// than for the name typed.
	confirmCordon
	// confirmDrain cordons a node and evicts non-mirror pods running on it.
	confirmDrain
	// confirmHelmUninstall is a Helm release rather than an object: it asks for
	// the release's name, as a delete does, because helm keeps the history of
	// what it removes and a mis-click costs a release.
	confirmHelmUninstall
	// confirmDeleteMany and confirmCordonMany act on every row chosen, one
	// after another, and keep the answers of each.
	confirmDeleteMany
	confirmCordonMany
	// confirmRollback takes a Deployment back to a revision its ReplicaSets
	// kept, and confirmPause stops its rolling update where it is (or lets it
	// go on): both are reversible, so each asks once.
	confirmRollback
	confirmPause
	// confirmSwitchCluster asks before closing active terminal or port-forward
	// sessions when switching to another cluster.
	confirmSwitchCluster
	// confirmTrigger asks before creating a manual Job from a CronJob.
	confirmTrigger
)

// actionTarget is the object a dialog will change, and what it will set it to.
type actionTarget struct {
	// Kind names the object as the dialog says it, singular; Plural names the
	// kind the connection calls, which is what the API is asked for.
	Kind      string
	Plural    string
	Namespace string
	Name      string
	// Replicas is what a scale asks for, as typed.
	Replicas string
	// Unschedulable is what a cordon sets: true to keep pods off the node.
	Unschedulable bool
	// DrainIgnoreDaemonSets skips DaemonSet-owned pods when draining a node.
	DrainIgnoreDaemonSets bool
	// Revision is the revision a rollback goes back to, Images the pod
	// template it ran and CurrentRevision the one the deployment is on now,
	// which the confirm dialog names so the move is not a number alone.
	Revision        int
	CurrentRevision int
	Images          string
	// Paused is what a pause sets: true to stop the rolling update.
	Paused bool
}

// where names the object as the dialog says it: with its namespace.
func (t actionTarget) where() string {
	if t.Namespace == "" {
		return t.Kind + " · cluster scope"
	}
	return t.Kind + " · namespace " + t.Namespace
}

// actionResult is what a background change brings back to the main thread.
type actionResult struct {
	gen  int
	what string
	err  error
}

// askDelete asks before deleting the object the panel shows.
func (s *State) askDelete() {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{Kind: detail.Kind, Plural: s.kind, Namespace: detail.Namespace, Name: detail.Name}
	s.typed = ""
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmDelete, true
}

// askScale asks how many replicas a workload should run, starting from what it
// runs now.
func (s *State) askScale() {
	detail := s.detail
	if detail == nil || s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		return
	}
	row := s.shown[s.rowIdx]
	replicas := desiredReplicas(row.Value(model.KeyReadyReplicas))
	s.target = actionTarget{
		Kind: detail.Kind, Plural: s.kind, Namespace: detail.Namespace, Name: detail.Name, Replicas: replicas,
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmScale, true
}

// desiredReplicas reads how many replicas a workload runs from its ready column,
// which reads "ready/desired".
func desiredReplicas(cell string) string {
	if _, after, ok := strings.Cut(cell, "/"); ok && after != "" {
		return after
	}
	if cell == "" {
		return "1"
	}
	return cell
}

// askRestart asks before rolling the object the panel shows.
func (s *State) askRestart() {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{Kind: detail.Kind, Plural: s.kind, Namespace: detail.Namespace, Name: detail.Name}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmRestart, true
}

// askCordon asks before keeping pods off a node, or letting them on again. The
// node's status says which of the two it is now.
func (s *State) askCordon() {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{
		Kind:          detail.Kind,
		Plural:        s.kind,
		Namespace:     detail.Namespace,
		Name:          detail.Name,
		Unschedulable: !nodeIsCordoned(detail.Status),
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmCordon, true
}

// askDrain asks before cordoning a node and evicting its workloads.
func (s *State) askDrain() {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{
		Kind:                  detail.Kind,
		Plural:                s.kind,
		Namespace:             detail.Namespace,
		Name:                  detail.Name,
		DrainIgnoreDaemonSets: true,
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmDrain, true
}

// askTrigger asks before manually instantiating a Job from a CronJob.
func (s *State) askTrigger() {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{Kind: detail.Kind, Plural: s.kind, Namespace: detail.Namespace, Name: detail.Name}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmTrigger, true
}

// nodeIsCordoned reports whether a node's status says it takes no new pods.
func nodeIsCordoned(status string) bool {
	return strings.Contains(status, "SchedulingDisabled")
}

// closeDialog drops the dialog and what it asked.
func (s *State) closeDialog() {
	wasSwitch := s.confirm == confirmSwitchCluster
	s.confirm, s.modalOpen = confirmNone, false
	s.typed, s.actionErr = "", ""
	s.switchTarget = -1
	s.batchRows, s.batchErrList = nil, nil
	s.batchDone, s.batchTotal, s.batchName = 0, 0, ""
	s.batchRunning, s.batchFinished = false, false
	if wasSwitch {
		s.syncContextIndex()
	}
}

// dialogs draws the dialog of the change being asked about, over the window.
func (s *State) dialogs(c *ui.Context) {
	// The welcome page of a first run is the window's own content rather than a
	// modal: it is drawn by View, and a modal over an empty table would cost the
	// backdrop its own layer for one page of text.
	// The command palette sits over everything: it is a way to anywhere.
	if s.paletteOpen {
		ui.Modal(c, &s.paletteOpen, func() { s.palettePage(c) })
		if !s.paletteOpen {
			s.closePalette()
		}
		return
	}
	// The settings page sits over the table, and under the dialogs of a change.
	if s.settingsOpen {
		ui.Modal(c, &s.settingsOpen, func() { s.settingsPage(c) })
		if !s.settingsOpen {
			s.closeSettingsPage()
		}
		return
	}
	if s.clustersOpen {
		ui.Modal(c, &s.clustersOpen, func() { s.clustersPage(c) })
		if !s.clustersOpen {
			s.closeClusters()
		}
		return
	}
	// A new release is chosen from a chart repository, and the repositories are
	// managed on their own page: both hold more than a question's worth of
	// fields, so they are pages as the upgrade one is.
	if s.installOpen {
		ui.Modal(c, &s.installOpen, func() { s.installPage(c) })
		if !s.installOpen {
			s.closeInstall()
		}
		return
	}
	if s.reposOpen {
		ui.Modal(c, &s.reposOpen, func() { s.reposPage(c) })
		if !s.reposOpen {
			s.closeRepos()
		}
		return
	}
	// The upgrade page sits over the table as the settings page does: it holds
	// an editor, which a dialog the size of a question has no room for.
	if s.upgradeOpen {
		ui.Modal(c, &s.upgradeOpen, func() { s.upgradePage(c) })
		if !s.upgradeOpen {
			s.closeUpgrade()
		}
		return
	}
	if s.historyOpen {
		ui.Modal(c, &s.historyOpen, func() { s.historyPage(c) })
		if !s.historyOpen {
			s.closeHistory()
		}
		return
	}
	// A deployment's rollout history is a page of its own: the revisions its
	// ReplicaSets kept, each one a rollback away.
	if s.rolloutOpen {
		ui.Modal(c, &s.rolloutOpen, func() { s.rolloutDialog(c) })
		if !s.rolloutOpen {
			s.closeRollout()
		}
		return
	}
	// The change that arrived while an edit was open is asked about before the
	// merge, and the merge's conflicts before the diff: the object the edit
	// writes must be built from the person's answers.
	if s.mergeOpen {
		ui.Modal(c, &s.mergeOpen, func() { s.mergeDialog(c) })
		if !s.mergeOpen {
			s.cancelMerge()
		}
		return
	}
	if s.changedOpen {
		ui.Modal(c, &s.changedOpen, func() { s.changedDialog(c) })
		if !s.changedOpen {
			s.cancelChanged()
		}
		return
	}
	// The diff sits over the dialog that asked for it: what the cluster says
	// about the object is read before the form is back.
	if s.diffOpen {
		ui.Modal(c, &s.diffOpen, func() { s.diffDialog(c) })
		if !s.diffOpen {
			// Escape or a click outside closes the diff without writing.
			s.closeDiff()
		}
		return
	}
	if s.creating {
		ui.Modal(c, &s.creating, func() { s.createDialog(c) })
		if !s.creating {
			s.closeCreate()
		}
		return
	}
	if s.confirm == confirmNone {
		return
	}
	ui.Modal(c, &s.modalOpen, func() { s.dialogBody(c) })
	if !s.modalOpen {
		// Escape or a click outside closed it.
		s.closeDialog()
	}
}

// dialogBody draws what the dialog asks, in the words of the change it makes.
func (s *State) dialogBody(c *ui.Context) {
	t := c.Theme()
	switch s.confirm {
	case confirmDelete:
		ui.Text(c, "Delete "+s.target.Kind+" "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "This cannot be undone. Whatever the object owns goes with it.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.TextInput(c, &s.typed).AutoFocus().Label("Type the name to confirm").Placeholder(s.target.Name).Width(320)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			confirm := ui.PrimaryButton(c, "Delete")
			if s.typed != s.target.Name {
				confirm.Disabled(true)
			}
			if confirm.Clicked() {
				s.runDelete()
			}
		})
	case confirmScale:
		ui.Text(c, "Scale "+s.target.Kind+" "+s.target.Name).Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "How many pods should it run?").FontSize(12).TextColor(t.TextMuted)
		ui.TextInput(c, &s.target.Replicas).AutoFocus().Label("Replicas").Width(100)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, "Scale").Clicked() {
				s.runScale()
			}
		})
	case confirmRestart:
		ui.Text(c, "Restart "+s.target.Kind+" "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "Its pods are replaced one by one: the service stays up, but every pod restarts.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, "Restart").Clicked() {
				s.runRestart()
			}
		})
	case confirmCordon:
		verb := "Cordon"
		effect := "New pods will not be scheduled onto it."
		if !s.target.Unschedulable {
			verb = "Uncordon"
			effect = "Pods may be scheduled onto it again."
		}
		ui.Text(c, verb+" node "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, effect+" The pods already on the node stay where they are, and this is reversible.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, verb).Clicked() {
				s.runCordon()
			}
		})
	case confirmDrain:
		ui.Text(c, "Drain node "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "The node is marked unschedulable first, then pods running on it are evicted via the Kubernetes Eviction API.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Checkbox(c, &s.target.DrainIgnoreDaemonSets, "Ignore DaemonSet pods")
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, "Drain").Clicked() {
				s.runDrain()
			}
		})
	case confirmRollback:
		ui.Text(c, "Roll "+s.target.Kind+" "+s.target.Name+" back to revision "+
			strconv.Itoa(s.target.Revision)+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		if s.target.CurrentRevision > 0 && s.target.CurrentRevision != s.target.Revision {
			ui.Text(c, "It is on revision "+strconv.Itoa(s.target.CurrentRevision)+" now.").
				FontSize(12).TextColor(t.TextMuted)
		}
		if s.target.Images != "" {
			ui.Text(c, "Its pods go back to "+s.target.Images+".").
				FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		}
		ui.Text(c, "The controller rolls the pods out again and counts this as a new revision, "+
			"so the history keeps going up rather than back.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, "Roll back").Clicked() {
				s.runRolloutUndo()
			}
		})
	case confirmPause:
		verb, effect := "Pause", "stops where it is"
		if !s.target.Paused {
			verb, effect = "Resume", "goes on"
		}
		ui.Text(c, verb+" the rollout of "+s.target.Kind+" "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "A paused controller makes no new pods and deletes none: a rollout "+effect+
			", and the pods running now stay. This is reversible.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, verb).Clicked() {
				s.runPause()
			}
		})
	case confirmHelmUninstall:
		ui.Text(c, "Uninstall "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, "Helm release · namespace "+s.target.Namespace).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "helm deletes the release and the objects it created, and forgets its history. "+
			"What the chart installed goes with it; nothing else does.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.TextInput(c, &s.typed).AutoFocus().Label("Type the name to confirm").Placeholder(s.target.Name).Width(320)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			uninstall := ui.PrimaryButton(c, "Uninstall")
			if s.typed != s.target.Name {
				uninstall.Disabled(true)
			}
			if uninstall.Clicked() {
				s.runUninstall()
			}
		})
	case confirmDeleteMany:
		s.deleteManyDialog(c)
	case confirmCordonMany:
		s.cordonManyDialog(c)
	case confirmSwitchCluster:
		ui.Text(c, "Switch to "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, "Cluster · "+s.active).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "Active terminal or port-forward sessions in "+s.active+" will be closed.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, "Switch cluster").Clicked() {
				s.confirmSwitch()
			}
		})
	case confirmTrigger:
		ui.Text(c, "Trigger CronJob "+s.target.Name+" now?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "Creates a new Job immediately from this CronJob's jobTemplate.").
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, "Trigger").Clicked() {
				s.runTrigger()
			}
		})
	}
	if s.actionErr != "" {
		ui.Text(c, s.actionErr).FontSize(11).TextColor(t.Danger).MaxWidth(460)
	}
}

// runDelete deletes what the dialog asked about, once its name is typed: the
// typed name is the confirmation, not only a decoration of the button.
func (s *State) runDelete() {
	if s.typed != s.target.Name {
		s.actionErr = "type " + s.target.Name + " to confirm the delete"
		return
	}
	target := s.target
	s.runAction("deleted "+target.Kind+" "+target.Name, func(ctx context.Context, src ActionSource) error {
		return src.Delete(ctx, target.Plural, target.Namespace, target.Name)
	})
}

// runScale sets the replicas the dialog asked for.
func (s *State) runScale() {
	target := s.target
	replicas, err := strconv.Atoi(strings.TrimSpace(target.Replicas))
	if err != nil || replicas < 0 || replicas > 1000 {
		s.actionErr = "the replicas are a number from 0 to 1000"
		return
	}
	s.runAction(fmt.Sprintf("scaled %s %s to %d", target.Kind, target.Name, replicas),
		func(ctx context.Context, src ActionSource) error {
			return src.Scale(ctx, target.Plural, target.Namespace, target.Name, int32(replicas))
		})
}

// runRestart rolls what the dialog asked about.
func (s *State) runRestart() {
	target := s.target
	s.runAction("restarted "+target.Kind+" "+target.Name, func(ctx context.Context, src ActionSource) error {
		return src.Restart(ctx, target.Plural, target.Namespace, target.Name)
	})
}

// runCordon keeps pods off a node, or lets them on again.
func (s *State) runCordon() {
	target := s.target
	what := "cordoned node " + target.Name
	if !target.Unschedulable {
		what = "uncordoned node " + target.Name
	}
	s.runAction(what, func(ctx context.Context, src ActionSource) error {
		return src.Cordon(ctx, target.Name, target.Unschedulable)
	})
}

func (s *State) runDrain() {
	ds, ok := s.src.(DrainSource)
	if !ok {
		s.actionErr = "draining a node needs a live connection"
		return
	}
	target := s.target
	s.actionErr = ""
	gen := s.gen
	go func() {
		evicted, err := ds.Drain(s.ctx, target.Name, target.DrainIgnoreDaemonSets)
		what := fmt.Sprintf("drained node %s (%d pods evicted)", target.Name, evicted)
		s.actions <- actionResult{gen: gen, what: what, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

func (s *State) runTrigger() {
	ts, ok := s.src.(TriggerSource)
	if !ok {
		s.actionErr = "triggering a cronjob needs a live connection"
		return
	}
	target := s.target
	s.actionErr = ""
	gen := s.gen
	go func() {
		jobName, err := ts.TriggerCronJob(s.ctx, target.Namespace, target.Name)
		what := "triggered job " + jobName
		s.actions <- actionResult{gen: gen, what: what, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// runAction changes the cluster in the background: the dialog stays open with
// the cluster's answer if it fails, and closes when the change went through and
// the watch brings it.
func (s *State) runAction(what string, run func(ctx context.Context, src ActionSource) error) {
	src, ok := s.src.(ActionSource)
	if !ok {
		s.actionErr = "changing the cluster needs a live connection"
		return
	}
	s.actionErr = ""
	gen := s.gen
	go func() {
		err := run(s.ctx, src)
		s.actions <- actionResult{gen: gen, what: what, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// applyAction takes what a background change brought.
func (s *State) applyAction(r actionResult) {
	if r.gen != s.gen {
		return
	}
	if r.err != nil {
		s.actionErr = r.err.Error()
		// A change the cluster refused: the dialog says so, and the log keeps
		// the cluster's own words for later.
		crashlog.Errorf("%s: %v", r.what, r.err)
		return
	}
	s.closeDialog()
	s.status = r.what
}

// flushActions takes the changes the background made.
func (s *State) flushActions() {
	for drained := false; !drained; {
		select {
		case r := <-s.actions:
			s.applyAction(r)
		default:
			drained = true
		}
	}
}

// actionButtons are the changes the panel offers for the object it shows.
func (s *State) actionButtons(c *ui.Context) {
	detail := s.detail
	if detail == nil {
		return
	}
	if s.kind == kindHelm {
		release, found := s.releaseOf(model.Row{Namespace: detail.Namespace, Name: detail.Name})
		ui.Row(c).Padding(0, 12, 8, 12).Gap(6).AlignItems(ui.Center).Children(func() {
			upgrade := ui.Button(c, "Upgrade").Tooltip("Render new values with a chart")
			if !found || s.helm == nil {
				upgrade.Disabled(true)
			}
			if upgrade.Clicked() {
				s.openUpgrade(release)
			}
			rollback := ui.Button(c, "Rollback").Tooltip("Take the release back to an earlier revision")
			if !found || s.helm == nil {
				rollback.Disabled(true)
			}
			if rollback.Clicked() {
				s.openHistory(release, true)
			}
			if ui.Button(c, "Uninstall").Tooltip("Remove the release and what it created").Clicked() {
				s.askUninstall()
			}
		})
		return
	}
	ui.Row(c).Padding(0, 12, 8, 12).Gap(5).AlignItems(ui.Center).Children(func() {
		if s.kind == kube.KindPods {
			if ui.Button(c, "Logs").Tooltip("Read the pod's logs (Ctrl+Shift+L)").Clicked() {
				s.openLogsSelected()
			}
			if ui.Button(c, "Terminal").Tooltip("Run a shell in the pod").Clicked() {
				s.openTerminalSelected()
			}
			if ui.Button(c, "Attach").Tooltip("Attach to the running container").Clicked() {
				s.openAttachSelected()
			}
			if ui.Button(c, "Forward").Tooltip("Forward a pod port locally").Clicked() {
				s.openForwardSelected()
			}
		}
		if s.kind == kube.KindServices {
			if ui.Button(c, "Forward").Tooltip("Forward a service port through a pod").Clicked() {
				s.openForwardSelected()
			}
		}
		if kube.CanRestart(s.kind) {
			if ui.Button(c, "Restart").Tooltip("Roll its pods, one by one").Clicked() {
				s.askRestart()
			}
		}
		if kube.CanScale(s.kind) {
			if ui.Button(c, "Scale").Tooltip("Set how many pods it runs").Clicked() {
				s.askScale()
			}
		}
		if kube.CanTrigger(s.kind) {
			if ui.Button(c, "Trigger").Tooltip("Run a Job from this CronJob now").Clicked() {
				s.askTrigger()
			}
		}
		if kube.CanCordon(s.kind) {
			label, tip := "Cordon", "Keep new pods off this node"
			if nodeIsCordoned(detail.Status) {
				label, tip = "Uncordon", "Let pods be scheduled onto this node again"
			}
			if ui.Button(c, label).Tooltip(tip).Clicked() {
				s.askCordon()
			}
			if ui.Button(c, "Drain").Tooltip("Cordon this node and evict its workloads").Clicked() {
				s.askDrain()
			}
		}
		if kube.CanRollback(s.kind) {
			if ui.Button(c, "History").Tooltip("The revisions this deployment went through").Clicked() {
				s.openRollout()
			}
		}
		if kube.CanPause(s.kind) {
			label, tip := "Pause", "Stop the rolling update where it is"
			if detail.Paused {
				label, tip = "Resume", "Let the rolling update go on"
			}
			if ui.Button(c, label).Tooltip(tip).Clicked() {
				s.askPause()
			}
		}
		if ui.Button(c, "Delete").Tooltip("Remove the object from the cluster").Clicked() {
			s.askDelete()
		}
	})
}
