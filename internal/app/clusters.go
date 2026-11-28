package app

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// clustersSidebar draws the compact active-cluster header at the top of the
// Catalog column. All pinned clusters live in the leftmost Hotbar rail, and the
// full searchable cluster list opens in the Clusters & Kubeconfigs modal.
func (s *State) clustersSidebar(c *ui.Context) {
	t := c.Theme()
	if s.contextErr != "" {
		ui.Column(c).Gap(6).Padding(10, 12).Children(func() {
			ui.Text(c, "CLUSTERS").FontSize(10).Bold().LetterSpacing(0.9).TextColor(t.TextMuted)
			ui.Text(c, s.contextErr).FontSize(11).TextColor(t.Danger)
			s.clusterEmptyActions(c)
		})
		return
	}
	if len(s.contexts) == 0 {
		ui.Column(c).Gap(6).Padding(10, 12).Children(func() {
			ui.Text(c, "CLUSTERS").FontSize(10).Bold().LetterSpacing(0.9).TextColor(t.TextMuted)
			ui.Text(c, "No contexts in kubeconfig").FontSize(11).TextColor(t.TextMuted)
			s.clusterEmptyActions(c)
		})
		return
	}

	idx, known := s.contextIndex(s.active)
	var ctx kube.Context
	if known {
		ctx = s.contexts[idx]
	} else {
		ctx = kube.Context{Name: s.active}
		idx = -1
	}
	health := s.contextHealth(ctx.Name)
	dot := s.contextDotColor(t, ctx.Name, health)
	avatarBg, avatarFg := s.clusterAvatarColorsFor(t, ctx.Name)

	ui.Column(c).Gap(5).Padding(6, 8, 6, 10).Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.MenuButton(c, s.tr("Switch cluster"), func(m *ui.Menu) { s.clusterSwitchMenu(m) }).
				Grow(1).Tooltip(s.tr("Switch to another kubeconfig context"))
			searchBtn := ui.Row(c).Width(24).Height(24).Radius(5).AlignItems(ui.Center).Justify(ui.Center).
				Border(1, t.Border).Background(t.Background).Label("Search resources").
				Tooltip(s.tr("Filter resources")).
				Children(func() {
					ui.Icon(c, iconSearch).Size(12, 12).TextColor(t.Text)
				})
			if searchBtn.Clicked() {
				s.catalogSearchOpen = !s.catalogSearchOpen
				if !s.catalogSearchOpen {
					s.catalogQuery = ""
				}
			}
			if ui.Button(c, "↻").Width(24).Tooltip(s.tr("Reload kubeconfig contexts")).Clicked() {
				s.reloadContexts()
			}
			if ui.Button(c, "⋯").Width(24).Tooltip(s.tr("Manage clusters & kubeconfigs…")).Clicked() {
				s.openClusters()
			}
		})
		if s.catalogSearchOpen {
			ui.SearchField(c, &s.catalogQuery).FillWidth().Label(s.tr("Filter resources")).Placeholder(s.tr("Filter resources…"))
		}
		card := ui.Row(c).Gap(7).Padding(4, 6).Radius(6).Background(subtleSurface(t)).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Width(22).Height(22).Radius(5).AlignItems(ui.Center).Justify(ui.Center).
				Background(avatarBg).Shrink(0).Children(func() {
				ui.Text(c, clusterMonogram(ctx.Name)).FontSize(9.5).Bold().TextColor(avatarFg)
			})
			col := ui.Column(c).Gap(0).Grow(1)
			col.Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "●").FontSize(6.5).TextColor(dot)
					ui.Text(c, shortContextLabel(s.clusterDisplayName(ctx.Name))).FontSize(12.5).Bold().Grow(1).SingleLine()
				})
				if sub, subColor := s.contextSubline(t, ctx, health); sub != "" {
					ui.Text(c, sub).FontSize(10).TextColor(subColor).SingleLine()
				}
			})
			col.Tooltip(s.contextTooltip(ctx, health))
			if idx >= 0 {
				col.ContextMenu(func(m *ui.Menu) { s.contextMenu(m, idx) })
			}
		})
		_ = card
	})
}

