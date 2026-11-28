package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"sigs.k8s.io/yaml"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
)

// ApplySource is a Source that writes an object with server-side apply, and
// checks it without writing when asked to. The window takes the connection as
// one when it answers this call, so a test source without it cannot write.
type ApplySource interface {
	Apply(ctx context.Context, o kube.ApplyOptions) (map[string]any, error)
}

// applyOutcome is what a background apply or check brings to the main thread.
type applyOutcome struct {
	gen   int
	dry   bool
	what  string
	error string
	// changed is set when the cluster's object is not the one the edit began
	// from, or not the one the check passed against: the page then offers a
	// merge, and nothing is written.
	changed bool
	// live is the object the background read, when it read one.
	live map[string]any
	// checked says the dry run ran, so live is the version it ran against.
	checked bool
}

// startEdit makes the YAML tab editable, on the object as the cluster holds it
// now: an edit is the object's own text, not a guess at it.
func (s *State) startEdit() {
	if s.detail == nil {
		return
	}
	s.yamlEdit = editor.State{Label: "YAML"}
	s.yamlEdit.Buffer = editor.NewBuffer(s.detail.YAML)
	s.yamlEdit.Buffer.SetLanguage(editor.LanguageFor("object.yaml"))
	s.editing, s.yamlErr = true, ""
	// What the edit began from: a newer object in the cluster is a change that
	// arrived meanwhile, which the check asks about before anything is written.
	s.editBase, s.checkLive = objectOfYAML(s.detail.YAML), nil
	s.changedOpen, s.mergeOpen, s.mergeErr = false, false, ""
	s.changedLive, s.changedFields = nil, nil
	s.mergeConflicts, s.mergeChoice = nil, nil
}

// cancelEdit drops the edit and shows the object as the cluster holds it.
func (s *State) cancelEdit() {
	s.editing, s.yamlErr = false, ""
	s.editBase, s.checkLive = nil, nil
	s.changedOpen, s.mergeOpen = false, false
	s.changedLive, s.changedFields = nil, nil
	s.mergeConflicts, s.mergeChoice = nil, nil
}

// previewEdit validates the edited object with a dry run: the cluster checks it
// as it would write it, and the diff the user is about to confirm shows both
// sides, with what the cluster refused on it.
func (s *State) previewEdit() {
	resource, ok := s.resourceOf(s.kind)
	if !ok {
		s.yamlErr = "the window cannot write " + s.kind
		return
	}
	object, err := objectFrom(s.yamlEdit.Buffer, "")
	if err != nil {
		s.yamlErr = err.Error()
		return
	}
	// The left side of the diff is the version this edit is measured against:
	// the one it began from, or — after a merge — the cluster's newer one.
	before := ""
	if s.editBase != nil {
		if text, err := yamlOfObject(s.editBase); err == nil {
			before = text
		}
	}
	if before == "" && s.detail != nil {
		before = s.detail.YAML
	}
	after := ""
	if s.yamlEdit.Buffer != nil {
		after = s.yamlEdit.Buffer.String()
	}
	who := s.kind
	if s.detail != nil {
		who = s.detail.Kind + " " + s.detail.Name
	}
	s.check(kube.ApplyOptions{
		Resource:  resource,
		Namespace: s.detailNamespace(),
		Object:    object,
	}, "apply", who, before, after)
}

// objectFrom parses an edited object: the YAML the cluster can take, or why it
// cannot take it.
func objectFrom(buffer *editor.Buffer, _ string) (map[string]any, error) {
	if buffer == nil {
		return nil, fmt.Errorf("nothing is being edited")
	}
	var object map[string]any
	if err := yaml.Unmarshal([]byte(buffer.String()), &object); err != nil {
		return nil, fmt.Errorf("this is not YAML: %w", err)
	}
	if len(object) == 0 {
		return nil, fmt.Errorf("the object is empty")
	}
	meta, _ := object["metadata"].(map[string]any)
	if name, _ := meta["name"].(string); name == "" {
		return nil, fmt.Errorf("the object needs metadata.name")
	}
	return object, nil
}

// detailNamespace is the namespace the edited object lives in.
func (s *State) detailNamespace() string {
	if s.detail == nil {
		return ""
	}
	return s.detail.Namespace
}

// check asks the cluster about an object before anything is written, and keeps
// what it will write and both sides of the diff for the confirm.
func (s *State) check(o kube.ApplyOptions, verb, who, before, after string) {
	// What is checked is what will be written, and the check is a dry run of
	// it: the cluster validates the object without keeping it.
	o.DryRun = true
	s.pending = o
	s.pending.DryRun = false
	s.pendingVerb, s.pendingWho = verb, who
	s.diffOld, s.diffNew = before, after
	s.previewing = true
	s.applyInBackground(o, verb)
}

