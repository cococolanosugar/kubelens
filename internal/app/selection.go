package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// The rows chosen past the one the table makes current (docs/UI.md §4.2). The
// table itself keeps the choice, by row key, so it follows its objects as rows
// come and go; this file is what the window does with several of them at once:
// the bar over the table, the batch delete and the batch cordon.
//
// A plain click chooses one row and empties the rest, as every table does; a
// Ctrl-click adds a row or takes it out, a Shift-click takes the range from the
// row chosen last, and Ctrl+A chooses the rows the filter shows. The bar only
// appears while more than one row is chosen, so the table keeps its quiet shape
// while a person scans it.

// listBatch is how many of the chosen objects a confirmation names before it
// says how many are left: enough to recognize the choice, not a page of text.
const listBatch = 20

// batchProgress is what a run of changes over the chosen rows brings the main
// thread: which object it reached, how many are done, and what the cluster said
// about it.
type batchProgress struct {
	gen       int
	verb      string
	done      int
	total     int
	namespace string
	name      string
	err       error
	finished  bool
}

// chosenRows returns the rows the choice holds, in the order the table shows
// them: what a batch acts on.
func (s *State) chosenRows() []model.Row {
	if s.sel.Len() == 0 {
		return nil
	}
	out := make([]model.Row, 0, s.sel.Len())
	for _, row := range s.shown {
		if s.sel.Has(row.ID()) {
			out = append(out, row)
		}
	}
	return out
}

// rowChosen reports whether the row at i is one of the chosen ones.
func (s *State) rowChosen(row int) bool {
	return row >= 0 && row < len(s.shown) && s.sel.Has(s.shown[row].ID())
}

// pruneSelection drops the keys of rows no longer shown: an object deleted, or
// filtered out, cannot be acted on.
func (s *State) pruneSelection() {
	if s.sel.Len() == 0 {
		return
	}
	present := make(map[string]struct{}, s.sel.Len())
	for _, row := range s.shown {
		if s.sel.Has(row.ID()) {
			present[row.ID()] = struct{}{}
		}
	}
	for id := range s.sel.All() {
		if _, ok := present[id]; !ok {
			s.sel.Remove(id)
		}
	}
}

// clearChosen empties the choice, leaving the row the table made current.
func (s *State) clearChosen() {
	s.sel.Clear()
	s.status = "cleared the choice"
}

// selectionActions is what the filter bar shows while several rows are chosen:
// how many, and what can be done with all of them at once. It sits in the filter
// bar rather than in a bar of its own, because a row inserted above the table
// would take the keyboard from it, and Enter would stop opening the row shown.
func (s *State) selectionActions(c *ui.Context) {
	t := c.Theme()
	n := s.sel.Len()
	ui.Text(c, fmt.Sprintf("%d chosen", n)).FontSize(11).Bold().TextColor(t.Text)
	// An application is a group of objects. Deleting the row would ask the
	// API for a kind that does not exist.
	if s.kind != kindHelm && s.kind != kindApplications && s.kind != kube.KindEvents {
		if ui.Button(c, "Delete…").Tooltip("Delete every chosen object, one by one").Clicked() {
			s.askDeleteChosen()
		}
	}
	if kube.CanCordon(s.kind) {
		label, tip := "Cordon…", "Keep new pods off every chosen node"
		if s.chosenAllCordoned() {
			label, tip = "Uncordon…", "Let pods be scheduled onto every chosen node again"
		}
		if ui.Button(c, label).Tooltip(tip).Clicked() {
			s.askCordonChosen()
		}
	}
	if ui.Button(c, "Copy names").Tooltip("Copy the chosen names, one per line").Clicked() {
		s.copyChosenNames(c)
	}
	if ui.Button(c, "Clear").Tooltip("Choose nothing (Escape)").Clicked() {
		s.clearChosen()
	}
}

// chosenAllCordoned reports whether every chosen node already takes no new pods,
// which turns the batch into an uncordon.
func (s *State) chosenAllCordoned() bool {
	rows := s.chosenRows()
	if len(rows) == 0 {
		return false
	}
	for _, row := range rows {
		if !nodeIsCordoned(row.Status) {
			return false
		}
	}
	return true
}

