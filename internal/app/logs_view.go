package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// draw fills the dock with the tab's controls over the lines it reads.
func (t *logTab) draw(c *ui.Context, s *State) {
	s.logControls(c, t)
	ui.Divider(c)
	s.logLines(c, t)
}

// logControls is the tab's row of controls: which container to read, what to
// filter, and how the lines are shown.
func (s *State) logControls(c *ui.Context, tab *logTab) {
	t := c.Theme()
	ui.Row(c).Padding(5, 10).Gap(6).AlignItems(ui.Center).Children(func() {
		names := make([]string, 0, len(tab.containers)+1)
		if len(tab.containers) > 1 {
			allLabel := allContainersChoice
			if tab.workloadKind != "" {
				allLabel = allPodsChoice
			}
			names = append(names, allLabel)
		}
		for _, container := range tab.containers {
			names = append(names, container.Name)
		}
		switch {
		case len(tab.containers) > 1:
			ui.Select(c, &tab.container, names).Width(155).Label("Container")
		case len(tab.containers) == 1:
			ui.Text(c, tab.containers[0].Name).FontSize(11).TextColor(t.TextMuted)
		}
		ui.Select(c, &tab.since, logSinceOptions).Width(78).Label("Since").Tooltip("Time range to fetch")
		// The field shows what it filters, not "Search": the dock's own word,
		// which ui.SearchField cannot say.
		ui.TextInput(c, &tab.filter).Search().Placeholder("Find or filter logs").
			Width(170).Label("Filter logs")
		ui.Toggle(c, &tab.filterRegex, "Regex")
		ui.Toggle(c, &tab.contextMode, "Context").Tooltip("Keep surrounding lines while highlighting matches")
		if counter := tab.matchCounter(); counter != "" {
			ui.Text(c, counter).FontSize(11).TextColor(t.TextMuted).SingleLine()
			prevBtn := ui.Button(c, "‹").Width(24).Tooltip("Previous match")
			nextBtn := ui.Button(c, "›").Width(24).Tooltip("Next match")
			if len(tab.matchLines) == 0 {
				prevBtn.Disabled(true)
				nextBtn.Disabled(true)
			}
			if prevBtn.Clicked() {
				tab.jumpMatch(-1)
			}
			if nextBtn.Clicked() {
				tab.jumpMatch(1)
			}
		}
		if ui.Button(c, pauseLabel(tab.paused)).Tooltip("Stop applying what the container writes").Clicked() {
			tab.paused = !tab.paused
		}
		ui.Toggle(c, &tab.previous, "Previous")
		ui.Toggle(c, &tab.timestamps, "Timestamps")
		ui.Toggle(c, &tab.wrap, "Wrap")
		if ui.Button(c, "Save…").Tooltip("Write the lines shown to a file").Clicked() {
			s.saveLogsAs(tab)
		}
		copyLabel, copyTip := "Copy", "Copy the lines chosen (Ctrl+Shift+C)"
		if n := tab.sel.Len(); n > 0 {
			copyLabel = "Copy " + strconv.Itoa(n)
		}
		copied := ui.Button(c, copyLabel).Tooltip(copyTip)
		if tab.sel.Len() == 0 {
			copied.Disabled(true)
		}
		if copied.Clicked() {
			s.copyLogLines(c, tab)
		}
		if ui.Button(c, "Clear").Clicked() {
			tab.clear()
		}
		ui.Spacer(c)
		ui.Text(c, tab.summary()).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
	// The controls write the tab; the stream follows what they chose.
	s.applyLogControls(tab)
	if tab.filterError != "" {
		ui.Text(c, "The filter is not a regular expression: "+tab.filterError).
			FontSize(11).TextColor(t.Danger).MaxWidth(760).Padding(0, 10)
	}
}

// pauseLabel names the pause button after what pressing it does.
func pauseLabel(paused bool) string {
	if paused {
		return "Resume"
	}
	return "Pause"
}

// logLines shows the log: the newest lines, the filter's matches, or why there
// is nothing to show.
func (s *State) logLines(c *ui.Context, tab *logTab) {
	t := c.Theme()
	switch {
	case tab.opening:
		s.note(c, "Opening logs of "+tab.pod+"…", "Reading the pod's containers, then the log of the one chosen.")
	case tab.err != "":
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Padding(20).Children(func() {
			ui.Text(c, tab.err).FontSize(12).TextColor(t.Danger).MaxWidth(760)
			if ui.Button(c, "Try again").Clicked() {
				s.startLogs(tab, tab.container, tab.previous)
			}
		})
	case len(tab.shown) == 0:
		if tab.filterApplied != "" {
			s.noteWith(c, "No log lines match the filter", tab.emptyHint(),
				"Clear the filter", func() { tab.filter = ""; tab.refilter("") })
			return
		}
		s.note(c, "No log lines to show", tab.emptyHint())
	default:
		// Following the end is the list's job: it stays at the end while lines
		// come, and stops following as the user scrolls away from it.
		tab.list.FollowEnd = tab.follow && !tab.paused
		// The lines are chosen by their number in the ring: a Ctrl-click adds
		// one, a Shift-click takes a range, Ctrl+A takes what the tab shows.
		// The choice is what Copy writes to the clipboard.
		tab.list.Selected = &tab.selIdx
		tab.list.Selection = &tab.sel
		tab.list.MenuKeepsSelection = true
		tab.list.Key = func(i int) any {
			if i < 0 || i >= len(tab.shown) {
				return nil
			}
			return tab.shown[i]
		}
		ui.List(c, &tab.list, len(tab.shown), func(i int) { s.logLine(c, tab, i) }).Grow(1)
	}
}

// logLine draws one line of the log, numbering it from the filter's list. The
// time the cluster stamped it with shows when the tab asks for it, and what the
// filter matched is marked on the line itself.
func (s *State) logLine(c *ui.Context, tab *logTab, i int) {
	t := c.Theme()
	if i < 0 || i >= len(tab.shown) {
		return
	}
	line, ok := tab.line(tab.shown[i])
	if !ok {
		return
	}
	if isLogMark(line) {
		// The tab's own note: muted, so a seam reads as one rather than as
		// something the container wrote.
		ui.Text(c, strings.TrimSpace(strings.TrimSuffix(line, logMarkPrefix[:len(logMarkPrefix)-1]))).
			Font("monospace").FontSize(11).TextColor(t.TextMuted).Padding(1, 10).SingleLine()
		return
	}
	stamp, message := splitLogStamp(line)
	containerTag, rest := splitContainerTag(message)
	row := ui.Row(c).Gap(8).AlignItems(ui.Start).Padding(1, 10).Children(func() {
		if tab.timestamps && stamp != "" {
			ui.Text(c, stamp).Font("monospace").FontSize(10.5).TextColor(t.TextMuted.Alpha(0.8)).Shrink(0)
		}
		if containerTag != "" {
			ui.Text(c, containerTag).Font("monospace").FontSize(10.5).TextColor(t.Accent).Shrink(0)
			message = rest
		}
		s.logMessage(c, tab, message)
	})
	// A line's menu copies it, or every line chosen with it, as the dock's
	// Copy button copies the choice.
	row.ContextMenu(func(m *ui.Menu) { s.logLineMenu(m, tab, tab.shown[i]) })
}

func splitContainerTag(message string) (string, string) {
	if !strings.HasPrefix(message, "[") {
		return "", message
	}
	end := strings.Index(message, "] ")
	if end <= 1 || end > 48 {
		return "", message
	}
	return message[:end+1], message[end+2:]
}

func (s *State) logMessage(c *ui.Context, tab *logTab, message string) {
	t := c.Theme()
	start, end, ok := tab.firstMatch(message)
	if tab.wrap || !ok || start < 0 || end > len(message) || start >= end {
		text := ui.Text(c, message).Font("monospace").FontSize(11.5).Grow(1)
		if !tab.wrap {
			text.SingleLine()
		}
		return
	}
	ui.Row(c).Gap(0).AlignItems(ui.Start).Grow(1).Children(func() {
		if before := message[:start]; before != "" {
			ui.Text(c, before).Font("monospace").FontSize(11.5).Shrink(0)
		}
		ui.Text(c, message[start:end]).Font("monospace").FontSize(11.5).Shrink(0).
			TextBackground(t.Accent.Alpha(0.22))
		if after := message[end:]; after != "" {
			ui.Text(c, after).Font("monospace").FontSize(11.5).Shrink(0)
		}
	})
}