func (s *State) clusterSwitchMenu(m *ui.Menu) {
	for i, ctx := range s.contexts {
		at := i
		name := ctx.Name
		s.checkItem(m, name, name == s.active, false, func(*ui.Context) {
			s.requestSwitchContext(at)
		})
	}
	m.Separator()
	if !s.isClusterPinned(s.active) && s.active != "" {
		active := s.active
		s.menuItem(m, "Pin "+active+" to Hotbar", false, 0, 0, func(*ui.Context) {
			s.pinCluster(active)
		})
	}
	s.menuItem(m, "Manage clusters & kubeconfigs…", false, 0, 0, func(*ui.Context) { s.openClusters() })
}

// clusterEmptyActions gives the user a direct way out when kubeconfig loading
// failed or yielded no contexts.
func (s *State) clusterEmptyActions(c *ui.Context) {
	ui.Row(c).Gap(6).Children(func() {
		if ui.Button(c, "Add…").Tooltip("Add a kubeconfig file").Clicked() {
			if s.pickPaths != nil {
				s.browseKubeconfig()
			} else {
				s.openClusters()
			}
		}
		if ui.Button(c, "Reload").Tooltip("Read kubeconfig again").Clicked() {
			s.reloadContexts()
		}
		if ui.Button(c, "Settings").Tooltip("Open kubeconfig settings").Clicked() {
			s.openSettings()
		}
	})
}

// contextMenu builds the right-click menu for a cluster in the sidebar.
func (s *State) contextMenu(m *ui.Menu, i int) {
	if i < 0 || i >= len(s.contexts) {
		return
	}
	ctx := s.contexts[i]
	active := ctx.Name == s.active
	if active && !s.disconnected && s.phase != phaseNoContext {
		s.menuItem(m, "Reconnect", false, 0, ui.KeyF5, func(c *ui.Context) { s.reconnect() })
		s.menuItem(m, "Disconnect", false, 0, 0, func(c *ui.Context) { s.disconnect() })
	} else {
		s.menuItem(m, "Connect", false, 0, 0, func(c *ui.Context) { s.requestSwitchContext(i) })
	}
	m.Separator()
	s.menuItem(m, "Copy context name", false, 0, 0, func(c *ui.Context) {
		c.WriteClipboard(ctx.Name)
		s.status = "copied " + ctx.Name
	})
	s.menuItem(m, "Copy server URL", ctx.Server == "", 0, 0, func(c *ui.Context) {
		c.WriteClipboard(ctx.Server)
		s.status = "copied " + ctx.Server
	})
	m.Separator()
	s.menuItem(m, s.tr("Cluster settings…"), false, 0, 0, func(c *ui.Context) { s.openClusterPrefs(ctx.Name) })
	s.menuItem(m, s.tr("Manage clusters & kubeconfigs…"), false, 0, 0, func(c *ui.Context) { s.openClusters() })
	s.menuItem(m, s.tr("Kubeconfig settings…"), false, ui.Ctrl, ui.KeyComma, func(c *ui.Context) { s.openSettings() })
}

// openClusters opens the Clusters & Kubeconfigs manager modal.
func (s *State) openClusters() {
	if s.modalOpen || s.editing || s.diffOpen || s.applyBusy || s.upgradeOpen || s.historyOpen {
		s.status = "finish the change this window shows first"
		return
	}
	s.clustersOpen = true
	s.clustersQuery = ""
}

// closeClusters closes the Clusters manager modal.
func (s *State) closeClusters() {
	s.clustersOpen = false
	s.clustersQuery = ""
}