// copyChosenNames writes the chosen names to the clipboard, one per line, as
// copyChosenNames does with a namespace when one is worth naming.
func (s *State) copyChosenNames(c *ui.Context) {
	rows := s.chosenRows()
	if len(rows) == 0 {
		return
	}
	lines := make([]string, len(rows))
	for i, row := range rows {
		if row.Namespace == "" {
			lines[i] = row.Name
			continue
		}
		lines[i] = row.Namespace + "/" + row.Name
	}
	c.WriteClipboard(strings.Join(lines, "\n"))
	s.status = fmt.Sprintf("copied %d names", len(lines))
}

// askDeleteChosen asks before deleting every chosen object: the dialog names
// them and wants the word typed, as one delete wants the object's name.
func (s *State) askDeleteChosen() {
	if s.kind == kindApplications {
		s.status = "an application is a group of objects, not one to delete"
		return
	}
	rows := s.chosenRows()
	if len(rows) == 0 {
		return
	}
	if _, ok := s.src.(ActionSource); !ok {
		s.status = "changing the cluster needs a live connection"
		return
	}
	s.batchRows = rows
	s.batchErrList = nil
	s.batchDone, s.batchTotal = 0, len(rows)
	s.batchName, s.batchRunning, s.batchFinished = "", false, false
	s.typed, s.actionErr = "", ""
	s.confirm, s.modalOpen = confirmDeleteMany, true
}

// askCordonChosen asks before keeping pods off every chosen node, or letting
// them on again.
func (s *State) askCordonChosen() {
	rows := s.chosenRows()
	if len(rows) == 0 {
		return
	}
	if _, ok := s.src.(ActionSource); !ok {
		s.status = "changing the cluster needs a live connection"
		return
	}
	s.batchRows = rows
	s.batchErrList = nil
	s.batchDone, s.batchTotal = 0, len(rows)
	s.batchName, s.batchRunning, s.batchFinished = "", false, false
	s.target.Unschedulable = !s.chosenAllCordoned()
	s.actionErr = ""
	s.confirm, s.modalOpen = confirmCordonMany, true
}

// runBatchDelete deletes the objects the dialog named, once the word is typed.
func (s *State) runBatchDelete() {
	if strings.TrimSpace(s.typed) != "delete" {
		s.actionErr = `type "delete" to confirm the delete`
		return
	}
	s.runBatch("deleted", func(ctx context.Context, src ActionSource, t actionTarget) error {
		return src.Delete(ctx, t.Plural, t.Namespace, t.Name)
	})
}

// runBatchCordon cordons or uncordons the chosen nodes.
func (s *State) runBatchCordon() {
	verb := "cordoned"
	if !s.target.Unschedulable {
		verb = "uncordoned"
	}
	unschedulable := s.target.Unschedulable
	s.runBatch(verb, func(ctx context.Context, src ActionSource, t actionTarget) error {
		return src.Cordon(ctx, t.Name, unschedulable)
	})
}

// runBatch runs one change over every object chosen, one at a time, on a
// goroutine: one after another rather than at once, so the cluster is not asked
// for fifty deletes in one breath and the bar can say which object it reached.
// Each answer comes back through batches, and the main thread writes only there.
func (s *State) runBatch(verb string, one func(context.Context, ActionSource, actionTarget) error) {
	src, ok := s.src.(ActionSource)
	if !ok {
		s.actionErr = "changing the cluster needs a live connection"
		return
	}
	targets := make([]actionTarget, len(s.batchRows))
	for i, row := range s.batchRows {
		targets[i] = actionTarget{Plural: s.kind, Namespace: row.Namespace, Name: row.Name}
	}
	gen, ctx := s.gen, s.ctx
	s.actionErr = ""
	s.batchRunning, s.batchFinished = true, false
	s.batchDone, s.batchTotal = 0, len(targets)
	go func() {
		for i, t := range targets {
			err := one(ctx, src, t)
			select {
			case s.batches <- batchProgress{
				gen:       gen,
				verb:      verb,
				done:      i + 1,
				total:     len(targets),
				namespace: t.Namespace,
				name:      t.Name,
				err:       err,
				finished:  i == len(targets)-1,
			}:
			case <-ctx.Done():
				return
			}
			if wake := s.wake; wake != nil {
				wake()
			}
		}
	}()
}

