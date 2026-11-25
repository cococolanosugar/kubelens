package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/xushc/kubelens/internal/model"
)

// View builds the window's interface from the state. mygo calls it on the
// main thread, once per frame: it must not block, do IO or create anything
// that outlives the frame. What the background brought is applied here, at the
// top, so the frame shows it at once.
func (s *State) View(c *ui.Context) {
	s.flush()
	if s.detailOpen && c.Shortcut(0, ui.KeyEscape) {
		s.closeDetail()
	}
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		s.titleBar(c)
		ui.Divider(c)
		ui.Row(c).Grow(1).Children(func() {
			s.sidebar(c)
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			if s.detailOpen {
				// The panel keeps its width while the table takes the rest.
				// mygo v0.10.0 cannot make a Split's size its second pane's,
				// so the panel is fixed until the framework is upgraded.
				s.main(c)
				ui.Box(c).Width(1).FillHeight().Background(t.Border)
				s.detailPanel(c)
			} else {
				s.main(c)
			}
		})
		ui.Divider(c)
		s.statusBar(c)
	})
}

// titleBar is the top row: the app name, the cluster it shows and a shortcut
// hint.
func (s *State) titleBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(9, 14).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Kubelens").Bold().FontSize(15)
		ui.Text(c, s.clusterLine()).FontSize(11).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		ui.Text(c, "Ctrl+K").FontSize(11).TextColor(t.TextMuted)
	})
}

// clusterLine names the context and, once it answers, its server.
func (s *State) clusterLine() string {
	if s.active == "" {
		return "no context"
	}
	for _, ctx := range s.contexts {
		if ctx.Name != s.active {
			continue
		}
		if s.phase == phaseLive && ctx.Server != "" {
			return ctx.Name + " · " + ctx.Server
		}
		return ctx.Name
	}
	return s.active
}

// sidebar lists the kubeconfig contexts and the kinds the window can show.
func (s *State) sidebar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(240).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		ui.Text(c, "CLUSTERS").FontSize(10).Bold().TextColor(t.TextMuted).Padding(10, 14, 4, 14)
		if s.contextErr != "" {
			ui.Text(c, s.contextErr).FontSize(11).TextColor(t.Danger).Padding(2, 14)
		} else {
			ui.List(c, &s.contextList, len(s.contexts), func(i int) { s.contextRow(c, i) })
			// A click on a row reports through the row itself, which leaves
			// the click to the list: the list's chosen row shows the active
			// context, and the keyboard can move it.
			if s.contextIdx != s.lastContext {
				s.lastContext = s.contextIdx
				s.activate(s.contextIdx)
			}
		}
		ui.Divider(c)
		ui.Text(c, "WORKLOADS").FontSize(10).Bold().TextColor(t.TextMuted).Padding(10, 14, 4, 14)
		for _, kind := range []string{"Pods", "Deployments", "Services", "Nodes"} {
			row := ui.Text(c, kind).FontSize(13).Padding(4, 14)
			if kind == "Pods" {
				row.TextColor(t.Text)
			} else {
				row.TextColor(t.TextMuted.Alpha(0.55))
			}
		}
		ui.Divider(c)
		s.hotbar(c)
	})
}

// hotbar is the list of pinned shortcuts under the kinds: a kind in a
// namespace, which the filter follows. The plus pins the namespace the filter
// shows now.
func (s *State) hotbar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(10, 14, 4, 8).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "HOTBAR").FontSize(10).Bold().TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, "+").Width(22).Tooltip("Pin the namespace shown now").Clicked() {
			s.pinCurrent()
		}
	})
	pins := s.currentPins()
	if len(pins) == 0 {
		ui.Text(c, "Nothing pinned yet").FontSize(11).TextColor(t.TextMuted.Alpha(0.7)).Padding(2, 14)
		return
	}
	ui.List(c, &s.pinList, len(pins), func(i int) { s.pinRow(c, i) })
}

