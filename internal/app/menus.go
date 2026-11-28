package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// The context menus (docs/UI.md §6.2). A menu is built from what the row under
// the pointer holds, and its items are queued rather than run where they are
// chosen: a click that deleted an object while its menu still drew would move
// what the frame is walking, so the work happens between frames (later).
//
// Every item acts on the object the menu was opened on, not on whatever the
// panel happens to show, which is why choosing a row's item chooses the row
// first.
//
// ── Queueing menu work ───────────────────────────────────────────────────

// later queues work a menu item chose. It runs from runPending, between frames,
// with the frame's context so it can write the clipboard.
func (s *State) later(f func(c *ui.Context)) {
	s.queued = append(s.queued, f)
	s.requestFrame()
}

// runPending runs what the menus chose, in the order they chose it. An action
// may queue another, as a menu that opens a dialog whose button asks again.
//
// The pane a click landed in takes the window first: a menu opened on the right
// pane queues what it chose, and it runs with that pane's tabs where the view
// code reads them.
func (s *State) runPending(c *ui.Context) {
	s.applyPendingPane()
	for len(s.queued) > 0 {
		f := s.queued[0]
		s.queued = s.queued[1:]
		f(c)
	}
}

// menuItem adds one item of a menu, and queues it when it is chosen. A disabled
// item says why nothing happens rather than going away: a menu that changes
// shape with the connection is harder to read than one that greys out.
func (s *State) menuItem(m *ui.Menu, label string, off bool, mods ui.Modifiers, key ui.Key, run func(c *ui.Context)) {
	item := m.Item(label)
	if off {
		item.Disabled(true)
		return
	}
	if mods != 0 || key != 0 {
		item.Shortcut(mods, key)
	}
	if item.Chosen() {
		s.later(run)
	}
}

// checkItem is a menu item that shows whether it is on, as the column list does.
func (s *State) checkItem(m *ui.Menu, label string, on, off bool, run func(c *ui.Context)) {
	item := m.Item(label).Checked(on)
	if off {
		item.Disabled(true)
		return
	}
	if item.Chosen() {
		s.later(run)
	}
}

// ── Rows ─────────────────────────────────────────────────────────────────

