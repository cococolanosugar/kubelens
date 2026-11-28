package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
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

// recentCommandsMax is how many commands the palette remembers: enough for the
// places a day goes, short enough that the file stays small and the list stays
// an opening.
const recentCommandsMax = 12

// paletteCommand is one thing the palette can do: what it says, what it is, and
// what running it does. The id is what the window remembers as used, so it stays
// the same across runs even when the title names the object it acts on.
type paletteCommand struct {
	id    string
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

// paletteMatches is what the palette lists: the commands that answer what is
// typed, best answer first. An empty field opens on what the window was last
// used for, since a palette that opens on "Go to CronJobs" is a menu.
func (s *State) paletteMatches() []paletteCommand {
	query := strings.TrimSpace(s.paletteQuery)
	rank := s.recentRank()
	type scored struct {
		cmd    paletteCommand
		score  int
		recent int
	}
	matches := make([]scored, 0, 16)
	for _, cmd := range s.paletteCommands() {
		score, ok := paletteScore(query, cmd.title, cmd.hint)
		if !ok {
			continue
		}
		at, used := rank[cmd.id]
		if !used {
			at = len(rank) + 1
		}
		matches = append(matches, scored{cmd: cmd, score: score, recent: at})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].recent < matches[j].recent
	})
	out := make([]paletteCommand, len(matches))
	for i, m := range matches {
		out[i] = m.cmd
	}
	return out
}

// paletteScore rates how well a command answers what is typed: the characters of
// the query in order anywhere in what the command says, with a run of them and a
// word start worth more than a scattered hit, so "kl" finds "Kubeconfigs" before
// "Toggle the dock". The hint answers as a plain substring, at a lower weight,
// for a command whose title does not carry what the person called it.
func paletteScore(query, title, hint string) (int, bool) {
	if query == "" {
		return 0, true
	}
	lowerQuery := strings.ToLower(query)
	want := []rune(lowerQuery)
	have := []rune(strings.ToLower(title))
	score, from, prev := 0, 0, -2
	for _, r := range want {
		found := -1
		for i := from; i < len(have); i++ {
			if have[i] == r {
				found = i
				break
			}
		}
		if found < 0 {
			if hint != "" && strings.Contains(strings.ToLower(hint), lowerQuery) {
				return 1, true
			}
			return 0, false
		}
		score += 2
		if found == prev+1 {
			score += 4
		}
		if found == 0 || !paletteWordChar(have[found-1]) {
			score += 3
		}
		from, prev = found+1, found
	}
	if strings.HasPrefix(strings.ToLower(title), lowerQuery) {
		score += 6
	}
	return score, true
}

// paletteWordChar reports whether r is part of a word, so the char before a
// match says whether it starts one.
func paletteWordChar(r rune) bool {
	return r == '_' || r == '-' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127
}

// recentRank is the commands the window was used for lately, best first.
func (s *State) recentRank() map[string]int {
	rank := make(map[string]int, len(s.recentCommands))
	for i, id := range s.recentCommands {
		if _, seen := rank[id]; !seen {
			rank[id] = i
		}
	}
	return rank
}