// applyInBackground checks or writes an object off the main thread. A check
// and the write it leads to both ask the cluster for the object first: an edit
// is a change to the version the person saw, so a newer one is merged rather
// than written over.
func (s *State) applyInBackground(o kube.ApplyOptions, verb string) {
	src, ok := s.src.(ApplySource)
	if !ok {
		s.yamlErr = "writing needs a live connection"
		s.previewing = false
		return
	}
	fresh := freshSource(s.src)
	gen := s.gen
	who := s.pendingWho
	editBase, checkLive := s.editBase, s.checkLive
	namespace, name := o.Namespace, objectName(o.Object)
	wake := s.wake
	ctx := context.WithoutCancel(s.ctx)
	go func() {
		// What the cluster holds now says two things: whether the object moved
		// under the edit (or under the check), and what a merge would work with.
		var live map[string]any
		if fresh != nil && name != "" {
			if object, err := fresh.Object(ctx, o.Resource, namespace, name); err == nil {
				live = object
			}
		}
		if live != nil {
			moved := o.DryRun && editBase != nil && !kube.SameObject(editBase, live)
			if !o.DryRun && checkLive != nil && !kube.SameObject(checkLive, live) {
				moved = true
			}
			if moved {
				s.applies <- applyOutcome{
					gen: gen, dry: o.DryRun, what: pastTense(verb) + " " + who,
					changed: true, live: live,
				}
				if wake != nil {
					wake()
				}
				return
			}
		}
		_, err := src.Apply(ctx, o)
		outcome := applyOutcome{
			gen: gen, dry: o.DryRun, what: pastTense(verb) + " " + who,
			live: live, checked: o.DryRun && live != nil,
		}
		if err != nil {
			outcome.error = err.Error()
			// A write the cluster refused is worth reading later, whether or
			// not the page showed it: a conflict, a field it will not take, the
			// credentials of this context.
			crashlog.Errorf("%s: %v", outcome.what, err)
		}
		s.applies <- outcome
		if wake != nil {
			wake()
		}
	}()
}

// pastTense says what was done, after it was done.
func pastTense(verb string) string {
	switch verb {
	case "check":
		return "checked"
	case "create":
		return "created"
	}
	return "applied"
}

// applyChecked writes the object the diff showed, after the user confirmed it.
func (s *State) applyChecked() {
	o := s.pending
	o.DryRun = false
	s.applyBusy = true
	s.applyInBackground(o, s.pendingVerb)
}

// closeDiff drops the diff without writing.
func (s *State) closeDiff() {
	s.diffOpen, s.diffErr, s.applyBusy = false, "", false
}

// openDiff shows the two sides of what is about to be written, with what the
// cluster said about it: a check that passed opens it to confirm, and one the
// cluster refused opens it with the refusal on it, to fix or drop.
func (s *State) openDiff(said string) {
	s.diff = editor.DiffState{
		Old:    editor.NewBuffer(s.diffOld),
		New:    editor.NewBuffer(s.diffNew),
		Layout: editor.DiffSplit,
	}
	s.diffErr = said
	s.diffOpen, s.applyBusy, s.previewing = true, false, false
	s.commit = said == ""
}

// applyOutcomeOf takes what a background check or write brought.
func (s *State) applyOutcomeOf(o applyOutcome) {
	if o.gen != s.gen {
		return
	}
	if o.changed {
		// The object moved under the edit (or under the check): the page asks
		// for a merge, and nothing is written.
		s.openChanged(o.live)
		return
	}
	if o.checked {
		// The version the check ran against is what the write must still find.
		s.checkLive = o.live
	}
	switch {
	case o.dry:
		// The check passed or was refused: either way the user sees the change
		// and the cluster's words before anything is written.
		s.yamlErr, s.createErr = "", ""
		s.conflict = conflictIn(o.error)
		s.openDiff(o.error)
	case o.error != "":
		// The write was refused: the diff stays open with the refusal on it.
		s.applyBusy = false
		s.diffErr, s.commit = o.error, false
		s.conflict = conflictIn(o.error)
		if !s.diffOpen {
			s.openDiff(o.error)
		}
	default:
		s.diffOpen, s.diffErr, s.commit, s.applyBusy = false, "", false, false
		s.conflict = false
		// The write is done: nothing keeps the force it may have been given,
		// so the next change starts from the user's decision again. The base
		// the edit was measured against is done with it.
		s.pending.Force = false
		s.editing, s.creating = false, false
		s.yamlErr, s.createErr = "", ""
		s.editBase, s.checkLive = nil, nil
		s.status = o.what
	}
}

