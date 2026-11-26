package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// The command palette (docs/UI.md §6.1: Ctrl+K): one field that finds a place to
// go or a thing to do, over what the window already offers. It builds its
// commands from the state rather than keeping a list of its own, so every entry
// runs the same code a click or a shortcut runs.
//
// The field filters as it is typed, Enter runs the first match, and a match is
// clicked to run it. The list is bounded: a palette that scrolled would be a
// menu with a search box, and the point of it is that typing narrows instead.

// paletteMax is how many matches the palette lists.
const paletteMax = 12

// paletteCommand is one thing the palette can do: what it says, what it is, and
// what running it does.
type paletteCommand struct {
	title string
	hint  string
	run   func()
}

// openPalette opens the palette, empty, as Ctrl+K does.
func (s *State) openPalette() {
	if s.onboarding {
		return
	}
	s.paletteOpen = true
	s.paletteQuery = ""
	s.paletteIdx = 0
}

// closePalette drops the palette without running anything.
func (s *State) closePalette() {
	s.paletteOpen = false
	s.paletteQuery = ""
	s.paletteIdx = 0
}

// paletteMatches is what the palette lists: the commands whose title holds what
// is typed, in the order they were built.
func (s *State) paletteMatches() []paletteCommand {
	query := strings.ToLower(strings.TrimSpace(s.paletteQuery))
	out := make([]paletteCommand, 0, 16)
	for _, cmd := range s.paletteCommands() {
		if query != "" && !strings.Contains(strings.ToLower(cmd.title+" "+cmd.hint), query) {
			continue
		}
		out = append(out, cmd)
	}
	return out
}

// paletteCommands is everything the palette can run, built from the state: the
// kinds of the cluster, the contexts, the namespaces, and the actions of the tab
// shown.
func (s *State) paletteCommands() []paletteCommand {
	cmds := make([]paletteCommand, 0, len(s.kinds)+len(s.contexts)+len(s.nsOptions)+8)
	live := s.phase == phaseLive
	for _, kind := range sortKindsByName(s.kinds) {
		name := kind.Name
		cmds = append(cmds, paletteCommand{
			title: "Go to " + name,
			hint:  kind.Group,
			run:   func() { s.openView(name, s.nsValue) },
		})
	}
	if len(s.contexts) > 1 {
		for i, ctx := range s.contexts {
			name := ctx.Name
			if name == s.active {
				continue
			}
			at := i
			cmds = append(cmds, paletteCommand{
				title: "Switch to context " + name,
				hint:  ctx.Cluster,
				run:   func() { s.activate(at) },
			})
		}
	}
	if live && !s.clusterScoped() {
		for _, ns := range s.nsOptions {
			if ns == s.nsValue || ns == allNamespaces {
				continue
			}
			label := ns
			cmds = append(cmds, paletteCommand{
				title: "Namespace " + label,
				hint:  "of " + s.active,
				run:   func() { s.nsValue = label; s.status = "namespace: " + s.namespaceLabel() },
			})
		}
	}
	if live && len(s.shown) > 0 {
		row := s.shown[max(s.rowIdx, 0)]
		cmds = append(cmds, paletteCommand{
			title: "Show " + row.Name,
			hint:  "details of the row shown",
			run:   func() { s.openRow(max(s.rowIdx, 0)) },
		})
	}
	if live && s.kind == kube.KindPods && s.rowIdx >= 0 && s.rowIdx < len(s.shown) {
		cmds = append(cmds,
			paletteCommand{
				title: "Logs of " + s.shown[s.rowIdx].Name,
				hint:  "the chosen pod",
				run:   func() { s.openLogsSelected() },
			},
			paletteCommand{
				title: "Terminal in " + s.shown[s.rowIdx].Name,
				hint:  "the chosen pod",
				run:   func() { s.openTerminalSelected() },
			},
			paletteCommand{
				title: "Port forward " + s.shown[s.rowIdx].Name,
				hint:  "the chosen pod",
				run:   func() { s.openForwardSelected() },
			},
		)
	}
	if s.kind == kube.KindServices && s.rowIdx >= 0 && s.rowIdx < len(s.shown) {
		cmds = append(cmds, paletteCommand{
			title: "Port forward " + s.shown[s.rowIdx].Name,
			hint:  "the chosen service",
			run:   func() { s.openForwardSelected() },
		})
	}
	if live {
		cmds = append(cmds, paletteCommand{
			title: "Refresh the table",
			hint:  "re-read the rows",
			run:   func() { s.rowsDirty = true; s.refresh(); s.status = "refreshed " + s.kind },
		})
		if s.kind == kindHelm {
			cmds = append(cmds,
				paletteCommand{title: "Install a release…", hint: "from a chart repository", run: func() { s.openInstall() }},
				paletteCommand{title: "Chart repositories…", hint: "what helm knows", run: func() { s.openRepos() }},
			)
		} else {
			cmds = append(cmds, paletteCommand{
				title: "Create an object…",
				hint:  "from a template",
				run:   func() { s.openCreate() },
			})
		}
	}
	cmds = append(cmds,
		paletteCommand{title: "Settings…", hint: "Ctrl+,", run: func() { s.openSettings() }},
		paletteCommand{title: "Toggle the dock", hint: "Ctrl+J", run: func() { s.toggleDock() }},
		paletteCommand{title: "Close the tab", hint: "Ctrl+W", run: func() { s.closeView(s.tabIdx) }},
	)
	return cmds
}