// notePaletteUse remembers a command that was run, newest first.
func (s *State) notePaletteUse(id string) {
	if id == "" {
		return
	}
	out := make([]string, 0, recentCommandsMax)
	out = append(out, id)
	for _, other := range s.recentCommands {
		if other == id || len(out) >= recentCommandsMax {
			continue
		}
		out = append(out, other)
	}
	s.recentCommands = out
	s.persist()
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
			id:    "kind:" + name,
			title: "Go to " + name,
			hint:  kind.Group, run: func() { s.openView(name, s.nsValue) },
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
				id:    "ctx:" + name,
				title: "Switch to context " + name,
				hint:  ctx.Cluster,
				run:   func() { s.requestSwitchContext(at) },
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
				id:    "ns:" + label,
				title: "Namespace " + label,
				hint:  "of " + s.active,
				run:   func() { s.nsValue = label; s.status = "namespace: " + s.namespaceLabel() },
			})
		}
	}
	if live && len(s.shown) > 0 {
		row := s.shown[max(s.rowIdx, 0)]
		cmds = append(cmds, paletteCommand{
			id:    "row:" + row.Namespace + "/" + row.Name,
			title: "Show " + row.Name,
			hint:  "details of the row shown",
			run:   func() { s.openRow(max(s.rowIdx, 0)) },
		})
	}
	if live && s.kind == kube.KindPods && s.rowIdx >= 0 && s.rowIdx < len(s.shown) {
		cmds = append(cmds,
			paletteCommand{
				id:    "logs:" + s.shown[s.rowIdx].Namespace + "/" + s.shown[s.rowIdx].Name,
				title: "Logs of " + s.shown[s.rowIdx].Name,
				hint:  "the chosen pod",
				run:   func() { s.openLogsSelected() },
			},
			paletteCommand{
				id:    "terminal:" + s.shown[s.rowIdx].Namespace + "/" + s.shown[s.rowIdx].Name,
				title: "Terminal in " + s.shown[s.rowIdx].Name,
				hint:  "the chosen pod",
				run:   func() { s.openTerminalSelected() },
			},
			paletteCommand{
				id:    "forward:pod:" + s.shown[s.rowIdx].Namespace + "/" + s.shown[s.rowIdx].Name,
				title: "Port forward " + s.shown[s.rowIdx].Name,
				hint:  "the chosen pod",
				run:   func() { s.openForwardSelected() },
			},
		)
	}
	if s.kind == kube.KindServices && s.rowIdx >= 0 && s.rowIdx < len(s.shown) {
		cmds = append(cmds, paletteCommand{
			id:    "forward:svc:" + s.shown[s.rowIdx].Namespace + "/" + s.shown[s.rowIdx].Name,
			title: "Port forward " + s.shown[s.rowIdx].Name,
			hint:  "the chosen service",
			run:   func() { s.openForwardSelected() },
		})
	}
	if live {
		cmds = append(cmds,
			paletteCommand{
				id:    "action:refresh",
				title: "Refresh the table",
				hint:  "re-read the rows",
				run:   func() { s.rowsDirty = true; s.refresh(); s.status = "refreshed " + s.kind },
			},
			paletteCommand{
				id:    "action:rbac-check",
				title: "Check my RBAC permissions…",
				hint:  "SelfSubjectRulesReview",
				run:   func() { s.openRBACCheck() },
			},
		)
		if capsOf(s.kind).HelmRelease {
			cmds = append(cmds,
				paletteCommand{id: "action:install", title: "Install a release…", hint: "from a chart repository", run: func() { s.openInstall() }},
				paletteCommand{id: "action:repos", title: "Chart repositories…", hint: "what helm knows", run: func() { s.openRepos() }},
			)
		} else if s.offersCreate() {
			cmds = append(cmds, paletteCommand{
				id:    "action:create",
				title: "Create an object…",
				hint:  "from a template",
				run:   func() { s.openCreate() },
			})
		}
	}
	cmds = append(cmds,
		paletteCommand{id: "action:clusters", title: "Manage clusters…", hint: "clusters and kubeconfigs", run: func() { s.openClusters() }},
		paletteCommand{id: "action:reload-contexts", title: "Reload kubeconfigs", hint: "re-read kubeconfig files", run: func() { s.reloadContexts() }},
		paletteCommand{id: "action:settings", title: "Settings…", hint: "Ctrl+,", run: func() { s.openSettings() }},
		paletteCommand{id: "lang:en", title: "Language: English", hint: "switch UI to English", run: func() { s.setLanguage(langEN) }},
		paletteCommand{id: "lang:zh-cn", title: "Language: 简体中文", hint: "切换界面为简体中文", run: func() { s.setLanguage(langZH) }},
		paletteCommand{id: "lang:zh-tw", title: "Language: 繁體中文", hint: "切換介面為繁體中文", run: func() { s.setLanguage(langTW) }},
		paletteCommand{id: "action:update", title: "Check for updates…", hint: "a newer Kubelens", run: func() { s.CheckForUpdatesNow() }},
		paletteCommand{id: "action:local-terminal", title: "Local shell terminal", hint: "open a local shell in the dock", run: func() { s.openLocalTerminal() }},
		paletteCommand{id: "action:dock", title: "Toggle the dock", hint: "Ctrl+J", run: func() { s.toggleDock() }},
		paletteCommand{id: "action:closetab", title: "Close the tab", hint: "Ctrl+W", run: func() { s.closeView(s.tabIdx) }},
	)
	if s.active != "" && !s.disconnected && s.phase != phaseNoContext {
		cmds = append(cmds, paletteCommand{
			id:    "action:disconnect",
			title: "Disconnect from " + s.active,
			hint:  "close watches and dock sessions",
			run:   func() { s.disconnect() },
		})
	}
	if s.split {
		cmds = append(cmds, paletteCommand{
			id:    "action:movetab",
			title: "Move the tab to the other pane",
			hint:  "Ctrl+Shift+←/→",
			run:   func() { s.moveShownTab() },
		})
	}
	if live && strings.TrimSpace(s.paletteQuery) != "" {
		cmds = append(cmds, s.globalObjectCommands()...)
	}
	return cmds
}

// globalObjectCommands indexes objects from open tabs and warmed informer
// caches so Ctrl+K can jump directly to any cached Kubernetes resource.
func (s *State) globalObjectCommands() []paletteCommand {
	seen := map[string]bool{}
	var out []paletteCommand
	addRows := func(kindName, kindLabel string, rows []model.Row) {
		for _, r := range rows {
			if r.Name == "" {
				continue
			}
			key := kindName + "/" + r.Namespace + "/" + r.Name
			if seen[key] {
				continue
			}
			seen[key] = true
			row := r
			ns := row.Namespace
			hint := kindLabel
			if ns != "" {
				hint += " · " + ns
			}
			out = append(out, paletteCommand{
				id:    "obj:" + key,
				title: row.Name,
				hint:  hint,
				run:   func() { s.navigateToObject("", kindName, row.Namespace, row.Name, true) },
			})
		}
	}
	collectViews := func(views []*viewState) {
		for _, v := range views {
			// An application row is an instance, not one API object: jumping
			// to Kind Application would miss. The catalog entry is enough.
			if capsOf(v.kind).AppAggregate {
				continue
			}
			if info, ok := s.kindInfo(v.kind); ok && info.KindName != "" {
				addRows(info.KindName, info.Name, v.rows)
			}
		}
	}
	collectViews(s.views)
	if s.split {
		for i := range s.panes {
			collectViews(s.panes[i].views)
		}
	}
	if s.src != nil {
		watchNS := watchedNamespace(s.nsValue)
		for _, k := range s.kinds {
			if k.KindName == "" || isNonWatchKind(k.Name) {
				continue
			}
			if rows, _ := s.src.TakeOf(k.Name, ""); len(rows) > 0 {
				addRows(k.KindName, k.Name, rows)
			}
			if watchNS != "" && !k.ClusterScoped {
				if rows, _ := s.src.TakeOf(k.Name, watchNS); len(rows) > 0 {
					addRows(k.KindName, k.Name, rows)
				}
			}
		}
	}
	return out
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
	s.notePaletteUse(cmd.id)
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