// rowMenu is the menu of a table row: what can be done with the object it
// shows. An events table leads to the object an event is about instead, so it
// has its own menu.
func (s *State) rowMenu(m *ui.Menu, row int) {
	if row < 0 || row >= len(s.shown) {
		// The part of the table past its rows is the table's own menu.
		s.tableMenu(m)
		return
	}
	if capsOf(s.kind).EventList {
		s.eventMenu(m, row)
		return
	}
	if capsOf(s.kind).AppAggregate {
		s.applicationMenu(m, row)
		return
	}
	if capsOf(s.kind).HelmRelease {
		// A release is changed through helm rather than the API server, so it
		// has a menu of its own.
		s.helmMenu(m, row)
		return
	}
	if s.rowChosen(row) && s.sel.Len() > 1 {
		// The row is one of several chosen: the menu acts on all of them.
		s.chosenMenu(m, row)
		return
	}
	live := s.phase == phaseLive
	kind := s.kindShown().Name
	s.menuItem(m, s.tr("Open"), !live, 0, ui.KeyEnter, func(c *ui.Context) { s.openRow(row) })
	m.Separator()
	s.menuItem(m, s.tr("Edit YAML…"), !live, 0, 0, func(c *ui.Context) {
		s.openRow(row)
		s.startEdit()
	})
	if s.kind == kube.KindPods {
		s.menuItem(m, s.tr("Logs"), !live, ui.Ctrl|ui.Shift, ui.KeyL, func(c *ui.Context) {
			s.chooseRow(row)
			s.openLogsSelected()
		})
		s.menuItem(m, s.tr("Terminal"), !live, 0, 0, func(c *ui.Context) {
			s.chooseRow(row)
			s.openTerminalSelected()
		})
		s.menuItem(m, s.tr("Attach"), !live, 0, 0, func(c *ui.Context) {
			s.chooseRow(row)
			s.openAttachSelected()
		})
		s.menuItem(m, s.tr("Port forward…"), !live, 0, 0, func(c *ui.Context) {
			s.chooseRow(row)
			s.openForwardSelected()
		})
		s.menuItem(m, s.tr("Debug…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askDebug()
		})
		s.menuItem(m, s.tr("Evict…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askEvict()
		})
		s.menuItem(m, s.tr("Copy files…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.openPodCopy(s.shown[row].Namespace, s.shown[row].Name)
		})
	}
	if s.kind == kube.KindServices {
		// A service has no pod to forward to directly: the dock finds a ready
		// pod behind it and resolves the service port onto that pod.
		s.menuItem(m, s.tr("Port forward…"), !live, 0, 0, func(c *ui.Context) {
			s.chooseRow(row)
			s.openForwardSelected()
		})
	}
	if kube.CanWorkloadLogs(kind) {
		s.menuItem(m, s.tr("Workload logs"), !live, 0, 0, func(c *ui.Context) {
			s.chooseRow(row)
			s.openWorkloadLogsSelected()
		})
	}
	if kube.CanScale(kind) {
		s.menuItem(m, s.tr("Scale…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askScale()
		})
	}
	if kube.CanTrigger(kind) {
		s.menuItem(m, s.tr("Trigger now…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askTrigger()
		})
	}
	if kube.CanSuspend(kind) {
		label := "Suspend…"
		if s.shown[row].Value(model.KeySuspend) == "true" || s.shown[row].Status == "Suspended" {
			label = "Resume…"
		}
		s.menuItem(m, s.tr(label), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askSuspend()
		})
	}
	if kube.CanRestart(kind) {
		s.menuItem(m, s.tr("Restart…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askRestart()
		})
	}
	if kube.CanRollback(kind) {
		s.menuItem(m, s.tr("Rollout history…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.openRollout()
		})
	}
	if kube.CanPause(kind) {
		label := "Pause rollout…"
		if s.shown[row].Paused {
			label = "Resume rollout…"
		}
		s.menuItem(m, s.tr(label), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askPause()
		})
	}
	if kube.CanCordon(kind) {
		label := "Cordon…"
		if nodeIsCordoned(s.shown[row].Status) {
			label = "Uncordon…"
		}
		s.menuItem(m, s.tr(label), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askCordon()
		})
		s.menuItem(m, s.tr("Node shell"), !live, 0, 0, func(c *ui.Context) {
			s.openNodeShell(s.shown[row].Name)
		})
		s.menuItem(m, s.tr("Drain…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askDrain()
		})
		s.menuItem(m, s.tr("Edit taints…"), !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			s.askEditTaints()
		})
	}
	m.Submenu(s.tr("Copy"), func(m *ui.Menu) {
		// The name and the namespace of the row are in hand without reading
		// the object again; its YAML is not.
		r := s.shown[row]
		s.menuItem(m, s.tr("Name"), false, 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Name)
			s.status = "copied " + r.Name
		})
		s.menuItem(m, s.tr("Namespace"), r.Namespace == "", 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Namespace)
			s.status = "copied " + r.Namespace
		})
		s.menuItem(m, "YAML", !live, 0, 0, func(c *ui.Context) {
			s.openRow(row)
			if s.detail == nil {
				return
			}
			c.WriteClipboard(s.detail.YAML)
			s.status = "copied the YAML of " + r.Name
		})
	})
	m.Separator()
	deleteItem := m.Item(s.tr("Delete…"))
	deleteItem.Danger()
	if !live {
		deleteItem.Disabled(true)
	} else if deleteItem.Chosen() {
		s.later(func(c *ui.Context) {
			s.openRow(row)
			s.askDelete()
		})
	}
}

// eventMenu is an event's menu: an event is a way to what went wrong, so it
// leads to the object it is about and its message can be copied out.
func (s *State) eventMenu(m *ui.Menu, row int) {
	live := s.phase == phaseLive
	r := s.shown[row]
	s.menuItem(m, "Go to "+objectKindOf(r), !live, 0, ui.KeyEnter, func(c *ui.Context) {
		s.chooseRow(row)
		s.jumpToObject()
	})
	s.menuItem(m, "Copy message", false, 0, 0, func(c *ui.Context) {
		c.WriteClipboard(r.Value(model.KeyMessage))
		s.status = "copied the event's message"
	})
	m.Submenu("Copy", func(m *ui.Menu) {
		s.menuItem(m, "Name", false, 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Name)
			s.status = "copied " + r.Name
		})
		s.menuItem(m, "Reason", false, 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Value(model.KeyReason))
			s.status = "copied " + r.Value(model.KeyReason)
		})
	})
	m.Separator()
	s.menuItem(m, "Open the event", !live, 0, 0, func(c *ui.Context) { s.openRow(row) })
}