// palettePage is the palette itself: the field, and the matches under it.
func (s *State) palettePage(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(4).Width(640).Children(func() {
		field := ui.SearchField(c, &s.paletteQuery).AutoFocus()
		// The keys are asked of the field, as a combo box asks them: the arrows
		// would otherwise move the caret of a single line of text.
		switch {
		case field.Shortcut(0, ui.KeyDown) || field.Shortcut(ui.Ctrl, ui.KeyN):
			s.movePalette(1)
		case field.Shortcut(0, ui.KeyUp) || field.Shortcut(ui.Ctrl, ui.KeyP):
			s.movePalette(-1)
		}
		matches := s.paletteMatches()
		if s.paletteIdx >= len(matches) {
			s.paletteIdx = len(matches) - 1
		}
		if s.paletteIdx < 0 {
			s.paletteIdx = 0
		}
		if field.Submitted() && len(matches) > 0 {
			s.runPalette(matches[s.paletteIdx])
			return
		}
		if len(matches) == 0 {
			ui.Text(c, fmt.Sprintf("Nothing matches %q", s.paletteQuery)).
				FontSize(12).TextColor(t.TextMuted).Padding(6, 8)
			return
		}
		shown := matches
		if len(shown) > paletteMax {
			shown = shown[:paletteMax]
		}
		// A list, so a click on a row is a click on the row rather than on the
		// text inside it, and the choice follows the row as the filter narrows.
		s.paletteList.Selected = &s.paletteIdx
		s.paletteList.Key = func(row int) any {
			if row < 0 || row >= len(shown) {
				return nil
			}
			return shown[row].title
		}
		ui.List(c, &s.paletteList, len(shown), func(i int) {
			cmd := shown[i]
			chosen := i == s.paletteIdx
			// The list paints the row chosen, as the tables do; a background of
			// its own would sit over the white its selection writes with.
			row := ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(5, 8).Children(func() {
				title := ui.Text(c, cmd.title).FontSize(13).SingleLine()
				if chosen {
					title.Bold()
				}
				if cmd.hint != "" {
					ui.Spacer(c)
					hint := ui.Text(c, cmd.hint).FontSize(11).SingleLine()
					if !chosen {
						// On the row the list paints, the hint keeps the color
						// its selection writes with rather than a muted one.
						hint.TextColor(t.TextMuted)
					}
				}
			})
			if row.RowClicked() {
				s.runPalette(cmd)
			}
		})
		if len(matches) > paletteMax {
			ui.Text(c, fmt.Sprintf("and %d more: type to narrow", len(matches)-paletteMax)).
				FontSize(11).TextColor(t.TextMuted).Padding(4, 8)
		}
	})
}

// runPalette runs one command of the palette and closes it: the palette is a way
// somewhere, not a place.
func (s *State) runPalette(cmd paletteCommand) {
	s.closePalette()
	if cmd.run != nil {
		cmd.run()
	}
}

// movePalette moves the match Enter would run, within the matches shown.
func (s *State) movePalette(delta int) {
	n := len(s.paletteMatches())
	if n == 0 {
		return
	}
	next := (s.paletteIdx + delta + n) % n
	if next > paletteMax-1 {
		next = paletteMax - 1
	}
	s.paletteIdx = next
}

// sortKindsByName puts the kinds of the catalog in the order a palette reads
// them, alphabetically rather than by group.
func sortKindsByName(kinds []kube.Kind) []kube.Kind {
	out := append([]kube.Kind(nil), kinds...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
