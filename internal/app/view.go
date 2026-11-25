package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// View builds the window's interface from the state. mygo calls it on the
// main thread, once per frame: it must not block, do IO or create anything
// that outlives the frame.
func (s *State) View(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		s.titleBar(c)
		ui.Divider(c)
		ui.Row(c).Grow(1).Children(func() {
			s.sidebar(c)
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			s.content(c)
		})
		ui.Divider(c)
		s.statusBar(c)
	})
}

// titleBar is the top row: the app name, the mode and a shortcut hint.
func (s *State) titleBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(9, 14).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Kubelens").Bold().FontSize(15)
		ui.Text(c, "kubernetes at a glance").FontSize(11).TextColor(t.TextMuted)
		ui.Spacer(c)
		ui.Text(c, "Ctrl+K").FontSize(11).TextColor(t.TextMuted)
	})
}

// sidebar lists the kubeconfig contexts and the workload shortcuts.
func (s *State) sidebar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(240).FillHeight().Background(t.Surface).Children(func() {
		ui.Text(c, "CLUSTERS").FontSize(10).Bold().TextColor(t.TextMuted).Padding(10, 14, 4, 14)
		if s.contextErr != "" {
			ui.Text(c, s.contextErr).FontSize(11).TextColor(t.Danger).Padding(2, 14)
		} else {
			ui.List(c, &s.contextList, len(s.contexts), func(i int) { s.contextRow(c, i) })
			// The list owns clicks on its rows and writes the choice into
			// contextIdx; the view reacts to the change here.
			if s.contextIdx != s.lastContext {
				s.lastContext = s.contextIdx
				s.activate(s.contextIdx)
			}
		}
		ui.Divider(c)
		ui.Text(c, "WORKLOADS").FontSize(10).Bold().TextColor(t.TextMuted).Padding(10, 14, 4, 14)
		for _, item := range []string{"Pods", "Deployments", "Services", "Nodes"} {
			ui.Text(c, item).FontSize(13).Padding(4, 14).TextColor(t.TextMuted)
		}
	})
}

// contextRow shows one context, marked when it is the active one. The list
// around it handles the click, so the row carries no handler of its own.
func (s *State) contextRow(c *ui.Context, i int) {
	t := c.Theme()
	ctx := s.contexts[i]
	active := ctx.Name == s.active

	dot := t.TextMuted.Alpha(0.5)
	if active {
		dot = t.Accent
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(5, 14).Children(func() {
		ui.Text(c, "●").FontSize(9).TextColor(dot)
		name := ui.Text(c, ctx.Name).FontSize(13).Grow(1).SingleLine()
		if active {
			name.TextColor(t.Text)
		} else {
			name.TextColor(t.TextMuted)
		}
	})
}

// content is the table of the chosen resource type.
func (s *State) content(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Padding(10, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Workloads / Pods").Bold().FontSize(13)
			ui.Text(c, fmt.Sprint(len(s.pods))).FontSize(11).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, "placeholder data").FontSize(11).TextColor(t.Warning)
		})
		ui.Divider(c)

		columns := []ui.TableColumn{
			{Title: "Name"},
			{Title: "Ready", Width: 70},
			{Title: "Status", Width: 150},
			{Title: "Restarts", Width: 80, Align: ui.End},
			{Title: "Age", Width: 70, Align: ui.End},
			{Title: "Node", Width: 110},
		}
		opened := ui.Table(c, &s.podList, columns, len(s.pods), func(row, col int) {
			p := s.pods[row]
			cell := []string{p.Name, p.Ready, p.Status, p.Restarts, p.Age, p.Node}[col]
			ui.Text(c, cell).FontSize(12).SingleLine()
		}).Grow(1).Submitted()
		if opened {
			s.selectPod()
		}
	})
}

// statusBar is the thin line at the bottom: connection state and counts.
func (s *State) statusBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(4, 12).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "●").FontSize(8).TextColor(t.Success)
		ui.Text(c, s.status).FontSize(11).TextColor(t.TextMuted)
	})
}