// clustersPage draws the Lens-style Clusters & Kubeconfigs modal: search all
// contexts, inspect server & status, connect/reconnect/disconnect, and manage
// kubeconfig files in one place.
func (s *State) clustersPage(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Text(c, "Clusters").FontSize(16).Bold()
			summary := fmt.Sprintf("%d contexts", len(s.contexts))
			if s.active != "" {
				summary += " · active: " + s.active
			}
			ui.Text(c, summary).FontSize(11).TextColor(t.TextMuted)
		})
		if ui.Button(c, "Reload").Tooltip("Read kubeconfig contexts again").Clicked() {
			s.reloadContexts()
		}
	})
	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.SearchField(c, &s.clustersQuery).Label("Filter by context, cluster, or server…").Width(420).AutoFocus()
		if s.clustersQuery != "" {
			if ui.Button(c, "Clear").Clicked() {
				s.clustersQuery = ""
			}
		}
	})

	shown := s.filteredContextIndices(s.clustersQuery)
	ui.Scroll(c).MaxHeight(260).Children(func() {
		ui.Column(c).Gap(6).Width(560).Children(func() {
			if s.contextErr != "" {
				ui.Text(c, s.contextErr).FontSize(12).TextColor(t.Danger)
			}
			if len(shown) == 0 {
				ui.Text(c, "No contexts match this filter.").FontSize(12).TextColor(t.TextMuted).Padding(8, 0)
				return
			}
			for _, idx := range shown {
				s.clusterManagerCard(c, idx)
			}
		})
	})

	ui.Divider(c)
	ui.Scroll(c).MaxHeight(220).Children(func() {
		ui.Column(c).Gap(6).Width(560).Children(func() {
			s.kubeconfigSection(c)
		})
	})
	ui.Divider(c)
	ui.Row(c).Justify(ui.End).Children(func() {
		if ui.PrimaryButton(c, "Close").Clicked() {
			s.closeClusters()
		}
	})
}

// clusterManagerCard renders one context card inside the Clusters manager modal.
func (s *State) clusterManagerCard(c *ui.Context, i int) {
	t := c.Theme()
	ctx := s.contexts[i]
	active := ctx.Name == s.active
	health := s.contextHealth(ctx.Name)
	dot := s.contextDotColor(t, ctx.Name, health)
	avatarBg, avatarFg := s.clusterAvatarColorsFor(t, ctx.Name)
	border := t.Border
	bg := t.Background
	if active {
		border = t.Accent
		bg = tint(t.Surface, t.Accent, 0.08)
	}
	ui.Row(c).Gap(10).Padding(8, 10).Radius(6).Border(1, border).Background(bg).
		AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Row(c).Width(28).Height(28).Radius(6).AlignItems(ui.Center).Justify(ui.Center).
			Background(avatarBg).Shrink(0).Children(func() {
			ui.Text(c, clusterMonogram(s.clusterDisplayName(ctx.Name))).FontSize(10.5).Bold().TextColor(avatarFg)
		})
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "●").FontSize(8).TextColor(dot)
				ui.Text(c, ctx.Name).FontSize(13).Bold().SingleLine()
				if ctx.Current {
					ui.Text(c, "default").FontSize(9.5).TextColor(t.TextMuted).
						Padding(1, 5).Radius(4).Background(subtleSurface(t))
				}
				if label := s.contextStateLabel(ctx.Name, health); label != "" {
					ui.Text(c, label).FontSize(9.5).TextColor(dot).
						Padding(1, 5).Radius(4).Background(dot.Alpha(0.12))
				}
			})
			meta := ctx.Cluster
			if ctx.Server != "" {
				if meta != "" && meta != ctx.Name {
					meta += " · " + ctx.Server
				} else {
					meta = ctx.Server
				}
			}
			if meta != "" {
				ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
			if health.phase == phaseError && health.err != "" {
				ui.Text(c, health.err).FontSize(10.5).TextColor(t.Danger).SingleLine()
			}
		})
		ui.Row(c).Gap(6).Shrink(0).Children(func() {
			if ui.Button(c, s.tr("Settings")).Tooltip(s.tr("Per-cluster settings (alias, Prometheus, namespaces, TLS)")).Clicked() {
				s.closeClusters()
				s.openClusterPrefs(ctx.Name)
			}
			if s.isClusterPinned(ctx.Name) {
				pinBtn := ui.Button(c, "Pinned").Tooltip("Remove cluster from Hotbar")
				if len(s.hotbar) <= 1 {
					pinBtn.Disabled(true)
				}
				if pinBtn.Clicked() {
					s.unpinCluster(ctx.Name)
				}
			} else {
				if ui.Button(c, "Pin").Tooltip("Pin cluster to left Hotbar").Clicked() {
					s.pinCluster(ctx.Name)
				}
			}
			if active && !s.disconnected && s.phase != phaseNoContext {
				if ui.Button(c, "Reconnect").Clicked() {
					s.closeClusters()
					s.reconnect()
				}
				if ui.Button(c, "Disconnect").Clicked() {
					s.disconnect()
				}
			} else {
				if ui.PrimaryButton(c, "Connect").Clicked() {
					s.closeClusters()
					s.requestSwitchContext(i)
				}
			}
		})
	})
}