// applyBatch takes what the run over the chosen rows brought: how far it got,
// and what the cluster said about the object it reached.
func (s *State) applyBatch(p batchProgress) {
	if p.gen != s.gen {
		return
	}
	s.batchDone, s.batchTotal, s.batchName = p.done, p.total, p.name
	if p.err != nil {
		where := p.name
		if p.namespace != "" {
			where = p.namespace + "/" + p.name
		}
		line := where + ": " + p.err.Error()
		s.batchErrList = append(s.batchErrList, line)
		// The log keeps the cluster's own words for a change it refused.
		crashlog.Errorf("%s %s: %v", p.verb, where, p.err)
	}
	if !p.finished {
		return
	}
	s.batchRunning, s.batchFinished = false, true
	// A run the dialog no longer shows says what it did in the status line: a
	// person who closed the dialog went on watching the table, and the table
	// does not list the objects the cluster refused.
	open := s.confirm == confirmDeleteMany || s.confirm == confirmCordonMany
	switch {
	case len(s.batchErrList) == 0:
		s.status = fmt.Sprintf("%s %d %s", p.verb, p.done, strings.ToLower(s.kind))
		s.closeDialog()
	case !open:
		s.status = fmt.Sprintf("%s %d of %d %s, %d failed: %s",
			p.verb, p.done-len(s.batchErrList), p.total, strings.ToLower(s.kind),
			len(s.batchErrList), s.batchErrList[0])
	default:
		// The dialog stays open with what failed: closing it would leave the
		// person to guess which of the objects they asked about are gone.
	}
}

// flushBatch takes the answers of the run over the chosen rows.
func (s *State) flushBatch() {
	for drained := false; !drained; {
		select {
		case p := <-s.batches:
			s.applyBatch(p)
		default:
			drained = true
		}
	}
}

// batchNameOf names an object of the batch as a list of them writes it.
func batchNameOf(row model.Row) string {
	if row.Namespace == "" {
		return row.Name
	}
	return row.Namespace + "/" + row.Name
}

// chosenMenu is the menu of a row that is one of several chosen: it acts on
// every one of them rather than on the row clicked.
func (s *State) chosenMenu(m *ui.Menu, row int) {
	n := s.sel.Len()
	live := s.phase == phaseLive
	s.menuItem(m, fmt.Sprintf("Delete the %d chosen…", n), !live, 0, 0, func(c *ui.Context) {
		s.askDeleteChosen()
	})
	if kube.CanCordon(s.kind) {
		label := fmt.Sprintf("Cordon the %d chosen…", n)
		if s.chosenAllCordoned() {
			label = fmt.Sprintf("Uncordon the %d chosen…", n)
		}
		s.menuItem(m, label, !live, 0, 0, func(c *ui.Context) { s.askCordonChosen() })
	}
	s.menuItem(m, "Copy their names", false, 0, 0, func(c *ui.Context) { s.copyChosenNames(c) })
	m.Separator()
	s.menuItem(m, fmt.Sprintf("Clear the choice (%d)", n), false, 0, ui.KeyEscape, func(c *ui.Context) {
		s.clearChosen()
	})
	// The row clicked is one of them: opening it is still what a double click
	// does, so the menu offers it too.
	m.Separator()
	s.menuItem(m, "Open", !live, 0, ui.KeyEnter, func(c *ui.Context) { s.openRow(row) })
}

// ── The dialogs of a batch ───────────────────────────────────────────────

// batchWhere names where the chosen objects sit: one namespace, several, or the
// cluster itself.
func batchWhere(rows []model.Row) string {
	seen := make(map[string]struct{}, 2)
	namespaces := make([]string, 0, 2)
	for _, row := range rows {
		if row.Namespace == "" {
			continue
		}
		if _, ok := seen[row.Namespace]; ok {
			continue
		}
		seen[row.Namespace] = struct{}{}
		namespaces = append(namespaces, row.Namespace)
	}
	if len(namespaces) == 0 {
		return "cluster scope"
	}
	sort.Strings(namespaces)
	if len(namespaces) == 1 {
		return "namespace " + namespaces[0]
	}
	if len(namespaces) > 3 {
		return fmt.Sprintf("namespaces %s and %d more", strings.Join(namespaces[:3], ", "), len(namespaces)-3)
	}
	return "namespaces " + strings.Join(namespaces, ", ")
}

