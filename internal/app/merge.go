package app

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"

	"github.com/xushc/kubelens/internal/kube"
)

// FreshSource is a Source that answers an object as the cluster holds it now.
// The edit flow takes the connection as one: a check and the write it leads to
// ask first, so a change that arrived meanwhile is merged rather than written
// over.
type FreshSource interface {
	Object(ctx context.Context, resource schema.GroupVersionResource, namespace, name string) (map[string]any, error)
}

// freshSource is the source as a FreshSource, or nil when it cannot answer.
func freshSource(src Source) FreshSource {
	fresh, _ := src.(FreshSource)
	return fresh
}

// objectName is the name an object carries, from the YAML the editor holds.
func objectName(object map[string]any) string {
	meta, _ := object["metadata"].(map[string]any)
	name, _ := meta["name"].(string)
	return name
}

// objectOfYAML reads the object an edit begins from, or nil when the text is
// not an object this window can merge.
func objectOfYAML(text string) map[string]any {
	var object map[string]any
	if err := yaml.Unmarshal([]byte(text), &object); err != nil || len(object) == 0 {
		return nil
	}
	return object
}

// yamlOfObject writes an object back as the editor shows it.
func yamlOfObject(object map[string]any) (string, error) {
	text, err := yaml.Marshal(object)
	if err != nil {
		return "", fmt.Errorf("the merged object cannot be written as YAML: %w", err)
	}
	return string(text), nil
}

// ── The change that arrived ──────────────────────────────────────────────

// openChanged shows what the cluster wrote while the edit was open: the fields
// it changed, and the two ways on — merge it, or leave the edit alone.
func (s *State) openChanged(live map[string]any) {
	s.changedLive = live
	s.changedFields = kube.ChangedFields(s.kind, s.editBase, live)
	s.changedOpen = true
	s.mergeErr = ""
	s.diffOpen, s.previewing, s.applyBusy, s.commit = false, false, false, false
	s.conflict = false
	s.status = "the cluster changed this object while it was being edited"
}

// cancelChanged leaves the edit as it was: nothing was written, and the edit
// can be checked again (which asks about the change again).
func (s *State) cancelChanged() {
	s.changedOpen, s.changedLive, s.changedFields = false, nil, nil
	s.mergeErr = ""
	s.status = "the edit was left as it was"
}

// changedDialog asks what to do about the object that changed.
func (s *State) changedDialog(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "The cluster changed this object while you were editing it").Bold().MaxWidth(880)
	if s.detail != nil {
		ui.Text(c, s.detail.Kind+" "+s.detail.Name).FontSize(11).TextColor(t.TextMuted)
	}
	ui.Text(c, "Re-fetching the cluster's version merges the two changes: what you changed stays, "+
		"and what the cluster changed since you opened the editor stays too. Nothing is written until "+
		"you check the merged object and confirm it.").
		FontSize(12).TextColor(t.TextMuted).MaxWidth(880)
	if len(s.changedFields) > 0 {
		ui.Text(c, "What the cluster changed:").FontSize(11).Bold().Padding(6, 0, 2, 0)
		shown := s.changedFields
		if len(shown) > 12 {
			shown = shown[:12]
		}
		ui.Scroll(c).MaxHeight(160).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, field := range shown {
					ui.Text(c, "· "+field).FontSize(11).TextColor(t.TextMuted)
				}
				if rest := len(s.changedFields) - len(shown); rest > 0 {
					ui.Text(c, fmt.Sprintf("· and %d more", rest)).FontSize(11).TextColor(t.TextMuted)
				}
			})
		})
	}
	if s.mergeErr != "" {
		ui.Text(c, s.mergeErr).FontSize(11).TextColor(t.Danger).MaxWidth(880)
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, "Cancel").Clicked() {
			s.cancelChanged()
		}
		if ui.PrimaryButton(c, "Re-fetch and merge").
			Tooltip("Merge the cluster's change with this edit, then check the merged object with the cluster").
			Clicked() {
			s.reFetchAndMerge()
		}
	})
}

// reFetchAndMerge merges the cluster's version with the edit. Fields both sides
// changed differently are asked about first; nothing is written here.
func (s *State) reFetchAndMerge() {
	if s.changedLive == nil || s.editBase == nil {
		s.cancelChanged()
		return
	}
	ours, err := objectFrom(s.yamlEdit.Buffer, "")
	if err != nil {
		s.mergeErr = err.Error()
		return
	}
	merged, conflicts, err := kube.MergeThreeWay(s.kind, s.editBase, ours, s.changedLive)
	if err != nil {
		s.mergeErr = err.Error()
		return
	}
	s.mergeErr = ""
	if len(conflicts) > 0 {
		s.mergeConflicts = conflicts
		s.mergeChoice = map[string]string{}
		s.mergeOpen, s.changedOpen = true, false
		return
	}
	s.useMerged(merged)
}