// filteredContextIndices returns indices into s.contexts matching query across
// context name, cluster name and server URL.
func (s *State) filteredContextIndices(query string) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]int, 0, len(s.contexts))
	for i, ctx := range s.contexts {
		if q == "" ||
			strings.Contains(strings.ToLower(ctx.Name), q) ||
			strings.Contains(strings.ToLower(ctx.Cluster), q) ||
			strings.Contains(strings.ToLower(ctx.Server), q) {
			out = append(out, i)
		}
	}
	return out
}

// syncContextIndex aligns contextIdx with s.active.
func (s *State) syncContextIndex() {
	s.contextIdx, s.lastContext = -1, -1
	for i, ctx := range s.contexts {
		if ctx.Name == s.active {
			s.contextIdx, s.lastContext = i, i
			break
		}
	}
}

// reloadContexts re-reads the kubeconfig files while preserving the active
// context when it is still listed.
func (s *State) reloadContexts() {
	if s.loader == nil {
		return
	}
	prev := s.active
	wasLive := !s.disconnected && s.phase != phaseNoContext
	s.reload(s.loader)
	if s.contextErr != "" || len(s.contexts) == 0 {
		return
	}
	kept := false
	for _, ctx := range s.contexts {
		if ctx.Name == prev {
			s.active = ctx.Name
			s.syncContextIndex()
			kept = true
			if wasLive && s.phase == phaseNoContext {
				s.connect(s.active)
			} else {
				s.status = fmt.Sprintf("reloaded %d contexts", len(s.contexts))
			}
			break
		}
	}
	if !kept && len(s.contexts) > 0 {
		s.connect(s.active)
	}
}

// disconnect closes the active cluster's watches, dock sessions and rows while
// keeping the context selected so the user can reconnect anytime.
func (s *State) disconnect() {
	if s.active == "" {
		return
	}
	s.gen++
	if s.src != nil {
		s.src.Close()
		s.src = nil
	}
	s.closeAllTabs()
	s.forgetMetrics()
	s.cluster = clusterMetrics{}
	for _, v := range s.views {
		v.clearRows()
	}
	for i := range s.panes {
		for _, v := range s.panes[i].views {
			v.clearRows()
		}
	}
	s.phase = phaseNoContext
	s.disconnected = true
	s.connErr = ""
	if s.clusterStatus != nil {
		s.clusterStatus[s.active] = clusterHealth{phase: phaseNoContext}
	}
	s.status = "disconnected from " + s.active
}

// hasActiveSessions reports whether the dock holds a running terminal, attach
// stream, or listening port-forward that switching clusters would close.
func (s *State) hasActiveSessions() bool {
	for _, tab := range s.tabs {
		switch t := tab.(type) {
		case *termTab:
			if !t.ended && !t.detached && (t.opening || t.session != nil) {
				return true
			}
		case *forwardTab:
			for _, sess := range t.sessions {
				if sess.forward != nil && !sess.ended && !sess.stopped {
					return true
				}
			}
		}
	}
	return false
}

// requestSwitchContext switches to context i, asking for confirmation first if
// the current cluster still has an active terminal or port-forward in the dock.
func (s *State) requestSwitchContext(i int) {
	if i < 0 || i >= len(s.contexts) {
		return
	}
	target := s.contexts[i].Name
	if target == s.active {
		if s.disconnected || s.phase == phaseError {
			s.connect(target)
		}
		return
	}
	if s.hasActiveSessions() {
		s.switchTarget = i
		s.target = actionTarget{Kind: "Cluster", Name: target}
		s.actionErr = ""
		s.confirm, s.modalOpen = confirmSwitchCluster, true
		return
	}
	s.activate(i)
}

// confirmSwitch runs the confirmed cluster switch.
func (s *State) confirmSwitch() {
	idx := s.switchTarget
	s.closeDialog()
	s.activate(idx)
}