// batchObjects lists the chosen objects, the first listBatch of them, and says
// how many are left: enough to recognize the choice, not a page of text.
func (s *State) batchObjects(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(1).Children(func() {
		for i, row := range s.batchRows {
			if i >= listBatch {
				break
			}
			ui.Text(c, "• "+batchNameOf(row)).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
	})
	if len(s.batchRows) > listBatch {
		ui.Text(c, fmt.Sprintf("and %d more", len(s.batchRows)-listBatch)).
			FontSize(11).TextColor(t.TextMuted)
	}
}

// batchProgressLine says how far the run over the chosen rows got.
func (s *State) batchProgressLine(c *ui.Context) {
	t := c.Theme()
	line := fmt.Sprintf("%d of %d done", s.batchDone, s.batchTotal)
	if s.batchRunning && s.batchName != "" {
		line += ": " + s.batchName
	}
	ui.Text(c, line).FontSize(12).TextColor(t.TextMuted)
}

// batchFailures lists what the cluster refused, once the run is done.
func (s *State) batchFailures(c *ui.Context) {
	t := c.Theme()
	if len(s.batchErrList) == 0 {
		ui.Text(c, "Every object went.").FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Text(c, fmt.Sprintf("%d of %d failed:", len(s.batchErrList), s.batchTotal)).
		FontSize(12).TextColor(t.Danger)
	ui.Column(c).Gap(1).Children(func() {
		for _, line := range s.batchErrList {
			ui.Text(c, line).FontSize(11).TextColor(t.Danger).MaxWidth(520)
		}
	})
}

// deleteManyDialog asks before deleting every chosen object: it names them,
// wants the word typed, and once the run starts it says how far it got.
func (s *State) deleteManyDialog(c *ui.Context) {
	t := c.Theme()
	n := len(s.batchRows)
	ui.Text(c, fmt.Sprintf("Delete %d %s?", n, strings.ToLower(s.kind))).Bold().MaxWidth(520)
	ui.Text(c, batchWhere(s.batchRows)).FontSize(11).TextColor(t.TextMuted)
	ui.Text(c, "This cannot be undone. Whatever these objects own goes with them.").
		FontSize(12).TextColor(t.TextMuted).MaxWidth(520)
	s.batchObjects(c)
	switch {
	case s.batchRunning:
		s.batchProgressLine(c)
	case s.batchFinished:
		s.batchFailures(c)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Close").Clicked() {
				s.closeDialog()
			}
		})
	default:
		ui.TextInput(c, &s.typed).AutoFocus().Label(`Type "delete" to confirm`).
			Placeholder("delete").Width(240)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			confirm := ui.PrimaryButton(c, fmt.Sprintf("Delete %d", n))
			if strings.TrimSpace(s.typed) != "delete" {
				confirm.Disabled(true)
			}
			if confirm.Clicked() {
				s.runBatchDelete()
			}
		})
	}
}

// cordonManyDialog asks before keeping pods off every chosen node, or letting
// them on again. It is reversible, so it asks once rather than for a word.
func (s *State) cordonManyDialog(c *ui.Context) {
	t := c.Theme()
	verb, effect := "Cordon", "New pods will not be scheduled onto them."
	if !s.target.Unschedulable {
		verb, effect = "Uncordon", "Pods may be scheduled onto them again."
	}
	n := len(s.batchRows)
	ui.Text(c, fmt.Sprintf("%s %d nodes?", verb, n)).Bold().MaxWidth(520)
	ui.Text(c, effect+" The pods already on them stay where they are, and this is reversible.").
		FontSize(12).TextColor(t.TextMuted).MaxWidth(520)
	s.batchObjects(c)
	switch {
	case s.batchRunning:
		s.batchProgressLine(c)
	case s.batchFinished:
		s.batchFailures(c)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Close").Clicked() {
				s.closeDialog()
			}
		})
	default:
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				s.closeDialog()
			}
			if ui.PrimaryButton(c, verb).Clicked() {
				s.runBatchCordon()
			}
		})
	}
}