// objectKindOf names the kind an event's menu leads to.
func objectKindOf(r model.Row) string {
	if kind := r.Value(model.KeyObjectKind); kind != "" {
		return kind
	}
	return r.Value(model.KeyObject)
}

// openRow chooses a row and reads it into the detail panel, as a double click
// does.
func (s *State) openRow(row int) {
	s.chooseRow(row)
	s.openDetail()
}

// chooseRow makes row the one the window acts on, as a click does.
func (s *State) chooseRow(row int) {
	if row < 0 || row >= len(s.shown) {
		return
	}
	s.rowIdx, s.lastRowIdx = row, row
	s.selectRow()
}

// ── The table past its rows ──────────────────────────────────────────────

// tableMenu is the menu of the table itself: the area past its rows, and the
// menu key with no row chosen.
func (s *State) tableMenu(m *ui.Menu) {
	live := s.phase == phaseLive
	s.menuItem(m, "Refresh", !live, 0, 0, func(c *ui.Context) {
		if capsOf(s.kind).HelmRelease {
			// helm has no watch: refreshing reads the releases again.
			s.loadHelm(true)
			s.status = "reading the releases with helm"
			return
		}
		// The watch keeps the rows live, so this re-reads the filter and the
		// sort over them rather than listing the cluster again.
		s.rowsDirty = true
		s.refresh()
		s.status = "refreshed " + s.kind
	})
	// A release is installed from a chart the window has no template for; the
	// Helm page names one instead, and the repositories it comes from have a
	// page of their own.
	if capsOf(s.kind).HelmRelease {
		s.menuItem(m, "Install a release…", !live, 0, 0, func(c *ui.Context) { s.openInstall() })
		s.menuItem(m, "Repositories…", !live, 0, 0, func(c *ui.Context) { s.openRepos() })
	} else if s.offersCreate() {
		s.menuItem(m, "Create…", !live, 0, 0, func(c *ui.Context) { s.openCreate() })
	}
	// Reconnecting reads the cluster again from scratch: the table keeps what
	// it has until the new connection lists.
	s.menuItem(m, "Reconnect", s.active == "", 0, ui.KeyF5, func(c *ui.Context) { s.reconnect() })
	m.Separator()
	m.Submenu("Columns", func(m *ui.Menu) { s.columnItems(m) })
	m.Submenu("Namespace", func(m *ui.Menu) {
		if s.clusterScoped() {
			s.menuItem(m, "cluster-wide", true, 0, 0, nil)
			return
		}
		for _, ns := range s.nsOptions {
			label := ns
			s.checkItem(m, label, ns == s.nsValue, false, func(c *ui.Context) {
				s.nsValue = label
				s.status = "namespace: " + s.namespaceLabel()
			})
		}
	})
	m.Separator()
	s.menuItem(m, "Settings…", false, ui.Ctrl, ui.KeyComma, func(c *ui.Context) { s.openSettings() })
}

// ── Tabs ─────────────────────────────────────────────────────────────────

// tabMenu is the menu of a tab: closing the one clicked, or every other one.
func (s *State) tabMenu(m *ui.Menu, i int) {
	if i < 0 || i >= len(s.views) {
		return
	}
	s.menuItem(m, "Close", len(s.views) == 1, ui.Ctrl, ui.KeyW, func(c *ui.Context) { s.closeView(i) })
	s.menuItem(m, "Close the others", len(s.views) == 1, 0, 0, func(c *ui.Context) {
		s.closeOtherViews(i)
	})
}

// closeOtherViews keeps tab i and drops the rest, for a strip that collected
// tabs while looking around.
func (s *State) closeOtherViews(i int) {
	if i < 0 || i >= len(s.views) || len(s.views) == 1 {
		return
	}
	if !s.mayLeaveView() {
		return
	}
	kept := s.views[i]
	s.views = []*viewState{kept}
	s.tabIdx = 0
	if kept != s.viewState {
		s.showView(0)
	}
	s.status = "closed the other tabs"
}

// ── The catalog ──────────────────────────────────────────────────────────

// kindMenu is the menu of a kind in the catalog: opening it in the active namespace.
func (s *State) kindMenu(m *ui.Menu, group *kindGroup, j int) {
	if j < 0 || j >= len(group.kinds) {
		return
	}
	kind := group.kinds[j].Name
	s.menuItem(m, "Open", false, 0, 0, func(c *ui.Context) { s.openView(kind, s.nsValue) })
}