// pinRow shows one pin: its color, its kind, its namespace and a way to drop
// it. The row reports its click with RowClicked; the ✕ takes its own.
func (s *State) pinRow(c *ui.Context, i int) {
	t := c.Theme()
	pins := s.currentPins()
	if i < 0 || i >= len(pins) {
		return
	}
	pin := pins[i]
	row := ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(4, 14).Children(func() {
		ui.Box(c).Width(3).Height(14).Radius(2).Background(pinColor(t, i))
		ui.Text(c, pin.Kind).FontSize(12).SingleLine()
		ui.Text(c, pinNamespaceLabel(pin.Namespace)).FontSize(11).TextColor(t.TextMuted).SingleLine().Grow(1)
		if ui.Text(c, "×").FontSize(11).TextColor(t.TextMuted.Alpha(0.6)).
			Tooltip("Unpin").Clicked() {
			s.removePin(i)
		}
	})
	if row.RowClicked() {
		s.applyPin(i)
	}
}

// contextRow shows one context, marked when it is the active one. The row
// reports its own click with RowClicked, which leaves the click to the list: it
// goes on showing the chosen context, and the keyboard can move the choice.
func (s *State) contextRow(c *ui.Context, i int) {
	t := c.Theme()
	ctx := s.contexts[i]
	active := ctx.Name == s.active

	dot := t.TextMuted.Alpha(0.5)
	if active {
		dot = phaseColor(t, s.phase)
	}
	row := ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(5, 14).Children(func() {
		ui.Text(c, "●").FontSize(9).TextColor(dot)
		name := ui.Text(c, ctx.Name).FontSize(13).Grow(1).SingleLine()
		if active {
			name.TextColor(t.Text)
		} else {
			name.TextColor(t.TextMuted)
		}
	})
	if row.RowClicked() {
		s.activate(i)
	}
}

// main is the filter bar over the body of the chosen kind. The row around it
// centers its children, so the column takes its whole height.
func (s *State) main(c *ui.Context) {
	ui.Column(c).Grow(1).FillHeight().Children(func() {
		s.filterBar(c)
		ui.Divider(c)
		s.body(c)
	})
}

// filterBar is the namespace choice, the name filter and the count.
func (s *State) filterBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(8, 12).Gap(10).AlignItems(ui.Center).Children(func() {
		if s.phase == phaseLive && len(s.nsOptions) > 1 {
			ui.Select(c, &s.nsValue, s.nsOptions).Width(200).Label("Namespace")
		} else {
			ui.Text(c, s.namespaceLabel()).FontSize(12).TextColor(t.TextMuted)
		}
		ui.SearchField(c, &s.query).Width(220).Label("Filter pods")
		s.columnsMenu(c)
		ui.Spacer(c)
		if s.phase == phaseLive {
			ui.Text(c, fmt.Sprintf("%d of %d pods", len(s.shown), len(s.rows))).FontSize(11).TextColor(t.TextMuted)
		}
	})
}

// columnsMenu lists every column with a check mark, which hides or shows it.
// The name stays: a table of unnamed rows says nothing.
func (s *State) columnsMenu(c *ui.Context) {
	if s.phase != phaseLive {
		return
	}
	ui.MenuButton(c, "Columns", func(m *ui.Menu) {
		for _, def := range podColumns {
			item := m.Item(def.Title).Checked(!s.hidden[def.Key])
			if def.Required {
				item.Disabled(true)
			}
			if item.Chosen() {
				s.toggleColumn(def.Key)
			}
		}
	})
}

// body shows the table, or why there is none.
func (s *State) body(c *ui.Context) {
	switch {
	case s.phase == phaseNoContext:
		s.note(c, "No cluster to show", "Kubelens reads your kubeconfig. Add a context there and reopen the window.")
	case s.phase == phaseError:
		s.connectError(c)
	case s.phase == phaseConnecting:
		s.note(c, "Connecting to "+s.active+"…", "Reading namespaces and pods from the cluster.")
	case !s.synced():
		s.waiting(c)
	case len(s.rows) == 0:
		s.note(c, "No pods here", s.noPodsHint())
	case len(s.shown) == 0:
		s.note(c, "Nothing matches this filter", "Clear the filter or choose another namespace.")
	default:
		s.table(c)
	}
}

// waiting explains a live connection whose watch has not listed yet: a big
// cluster takes a moment, and credentials that may not list pods never finish.
func (s *State) waiting(c *ui.Context) {
	if time.Since(s.connectedAt) < 5*time.Second {
		s.note(c, "Loading pods…", "The cluster is listing "+s.namespaceLabel()+".")
		return
	}
	s.note(c, "The cluster has not listed pods", "Your credentials may not allow listing pods in this context, or the watch keeps failing. Try kubectl auth can-i list pods here.")
}

