package app

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"sigs.k8s.io/yaml"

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
}

// cancelEdit drops the edit and shows the object as the cluster holds it.
func (s *State) cancelEdit() {
	s.editing, s.yamlErr = false, ""
}

// previewEdit validates the edited object with a dry run: the cluster checks it
// as it would write it, and the diff the user is about to confirm shows both
// sides, with what the cluster refused on it.
func (s *State) previewEdit() {
	resource, ok := kube.KindResource(s.kind)
	if !ok {
		s.yamlErr = "the window cannot write " + s.kind
		return
	}
	object, err := objectFrom(s.yamlEdit.Buffer, "")
	if err != nil {
		s.yamlErr = err.Error()
		return
	}
	before := ""
	if s.detail != nil {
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

// applyInBackground checks or writes an object off the main thread.
func (s *State) applyInBackground(o kube.ApplyOptions, verb string) {
	src, ok := s.src.(ApplySource)
	if !ok {
		s.yamlErr = "writing needs a live connection"
		s.previewing = false
		return
	}
	gen := s.gen
	go func() {
		_, err := src.Apply(context.WithoutCancel(s.ctx), o)
		outcome := applyOutcome{gen: gen, dry: o.DryRun, what: pastTense(verb) + " " + s.pendingWho}
		if err != nil {
			outcome.error = err.Error()
		}
		s.applies <- outcome
		if wake := s.wake; wake != nil {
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
	switch {
	case o.dry:
		// The check passed or was refused: either way the user sees the change
		// and the cluster's words before anything is written.
		s.yamlErr, s.createErr = "", ""
		s.openDiff(o.error)
	case o.error != "":
		// The write was refused: the diff stays open with the refusal on it.
		s.applyBusy = false
		s.diffErr, s.commit = o.error, false
		if !s.diffOpen {
			s.openDiff(o.error)
		}
	default:
		s.diffOpen, s.diffErr, s.commit, s.applyBusy = false, "", false, false
		s.editing, s.creating = false, false
		s.yamlErr, s.createErr = "", ""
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
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, "Cancel").Clicked() {
			s.closeDiff()
		}
		write := ui.PrimaryButton(c, "Write")
		if !s.commit || s.diffErr != "" {
			write.Disabled(true)
		}
		if write.Clicked() {
			s.applyChecked()
		}
	})
}
