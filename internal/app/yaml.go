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
	object, err := s.editedObject()
	if err != nil {
		s.yamlErr = err.Error()
		return
	}
	s.applyInBackground(kube.ApplyOptions{
		Kind:      s.kind,
		Namespace: s.detailNamespace(),
		Object:    object,
		DryRun:    true,
	}, "check")
}

// editedObject parses the edit buffer into an object the cluster can take.
func (s *State) editedObject() (map[string]any, error) {
	if s.yamlEdit.Buffer == nil {
		return nil, fmt.Errorf("nothing is being edited")
	}
	var object map[string]any
	if err := yaml.Unmarshal([]byte(s.yamlEdit.Buffer.String()), &object); err != nil {
		return nil, fmt.Errorf("this is not YAML: %w", err)
	}
	if len(object) == 0 {
		return nil, fmt.Errorf("the object is empty")
	}
	if name, ok := object["metadata"].(map[string]any)["name"].(string); !ok || name == "" {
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

// applyInBackground checks or writes an object off the main thread.
func (s *State) applyInBackground(o kube.ApplyOptions, what string) {
	src, ok := s.src.(ApplySource)
	if !ok {
		s.yamlErr = "writing needs a live connection"
		return
	}
	who := o.Kind
	if s.detail != nil {
		who += " " + s.detail.Name
	}
	s.applyBusy = true
	gen := s.gen
	go func() {
		_, err := src.Apply(context.WithoutCancel(s.ctx), o)
		outcome := applyOutcome{gen: gen, dry: o.DryRun, what: what + "ed " + who}
		if err != nil {
			outcome.error = err.Error()
		}
		s.applies <- outcome
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// applyEdit writes the object the diff showed, after the user confirmed it.
func (s *State) applyEdit() {
	object, err := s.editedObject()
	if err != nil {
		s.diffErr = err.Error()
		return
	}
	s.applyInBackground(kube.ApplyOptions{
		Kind:      s.kind,
		Namespace: s.detailNamespace(),
		Object:    object,
	}, "apply")
}

// closeDiff drops the diff without writing.
func (s *State) closeDiff() {
	s.diffOpen, s.diffErr, s.applyBusy = false, "", false
}

// openDiff shows the two sides of the edit, with what the cluster said about
// it: a dry run that passed opens the diff to confirm, and one the cluster
// refused opens it with the refusal on it, to fix or drop.
func (s *State) openDiff(said string) {
	before, after := "", ""
	if s.detail != nil {
		before = s.detail.YAML
	}
	if s.yamlEdit.Buffer != nil {
		after = s.yamlEdit.Buffer.String()
	}
	s.diff = editor.DiffState{
		Old:    editor.NewBuffer(before),
		New:    editor.NewBuffer(after),
		Layout: editor.DiffSplit,
	}
	s.diffOld = before
	s.diffErr = said
	s.diffOpen, s.applyBusy = true, false
}

// applyOutcomeOf takes what a background check or write brought.
func (s *State) applyOutcomeOf(o applyOutcome) {
	if o.gen != s.gen {
		return
	}
	s.applyBusy = false
	switch {
	case o.dry:
		// The check passed or was refused: either way the user sees the change
		// and the cluster's words before anything is written.
		s.yamlErr = ""
		s.openDiff(o.error)
		s.pendingApply = o.error == ""
	case o.error != "":
		// The write was refused: the diff stays open with the refusal on it.
		s.diffErr = o.error
		if !s.diffOpen {
			s.openDiff(o.error)
		}
		s.pendingApply = false
	default:
		s.diffOpen, s.diffErr, s.pendingApply = false, "", false
		s.editing, s.yamlErr = false, ""
		s.status = "applied " + s.kind
		if s.detail != nil {
			s.status = "applied " + s.kind + " " + s.detail.Name
		}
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
			if s.applyBusy {
				preview.Disabled(true)
			}
			if preview.Tooltip("Check the object with the cluster, then review the change").Clicked() {
				s.previewEdit()
			}
			ui.Spacer(c)
			if s.applyBusy {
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
		apply := ui.PrimaryButton(c, "Apply")
		if !s.pendingApply || s.applyBusy || s.diffErr != "" {
			apply.Disabled(true)
		}
		if apply.Clicked() {
			s.applyEdit()
		}
	})
}