// flushApplies takes the checks and writes the background made.
func (s *State) flushApplies() {
	for drained := false; !drained; {
		select {
		case o := <-s.applies:
			s.applyOutcomeOf(o)
		default:
			drained = true
		}
	}
}

// yamlTab shows the object's YAML, or the editor of it, with the buttons that
// take it from the cluster's text to the cluster again.
func (s *State) yamlTab(c *ui.Context) {
	t := c.Theme()
	if !s.editing {
		ui.Column(c).Grow(1).Children(func() {
			editor.View(c, &s.yaml).Grow(1).FillWidth()
			ui.Row(c).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, "Edit").Tooltip("Change the object's YAML").Clicked() {
					s.startEdit()
				}
				if ui.Button(c, "Copy").Tooltip("Copy the object's YAML").Clicked() && s.detail != nil {
					c.WriteClipboard(s.detail.YAML)
					s.status = "copied YAML of " + s.detail.Name
				}
				ui.Spacer(c)
				ui.Text(c, "editing writes with server-side apply").FontSize(10).TextColor(t.TextMuted)
			})
		})
		return
	}
	ui.Column(c).Grow(1).Children(func() {
		editor.View(c, &s.yamlEdit).Grow(1).FillWidth()
		if s.yamlErr != "" {
			ui.Text(c, s.yamlErr).FontSize(11).TextColor(t.Danger).Padding(0, 12, 4, 12).MaxWidth(560)
		}
		ui.Row(c).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.cancelEdit()
			}
			preview := ui.PrimaryButton(c, "Preview")
			if s.previewing {
				preview.Disabled(true)
			}
			if preview.Tooltip("Check the object with the cluster, then review the change").Clicked() {
				s.previewEdit()
			}
			ui.Spacer(c)
			if s.previewing {
				ui.Text(c, "checking with the cluster…").FontSize(10).TextColor(t.TextMuted)
			}
		})
	})
}

// conflictIn reports whether the cluster refused a write because another
// manager owns fields of the object: its words say so, as a 409 does.
func conflictIn(said string) bool {
	return strings.Contains(strings.ToLower(said), "conflict")
}

// takeOverFields runs the check again with force, after the user decided to take
// the fields another manager wrote over. The write itself keeps Force, so the
// confirmation that follows writes what the forced check showed.
func (s *State) takeOverFields() {
	if s.applyBusy {
		return
	}
	o := s.pending
	o.Force, o.DryRun = true, true
	s.pending.Force = true
	s.previewing, s.conflict = true, false
	// The check runs again: the conflict the page showed is not what the
	// forced check says, so it stays off the page until that one answers.
	s.diffErr, s.commit = "", false
	s.status = "taking the fields over"
	s.applyInBackground(o, s.pendingVerb)
}

// diffDialog shows the change the cluster checked, and the button that writes
// it: a check that failed leaves the button disabled and the cluster's words on
// the page.
func (s *State) diffDialog(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "Review the change").Bold()
	ui.Text(c, "Left: the object as the cluster holds it. Right: what will be written.").
		FontSize(11).TextColor(t.TextMuted)
	ui.Box(c).Width(920).Height(460).Children(func() {
		editor.DiffView(c, &s.diff).Fill()
	})
	if s.diffErr != "" {
		ui.Text(c, s.diffErr).FontSize(11).TextColor(t.Danger).MaxWidth(920)
	}
	// A conflict is somebody else's fields, not a mistake: the user decides
	// whether to take them over, and the window never does it on its own.
	if s.conflict && !s.pending.Force {
		ui.Text(c, "Another tool owns some of these fields (kubectl, helm or an operator wrote them). "+
			"Taking them over makes this change the owner: the values they wrote are replaced.").
			FontSize(11).TextColor(t.Warning).MaxWidth(920)
		if ui.Button(c, "Take the fields over").
			Tooltip("Check again with force-conflicts; the fields another manager wrote become this change's").
			Clicked() {
			s.takeOverFields()
		}
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, "Cancel").Clicked() {
			s.closeDiff()
		}
		write := ui.PrimaryButton(c, "Write")
		if s.pending.Force && s.commit && s.diffErr == "" {
			write.Tooltip("Write, taking the fields another manager owns over")
		}
		if !s.commit || s.diffErr != "" {
			write.Disabled(true)
		}
		if write.Clicked() {
			s.applyChecked()
		}
	})
}
