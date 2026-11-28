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

// SuspendSource toggles spec.suspend on a CronJob.
type SuspendSource interface {
	SetCronJobSuspended(ctx context.Context, namespace, name string, suspend bool) error
}

// EvictSource gracefully evicts a Pod via the Eviction API.
type EvictSource interface {
	EvictPod(ctx context.Context, namespace, name string) error
}

// DataEditSource updates or removes individual keys in Secrets and ConfigMaps.
type DataEditSource interface {
	SaveSecretKeyValue(ctx context.Context, namespace, name, key, value string, remove bool) error
	SaveConfigMapKeyValue(ctx context.Context, namespace, name, key, value string, remove bool) error
}

// TaintsSource updates Node taints.
type TaintsSource interface {
	SaveNodeTaints(ctx context.Context, name string, taints []model.TaintDetail) error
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
	// confirmSuspend pauses or resumes CronJob scheduling.
	confirmSuspend
	// confirmEvict evicts a single Pod via the Eviction API.
	confirmEvict
	// confirmDebug injects an ephemeral debug container into a Pod.
	confirmDebug
	// confirmDataEdit adds, updates, or deletes a single key on a Secret or ConfigMap.
	confirmDataEdit
	// confirmTaints edits Node taints.
	confirmTaints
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
	// Suspended is the next suspend state for confirmSuspend.
	Suspended bool
	// DebugImage & DebugTarget hold choices for confirmDebug.
	DebugImage  string
	DebugTarget string
	// DataKey / DataValue / DataIsSecret / DataAdding / DataRemove hold confirmDataEdit fields.
	DataKey      string
	DataValue    string
	DataIsSecret bool
	DataAdding   bool
	DataRemove   bool
	// TaintsText holds newline-separated key=value:Effect specs for confirmTaints.
	TaintsText string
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
	if !capsOf(s.kind).CanDelete {
		if capsOf(s.kind).AppAggregate {
			s.status = "an application is a group of objects, not one to delete"
		}
		return
	}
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

func (s *State) askSuspend() {
	detail := s.detail
	if detail == nil {
		return
	}
	currentlySuspended := detail.Status == "Suspended" || cronJobDetailSuspended(detail)
	s.target = actionTarget{
		Kind:      detail.Kind,
		Plural:    s.kind,
		Namespace: detail.Namespace,
		Name:      detail.Name,
		Suspended: !currentlySuspended,
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmSuspend, true
}

func cronJobDetailSuspended(detail *model.Detail) bool {
	if detail == nil {
		return false
	}
	for _, f := range detail.Fields {
		if f.Name == "Suspend" && strings.EqualFold(strings.TrimSpace(f.Value), "true") {
			return true
		}
	}
	return false
}

func (s *State) askEvict() {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{Kind: detail.Kind, Plural: s.kind, Namespace: detail.Namespace, Name: detail.Name}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmEvict, true
}

func (s *State) askDebug() {
	detail := s.detail
	if detail == nil {
		return
	}
	targetContainer := ""
	if len(detail.Containers) > 0 {
		targetContainer = detail.Containers[0].Name
	}
	s.target = actionTarget{
		Kind:        detail.Kind,
		Plural:      s.kind,
		Namespace:   detail.Namespace,
		Name:        detail.Name,
		DebugImage:  kube.DefaultDebugImage,
		DebugTarget: targetContainer,
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmDebug, true
}

func (s *State) askAddData(isSecret bool) {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{
		Kind:         detail.Kind,
		Plural:       s.kind,
		Namespace:    detail.Namespace,
		Name:         detail.Name,
		DataIsSecret: isSecret,
		DataAdding:   true,
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmDataEdit, true
}

func (s *State) askEditData(key, value string, isSecret bool) {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{
		Kind:         detail.Kind,
		Plural:       s.kind,
		Namespace:    detail.Namespace,
		Name:         detail.Name,
		DataKey:      key,
		DataValue:    value,
		DataIsSecret: isSecret,
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmDataEdit, true
}

func (s *State) askDeleteData(key string, isSecret bool) {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{
		Kind:         detail.Kind,
		Plural:       s.kind,
		Namespace:    detail.Namespace,
		Name:         detail.Name,
		DataKey:      key,
		DataIsSecret: isSecret,
		DataRemove:   true,
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmDataEdit, true
}

func (s *State) askEditTaints() {
	detail := s.detail
	if detail == nil {
		return
	}
	lines := make([]string, 0, len(detail.Taints))
	for _, t := range detail.Taints {
		lines = append(lines, formatTaintLine(t))
	}
	s.target = actionTarget{
		Kind:       detail.Kind,
		Plural:     s.kind,
		Namespace:  detail.Namespace,
		Name:       detail.Name,
		TaintsText: strings.Join(lines, "\n"),
	}
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmTaints, true
}

func formatTaintLine(t model.TaintDetail) string {
	eff := t.Effect
	if eff == "" {
		eff = "NoSchedule"
	}
	if t.Value == "" {
		return t.Key + ":" + eff
	}
	return t.Key + "=" + t.Value + ":" + eff
}

func parseTaintLines(raw string) ([]model.TaintDetail, error) {
	var out []model.TaintDetail
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		kv, effect, hasEffect := strings.Cut(line, ":")
		kv = strings.TrimSpace(kv)
		effect = strings.TrimSpace(effect)
		if !hasEffect || effect == "" {
			effect = "NoSchedule"
		}
		switch effect {
		case "NoSchedule", "PreferNoSchedule", "NoExecute":
		default:
			return nil, fmt.Errorf("invalid taint effect %q (use NoSchedule, PreferNoSchedule, or NoExecute)", effect)
		}
		key, val, _ := strings.Cut(kv, "=")
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if key == "" {
			return nil, fmt.Errorf("taint %q is missing a key", line)
		}
		out = append(out, model.TaintDetail{Key: key, Value: val, Effect: effect})
	}
	return out, nil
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

// noticesModal renders the Notification Center modal listing recent status
// transitions, actions, and connection errors.
func (s *State) noticesModal(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(540).Gap(10).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, s.tr("Notifications")).FontSize(16).Bold().Grow(1)
			if len(s.notices) > 0 {
				if ui.Button(c, s.tr("Clear all")).Clicked() {
					s.notices = nil
					s.unreadNotices = 0
				}
			}
			if ui.Button(c, s.tr("Close")).Clicked() {
				s.noticesOpen = false
			}
		})
		ui.Divider(c)
		if len(s.notices) == 0 {
			ui.Column(c).Padding(24, 12).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, s.tr("No notifications yet.")).FontSize(12).TextColor(t.TextMuted)
			})
			return
		}
		ui.Scroll(c).MaxHeight(420).Children(func() {
			ui.Column(c).Gap(6).FillWidth().Children(func() {
				for _, item := range s.notices {
					dot := t.Accent
					switch item.level {
					case "error":
						dot = t.Danger
					case "warn":
						dot = t.Warning
					}
					ui.Row(c).Gap(8).Padding(7, 10).Radius(6).Background(subtleSurface(t)).
						AlignItems(ui.Center).FillWidth().Children(func() {
						ui.Text(c, "●").FontSize(7).TextColor(dot)
						ui.Text(c, item.at.Local().Format("15:04:05")).Font("monospace").FontSize(10.5).
							TextColor(t.TextMuted).Shrink(0)
						ui.Text(c, item.text).FontSize(11.5).Grow(1)
					})
				}
			})
		})
	})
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
	if s.pasteKubeOpen {
		ui.Modal(c, &s.pasteKubeOpen, func() { s.pasteKubeconfigModal(c) })
		if !s.pasteKubeOpen {
			s.closePasteKubeconfig()
		}
		return
	}
	if s.hotbarProfileOpen {
		ui.Modal(c, &s.hotbarProfileOpen, func() { s.hotbarProfileModal(c) })
		return
	}
	if s.rbacOpen {
		ui.Modal(c, &s.rbacOpen, func() { s.rbacModal(c) })
		if !s.rbacOpen {
			s.closeRBACCheck()
		}
		return
	}
	if s.cpOpen {
		ui.Modal(c, &s.cpOpen, func() { s.podCopyModal(c) })
		if !s.cpOpen {
			s.closePodCopy()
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
	if s.clusterPrefsOpen {
		ui.Modal(c, &s.clusterPrefsOpen, func() { s.clusterPrefsModal(c) })
		if !s.clusterPrefsOpen {
			s.closeClusterPrefs()
		}
		return
	}
	if s.noticesOpen {
		ui.Modal(c, &s.noticesOpen, func() { s.noticesModal(c) })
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
		ui.Text(c, s.tr("Delete")+" "+s.target.Kind+" "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, s.tr("This cannot be undone. Whatever the object owns goes with it.")).
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.TextInput(c, &s.typed).AutoFocus().Label(s.tr("Type the name to confirm")).Placeholder(s.target.Name).Width(320)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			confirm := ui.PrimaryButton(c, s.tr("Delete"))
			if s.typed != s.target.Name {
				confirm.Disabled(true)
			}
			if confirm.Clicked() {
				s.runDelete()
			}
		})
	case confirmScale:
		ui.Text(c, s.tr("Scale")+" "+s.target.Kind+" "+s.target.Name).Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, s.tr("How many pods should it run?")).FontSize(12).TextColor(t.TextMuted)
		ui.TextInput(c, &s.target.Replicas).AutoFocus().Label(s.tr("Replicas")).Width(100)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, s.tr("Scale")).Clicked() {
				s.runScale()
			}
		})
	case confirmRestart:
		ui.Text(c, s.tr("Restart")+" "+s.target.Kind+" "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, s.tr("Its pods are replaced one by one: the service stays up, but every pod restarts.")).
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, s.tr("Restart")).Clicked() {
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
		ui.Text(c, s.tr(verb)+" node "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, s.tr(effect)+" "+s.tr("The pods already on the node stay where they are, and this is reversible.")).
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, s.tr(verb)).Clicked() {
				s.runCordon()
			}
		})
	case confirmDrain:
		ui.Text(c, s.tr("Drain")+" node "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, s.tr("The node is marked unschedulable first, then pods running on it are evicted via the Kubernetes Eviction API.")).
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Checkbox(c, &s.target.DrainIgnoreDaemonSets, s.tr("Ignore DaemonSet pods"))
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, s.tr("Drain")).Clicked() {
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
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, "Trigger").Clicked() {
				s.runTrigger()
			}
		})
	case confirmSuspend:
		verb := "Suspend"
		btn := "Suspend CronJob"
		desc := "Stops creating new scheduled Jobs until resumed."
		if !s.target.Suspended {
			verb = "Resume"
			btn = "Resume CronJob"
			desc = "Resumes creating scheduled Jobs on the CronJob's schedule."
		}
		ui.Text(c, s.tr(verb)+" CronJob "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, s.tr(desc)).FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, s.tr(btn)).Clicked() {
				s.runSuspend()
			}
		})
	case confirmEvict:
		ui.Text(c, s.tr("Evict")+" Pod "+s.target.Name+"?").Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, s.tr("Evicts the pod via the Kubernetes Eviction API, respecting PodDisruptionBudgets.")).
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, s.tr("Evict pod")).Clicked() {
				s.runEvict()
			}
		})
	case confirmDebug:
		ui.Text(c, s.tr("Attach debug container to ")+s.target.Name).Bold().MaxWidth(460)
		ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, s.tr("Adds an ephemeral container sharing the target container's process namespace and opens a shell.")).
			FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
		ui.TextInput(c, &s.target.DebugImage).AutoFocus().Label(s.tr("Debug image")).Placeholder(kube.DefaultDebugImage).Width(320)
		ui.TextInput(c, &s.target.DebugTarget).Label(s.tr("Target container (optional)")).Width(320)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, s.tr("Start debug shell")).Clicked() {
				target := s.target
				s.closeDialog()
				s.openDebugContainer(target.Namespace, target.Name, target.DebugTarget, target.DebugImage)
			}
		})
	case confirmDataEdit:
		switch {
		case s.target.DataRemove:
			ui.Text(c, s.tr("Delete key ")+s.target.DataKey+"?").Bold().MaxWidth(460)
			ui.Text(c, s.target.where()+" · "+s.target.Name).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, s.tr("Removes this entry from the object immediately.")).FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.tr("Cancel")).Clicked() {
					s.closeDialog()
				}
				if ui.PrimaryButton(c, s.tr("Delete key")).Clicked() {
					s.runDataEdit()
				}
			})
		default:
			title := s.tr("Edit key ") + s.target.DataKey
			if s.target.DataAdding {
				title = s.tr("Add key")
			}
			ui.Text(c, title+" · "+s.target.Name).Bold().MaxWidth(460)
			ui.Text(c, s.target.where()).FontSize(11).TextColor(t.TextMuted)
			if s.target.DataAdding {
				ui.TextInput(c, &s.target.DataKey).AutoFocus().Label(s.tr("Key")).Placeholder("APP_TOKEN").Width(380)
			}
			if s.target.DataIsSecret {
				ui.Text(c, s.tr("Plaintext value (automatically base64-encoded when saved):")).
					FontSize(11).TextColor(t.TextMuted)
			}
			valInput := ui.TextInput(c, &s.target.DataValue).Multiline(true).Label(s.tr("Value")).Width(420).Height(130)
			if !s.target.DataAdding {
				valInput.AutoFocus()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.tr("Cancel")).Clicked() {
					s.closeDialog()
				}
				if ui.PrimaryButton(c, s.tr("Save")).Clicked() {
					s.runDataEdit()
				}
			})
		}
	case confirmTaints:
		ui.Text(c, s.tr("Edit taints")+" · "+s.target.Name).Bold().MaxWidth(460)
		ui.Text(c, s.tr("One taint per line as key=value:Effect (NoSchedule, PreferNoSchedule, NoExecute). Clear all lines to remove all taints.")).
			FontSize(11).TextColor(t.TextMuted).MaxWidth(460)
		ui.TextInput(c, &s.target.TaintsText).Multiline(true).AutoFocus().Label(s.tr("Taints")).
			Placeholder("dedicated=gpu:NoSchedule").Width(420).Height(130)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, s.tr("Cancel")).Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, s.tr("Save taints")).Clicked() {
				s.runSaveTaints()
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

func (s *State) runSuspend() {
	ss, ok := s.src.(SuspendSource)
	if !ok {
		s.actionErr = "suspending a cronjob needs a live connection"
		return
	}
	target := s.target
	s.actionErr = ""
	gen := s.gen
	verb := "suspended"
	if !target.Suspended {
		verb = "resumed"
	}
	what := verb + " cronjob " + target.Name
	go func() {
		err := ss.SetCronJobSuspended(s.ctx, target.Namespace, target.Name, target.Suspended)
		s.actions <- actionResult{gen: gen, what: what, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

func (s *State) runEvict() {
	es, ok := s.src.(EvictSource)
	if !ok {
		s.actionErr = "evicting a pod needs a live connection"
		return
	}
	target := s.target
	s.actionErr = ""
	gen := s.gen
	what := "evicted pod " + target.Name
	go func() {
		err := es.EvictPod(s.ctx, target.Namespace, target.Name)
		s.actions <- actionResult{gen: gen, what: what, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

func (s *State) runDataEdit() {
	ds, ok := s.src.(DataEditSource)
	if !ok {
		s.actionErr = "editing key data needs a live connection"
		return
	}
	target := s.target
	key := strings.TrimSpace(target.DataKey)
	if key == "" {
		s.actionErr = "key name is required"
		return
	}
	s.actionErr = ""
	gen := s.gen
	what := "updated key " + key + " on " + target.Name
	if target.DataRemove {
		what = "deleted key " + key + " from " + target.Name
	}
	go func() {
		var err error
		if target.DataIsSecret {
			err = ds.SaveSecretKeyValue(s.ctx, target.Namespace, target.Name, key, target.DataValue, target.DataRemove)
		} else {
			err = ds.SaveConfigMapKeyValue(s.ctx, target.Namespace, target.Name, key, target.DataValue, target.DataRemove)
		}
		s.actions <- actionResult{gen: gen, what: what, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

func (s *State) runSaveTaints() {
	ts, ok := s.src.(TaintsSource)
	if !ok {
		s.actionErr = "editing node taints needs a live connection"
		return
	}
	taints, err := parseTaintLines(s.target.TaintsText)
	if err != nil {
		s.actionErr = err.Error()
		return
	}
	target := s.target
	s.actionErr = ""
	gen := s.gen
	what := "updated taints on node " + target.Name
	go func() {
		err := ts.SaveNodeTaints(s.ctx, target.Name, taints)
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
	if s.detail != nil && s.src != nil && s.phase == phaseLive {
		if d, ok := s.src.Detail(s.detail.Namespace, s.detail.Name); ok {
			s.detail = &d
		}
	}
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
	if capsOf(s.kind).AppAggregate {
		ui.Row(c).Padding(0, 12, 8, 12).Gap(6).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, s.tr("Logs")).Tooltip("Open logs for a pod in this application").Clicked() {
				s.openApplicationLogs()
			}
		})
		return
	}
	if capsOf(s.kind).HelmRelease {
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
	if s.kind == kube.KindPods {
		ui.Column(c).Padding(0, 12, 8, 12).Gap(5).FillWidth().Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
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
			})
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, s.tr("Debug")).Tooltip("Attach an ephemeral debug container and open a shell").Clicked() {
					s.askDebug()
				}
				if ui.Button(c, s.tr("Evict")).Tooltip("Evict this pod via the Eviction API").Clicked() {
					s.askEvict()
				}
				if ui.Button(c, s.tr("Files…")).Tooltip(s.tr("Download or upload files with this pod")).Clicked() {
					s.openPodCopy(detail.Namespace, detail.Name)
				}
				if ui.Button(c, "Delete").Tooltip("Remove the object from the cluster").Clicked() {
					s.askDelete()
				}
			})
		})
		return
	}
	ui.Row(c).FillWidth().Wrap().Padding(0, 12, 8, 12).Gap(5).AlignItems(ui.Center).Children(func() {
		if s.kind == kube.KindServices {
			if ui.Button(c, "Forward").Tooltip("Forward a service port through a pod").Clicked() {
				s.openForwardSelected()
			}
		}
		if kube.CanWorkloadLogs(s.kind) {
			if ui.Button(c, s.tr("Logs")).Tooltip("Stream aggregated logs across pods owned by this workload").Clicked() {
				s.openWorkloadLogsSelected()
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
		if kube.CanSuspend(s.kind) {
			label, tip := "Suspend", "Pause scheduled Jobs for this CronJob"
			if detail.Status == "Suspended" || cronJobDetailSuspended(detail) {
				label, tip = "Resume", "Resume scheduled Jobs for this CronJob"
			}
			if ui.Button(c, s.tr(label)).Tooltip(tip).Clicked() {
				s.askSuspend()
			}
		}
		if kube.CanCordon(s.kind) {
			if ui.Button(c, s.tr("Node shell")).Tooltip("Open a privileged shell on this node host").Clicked() {
				s.openNodeShell(detail.Name)
			}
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
			if ui.Button(c, s.tr("Taints")).Tooltip(s.tr("Edit node taints")).Clicked() {
				s.askEditTaints()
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