// noPodsHint explains an empty table, including the cluster that will not list
// pods at all (DESIGN §8: say what is missing, do not shout an error).
func (s *State) noPodsHint() string {
	if s.nsWarning != "" {
		return "The cluster did not let Kubelens list pods: " + s.nsWarning
	}
	if s.ns == "" {
		return "The cluster has no pods in any namespace you may see."
	}
	return "Namespace " + s.ns + " has no pods. Choose another namespace above."
}

// table is the pod table.
func (s *State) table(c *ui.Context) {
	columns := s.columns()
	// A double click or Enter opens the panel, as a single click only chooses
	// the row: opening on every click would flash the panel as one scans.
	if ui.Table(c, &s.podList, columns, len(s.shown), func(row, col int) {
		s.cell(c, row, columns[col].ID)
	}).Grow(1).Submitted() {
		s.openDetail()
	}
	// The table owns clicks and writes the row into podIdx; the view reacts to
	// the change here, as the context list does.
	if s.podIdx != s.lastPodIdx {
		s.lastPodIdx = s.podIdx
		s.selectRow()
		if s.detailOpen {
			s.openDetail()
		}
	}
}

// cell draws one cell of the table. Only the state carries a color: the chosen
// row fills with the accent, and text the table colors itself stays readable
// there.
func (s *State) cell(c *ui.Context, row int, key string) {
	value := s.shown[row].Value(key)
	switch key {
	case model.KeyStatus:
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "●").FontSize(8).TextColor(statusColor(c.Theme(), value))
			ui.Text(c, value).FontSize(12).SingleLine()
		})
	case model.KeyName:
		ui.Text(c, value).FontSize(12).FontWeight(550).SingleLine()
	default:
		ui.Text(c, value).FontSize(12).SingleLine()
	}
}

// note fills the body with a title and an explanation, as an empty state does.
func (s *State) note(c *ui.Context, title, detail string) {
	t := c.Theme()
	ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(8).Padding(40).Children(func() {
		ui.Text(c, title).FontSize(14).Bold()
		ui.Text(c, detail).FontSize(12).TextColor(t.TextMuted).MaxWidth(520)
	})
}

// connectError shows why a cluster did not answer, and a way to try again.
func (s *State) connectError(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Padding(40).Children(func() {
		ui.Text(c, "Could not reach "+s.active).FontSize(14).Bold().TextColor(t.Danger)
		ui.Text(c, s.connErr).FontSize(12).TextColor(t.TextMuted).MaxWidth(560)
		if ui.Button(c, "Try again").Clicked() {
			s.connect(s.active)
		}
	})
}

// statusBar is the thin line at the bottom: connection state and counts.
func (s *State) statusBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(4, 12).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "●").FontSize(8).TextColor(phaseColor(t, s.phase))
		line := s.phaseName() + " · " + s.contextName() + " · " + s.namespaceLabel()
		if s.phase == phaseLive {
			line += fmt.Sprintf(" · %d pods", len(s.rows))
		}
		ui.Text(c, line).FontSize(11).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		ui.Text(c, s.status).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

// phaseName is the connection state as the status bar says it.
func (s *State) phaseName() string {
	switch s.phase {
	case phaseConnecting:
		return "connecting"
	case phaseLive:
		return "live"
	case phaseError:
		return "offline"
	default:
		return "no cluster"
	}
}

// contextName is the active context, even before it answers.
func (s *State) contextName() string {
	if s.active == "" {
		return "no context"
	}
	return s.active
}

// ── The detail panel ─────────────────────────────────────────────────────

// detailPanel shows the chosen pod: its headline state, an overview of it and
// its YAML, which the divider beside it may widen.
func (s *State) detailPanel(c *ui.Context) {
	t := c.Theme()
	detail := s.detail
	if detail == nil {
		return
	}
	ui.Column(c).Width(s.drawer).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		ui.Row(c).Padding(10, 12, 4, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, detail.Name).FontSize(14).Bold().Grow(1).SingleLine()
			if ui.Button(c, "×").Width(26).Shrink(0).Tooltip("Close").Clicked() {
				s.closeDetail()
			}
		})
		ui.Row(c).Padding(0, 12, 8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "●").FontSize(8).TextColor(statusColor(t, detail.Status))
			ui.Text(c, detail.Status).FontSize(12).SingleLine()
			ui.Text(c, detail.Namespace).FontSize(11).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			ui.Text(c, detail.Age).FontSize(11).TextColor(t.TextMuted)
		})
		ui.Tabs(c, &s.detailTab, "Overview", "YAML")
		ui.Divider(c)
		if s.detailTab == 1 {
			editor.View(c, &s.yaml).Grow(1).FillWidth()
			return
		}
		s.overview(c)
	})
}

