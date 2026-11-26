package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The lines a person chose go to the clipboard in the order the tab shows them,
// as a terminal's selection copies. The choice follows the lines by number, so a
// line arriving at the end of a followed stream does not make the choice mean
// another line.

// copyLogLines writes the lines chosen to the clipboard, in the order the tab
// shows them. A tab with nothing chosen says how to choose rather than copying
// an empty string.
func (s *State) copyLogLines(c *ui.Context, tab *logTab) {
	if tab.sel.Len() == 0 {
		s.status = "choose the log lines to copy first (Ctrl+A chooses all shown)"
		return
	}
	lines := make([]string, 0, tab.sel.Len())
	for _, number := range tab.shown {
		if !tab.sel.Has(number) {
			continue
		}
		line, ok := tab.line(number)
		if !ok || isLogMark(line) {
			// A line the ring dropped since it was chosen, and the tab's own
			// notes, are not the container's words: neither is copied.
			continue
		}
		lines = append(lines, tab.copiedLine(line))
	}
	if len(lines) == 0 {
		tab.sel.Clear()
		s.status = "nothing of the lines chosen is in the log any more"
		return
	}
	c.WriteClipboard(strings.Join(lines, "\n"))
	s.status = fmt.Sprintf("copied %d log lines", len(lines))
}

// copiedLine is a line as the tab shows it: with the time the cluster stamped it
// with when the tab asks for times, without it when the tab hides them.
func (t *logTab) copiedLine(line string) string {
	if t.timestamps {
		return line
	}
	_, message := splitLogStamp(line)
	return message
}

// logLineMenu is the menu of one line: copying it, or every line chosen with
// it. A line that is not part of the choice copies alone, so a right click on a
// line always copies what the pointer is on.
func (s *State) logLineMenu(m *ui.Menu, tab *logTab, number int) {
	if tab.sel.Has(number) && tab.sel.Len() > 1 {
		s.menuItem(m, fmt.Sprintf("Copy the %d lines chosen", tab.sel.Len()), false,
			ui.Ctrl|ui.Shift, ui.KeyC, func(c *ui.Context) { s.copyLogLines(c, tab) })
		return
	}
	line, ok := tab.line(number)
	if !ok || isLogMark(line) {
		s.menuItem(m, "Copy this line", true, 0, 0, func(*ui.Context) {})
		return
	}
	text := tab.copiedLine(line)
	s.menuItem(m, "Copy this line", false, ui.Ctrl|ui.Shift, ui.KeyC, func(c *ui.Context) {
		c.WriteClipboard(text)
		s.status = "copied one log line"
	})
}