// ── The fields both sides changed ────────────────────────────────────────

// chooseConflict records which side of one conflict the person keeps.
func (s *State) chooseConflict(path, choice string) {
	if s.mergeChoice == nil {
		s.mergeChoice = map[string]string{}
	}
	s.mergeChoice[path] = choice
}

// decided is how many conflicts have an answer.
func (s *State) decided() int {
	count := 0
	for _, conflict := range s.mergeConflicts {
		if s.mergeChoice[conflict.Path] != "" {
			count++
		}
	}
	return count
}

// finishMerge merges again with the answers, and checks the merged object.
func (s *State) finishMerge() {
	if s.decided() < len(s.mergeConflicts) {
		return
	}
	ours, err := objectFrom(s.yamlEdit.Buffer, "")
	if err != nil {
		s.mergeErr = err.Error()
		return
	}
	choices := map[string]string{}
	for path, choice := range s.mergeChoice {
		choices[path] = choice
	}
	merged, remaining, err := kube.ResolveThreeWay(s.kind, s.editBase, ours, s.changedLive, choices)
	if err != nil {
		s.mergeErr = err.Error()
		return
	}
	if len(remaining) > 0 {
		s.mergeConflicts, s.mergeErr = remaining, ""
		s.mergeChoice = map[string]string{}
		return
	}
	s.mergeErr = ""
	s.useMerged(merged)
}

// cancelMerge drops the merge and keeps the edit as it was.
func (s *State) cancelMerge() {
	s.mergeOpen, s.mergeConflicts, s.mergeChoice, s.mergeErr = false, nil, nil, ""
	s.changedLive, s.changedFields = nil, nil
	s.status = "the edit was left as it was"
}

// useMerged puts the merged object in the editor and checks it with the
// cluster: what is checked is the merged object, not the edit it came from.
func (s *State) useMerged(merged map[string]any) {
	text, err := yamlOfObject(merged)
	if err != nil {
		s.mergeErr = err.Error()
		return
	}
	s.yamlEdit.Buffer.Reset(text)
	// The merged object is built on the cluster's version, so that version is
	// what the next change is measured against.
	s.editBase = s.changedLive
	s.checkLive = nil
	s.changedOpen, s.mergeOpen = false, false
	s.changedLive, s.changedFields = nil, nil
	s.mergeConflicts, s.mergeChoice = nil, nil
	s.status = "merged the cluster's change into this edit; checking it"
	s.previewEdit()
}

// mergeDialog asks which value to keep for each field both sides changed.
func (s *State) mergeDialog(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "Both sides changed these fields").Bold().MaxWidth(880)
	ui.Text(c, fmt.Sprintf("%d of %d decided. Pick one value for each; nothing is written until "+
		"the merged object is checked and you confirm it.", s.decided(), len(s.mergeConflicts))).
		FontSize(11).TextColor(t.TextMuted).MaxWidth(880)
	ui.Scroll(c).MaxHeight(360).Children(func() {
		ui.Column(c).Gap(10).Width(880).Children(func() {
			for _, conflict := range s.mergeConflicts {
				choice := s.mergeChoice[conflict.Path]
				ui.Text(c, conflict.Path).FontSize(11).Bold().SingleLine().MaxWidth(860)
				ui.Text(c, "yours: "+mergeValueText(conflict.Ours)).FontSize(11).TextColor(t.TextMuted).MaxWidth(860)
				ui.Text(c, "cluster: "+mergeValueText(conflict.Theirs)).FontSize(11).TextColor(t.TextMuted).MaxWidth(860)
				ui.Row(c).Gap(8).Children(func() {
					mine := "Keep mine"
					if choice == "mine" {
						mine = "✓ Keep mine"
					}
					if ui.Button(c, mine).Clicked() {
						s.chooseConflict(conflict.Path, "mine")
					}
					theirs := "Take the cluster's"
					if choice == "theirs" {
						theirs = "✓ Take the cluster's"
					}
					if ui.Button(c, theirs).Clicked() {
						s.chooseConflict(conflict.Path, "theirs")
					}
				})
			}
		})
	})
	if s.mergeErr != "" {
		ui.Text(c, s.mergeErr).FontSize(11).TextColor(t.Danger).MaxWidth(880)
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, "Cancel").Clicked() {
			s.cancelMerge()
		}
		merge := ui.PrimaryButton(c, "Merge and check")
		if s.decided() < len(s.mergeConflicts) {
			merge.Disabled(true)
		}
		if merge.Clicked() {
			s.finishMerge()
		}
	})
}

// mergeValueText writes a conflict's value for the page: JSON, short enough to
// read in one line.
func mergeValueText(value any) string {
	if value == nil {
		return "(removed)"
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	text := string(data)
	if len(text) > 160 {
		text = text[:157] + "…"
	}
	return text
}