// overview lists the pod's fields, containers, conditions and labels.
func (s *State) overview(c *ui.Context) {
	detail := s.detail
	if detail == nil {
		return
	}
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 14).Gap(5).Children(func() {
			s.field(c, "Node", detail.Node)
			s.field(c, "Pod IP", detail.PodIP)
			s.field(c, "Host IP", detail.HostIP)
			s.field(c, "QoS", detail.QoS)
			s.field(c, "Service account", detail.ServiceAccount)
			s.field(c, "Ready", detail.Ready)
			s.field(c, "Restarts", fmt.Sprint(detail.Restarts))
			s.field(c, "Created", detail.Created.Format("2006-01-02 15:04:05"))

			s.section(c, "Containers")
			for _, container := range detail.Containers {
				ui.Column(c).Gap(2).Padding(4, 0, 6, 0).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						dot := t.Warning
						if container.Ready {
							dot = t.Success
						}
						ui.Text(c, "●").FontSize(8).TextColor(dot)
						ui.Text(c, container.Name).FontSize(12).Bold().Grow(1).SingleLine()
						ui.Text(c, fmt.Sprintf("%d restarts", container.Restarts)).
							FontSize(11).TextColor(t.TextMuted)
					})
					ui.Text(c, container.Image).FontSize(11).TextColor(t.TextMuted).SingleLine()
					ui.Text(c, container.State).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			}

			if len(detail.Conditions) > 0 {
				s.section(c, "Conditions")
				for _, condition := range detail.Conditions {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, condition.Type).FontSize(12).Grow(1).SingleLine()
						ui.Text(c, condition.Status).FontSize(11).TextColor(t.TextMuted)
						if condition.Reason != "" {
							ui.Text(c, condition.Reason).FontSize(11).TextColor(t.TextMuted).SingleLine()
						}
					})
				}
			}

			if len(detail.Labels) > 0 {
				s.section(c, "Labels")
				for _, label := range detail.Labels {
					ui.Text(c, label.Name+"="+label.Value).FontSize(11).TextColor(t.TextMuted).SingleLine()
				}
			}
		})
	})
}

// field is one label and its value in the panel.
func (s *State) field(c *ui.Context, label, value string) {
	t := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).Width(92)
		ui.Text(c, value).FontSize(12).Grow(1).SingleLine()
	})
}

// section titles a group inside the panel.
func (s *State) section(c *ui.Context, title string) {
	t := c.Theme()
	ui.Text(c, title).FontSize(10).Bold().TextColor(t.TextMuted).Padding(10, 0, 0, 0)
}

// pinColor colors a hotbar row from the theme, cycling as pins come.
func pinColor(t *ui.Theme, i int) ui.Color {
	palette := []ui.Color{t.Accent, t.Success, t.Warning, t.Danger, t.TextMuted}
	return palette[i%len(palette)]
}

// phaseColor colors the connection dot: green while live, amber while it
// connects, red once it failed.
func phaseColor(t *ui.Theme, p phase) ui.Color {
	switch p {
	case phaseLive:
		return t.Success
	case phaseConnecting:
		return t.Warning
	default:
		return t.Danger
	}
}

// statusColor colors a pod's state the way a status pill would: running green,
// broken red, waiting amber, done muted.
func statusColor(t *ui.Theme, status string) ui.Color {
	switch status {
	case "Running", "Completed":
		return t.Success
	case "Pending", "ContainerCreating", "PodInitializing", "Terminating", "Unknown":
		return t.Warning
	case "Succeeded":
		return t.TextMuted
	}
	// Everything else is a reason to look: CrashLoopBackOff, ImagePullBackOff,
	// Evicted, Error, OOMKilled…
	return t.Danger
}