// contextHealth returns the latest known phase and error for contextName.
func (s *State) contextHealth(contextName string) clusterHealth {
	if contextName == s.active {
		if s.disconnected {
			return clusterHealth{phase: phaseNoContext}
		}
		return clusterHealth{phase: s.phase, err: s.connErr}
	}
	if s.clusterStatus != nil {
		if h, ok := s.clusterStatus[contextName]; ok {
			return h
		}
	}
	return clusterHealth{phase: phaseNoContext}
}

// contextDotColor picks the status dot colour for a context.
func (s *State) contextDotColor(t *ui.Theme, contextName string, h clusterHealth) ui.Color {
	switch h.phase {
	case phaseLive:
		return t.Success
	case phaseConnecting:
		return t.Warning
	case phaseError:
		return t.Danger
	default:
		if contextName == s.active {
			return t.TextMuted
		}
		return t.TextMuted.Alpha(0.45)
	}
}

// contextStateLabel returns a concise state label for the Clusters manager modal.
func (s *State) contextStateLabel(contextName string, h clusterHealth) string {
	switch h.phase {
	case phaseLive:
		if contextName == s.active && !s.synced() {
			return "syncing"
		}
		return "live"
	case phaseConnecting:
		return "connecting"
	case phaseError:
		return "unreachable"
	default:
		if contextName == s.active && s.disconnected {
			return "disconnected"
		}
		return ""
	}
}

// contextSubline returns the secondary text under a context name in the sidebar.
func (s *State) contextSubline(t *ui.Theme, ctx kube.Context, h clusterHealth) (string, ui.Color) {
	if ctx.Name == s.active && s.disconnected {
		return "disconnected", t.TextMuted
	}
	if h.phase == phaseError {
		if host := shortServer(ctx.Server); host != "" {
			return "unreachable · " + host, t.Danger
		}
		return "unreachable", t.Danger
	}
	if ctx.Name == s.active && h.phase == phaseConnecting {
		return "connecting…", t.Warning
	}
	if host := shortServer(ctx.Server); host != "" {
		return host, t.TextMuted
	}
	return "", t.TextMuted
}

// contextTooltip formats the full hover tooltip for a cluster row.
func (s *State) contextTooltip(ctx kube.Context, h clusterHealth) string {
	var b strings.Builder
	b.WriteString(ctx.Name)
	if ctx.Cluster != "" && ctx.Cluster != ctx.Name {
		b.WriteString("\nCluster: ")
		b.WriteString(ctx.Cluster)
	}
	if ctx.Server != "" {
		b.WriteString("\nServer: ")
		b.WriteString(ctx.Server)
	}
	if label := s.contextStateLabel(ctx.Name, h); label != "" {
		b.WriteString("\nStatus: ")
		b.WriteString(label)
	}
	if h.phase == phaseError && h.err != "" {
		b.WriteString("\nError: ")
		b.WriteString(h.err)
	}
	return b.String()
}

// shortServer strips the URL scheme and trailing slash so an API server host
// stays readable inside the 240px sidebar.
func shortServer(server string) string {
	s := strings.TrimSpace(server)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimRight(s, "/")
	return s
}

// clusterMonogram returns up to two uppercase initials for a Lens-style cluster
// avatar badge (e.g. "docker-desktop" -> "DD", "prod" -> "PR").
func clusterMonogram(name string) string {
	parts := strings.FieldsFunc(strings.TrimSpace(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(parts) >= 2 {
		a := []rune(parts[0])
		b := []rune(parts[len(parts)-1])
		return strings.ToUpper(string([]rune{a[0], b[0]}))
	}
	runes := []rune(strings.TrimSpace(name))
	if len(runes) >= 2 {
		return strings.ToUpper(string(runes[:2]))
	}
	if len(runes) == 1 {
		return strings.ToUpper(string(runes))
	}
	return "?"
}

// clusterAvatarColors deterministically picks a subtle tinted badge background
// and readable foreground from the active theme for a context name.
func clusterAvatarColors(t *ui.Theme, name string) (ui.Color, ui.Color) {
	palette := []ui.Color{t.Accent, t.Success, t.Warning, t.Danger}
	var sum uint32
	for _, r := range name {
		sum = sum*31 + uint32(r)
	}
	base := palette[int(sum)%len(palette)]
	return tint(t.Surface, base, 0.18), base
}
