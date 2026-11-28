package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/store"
)

const (
	hotbarRailWidth  float32 = 56
	catalogWidth     float32 = 220
	hotbarDefaultCap         = 5
)

// hotbarDrag carries the index of a cluster tile being dragged within the left
// Cluster Hotbar rail.
type hotbarDrag int

// ensureHotbar prunes contexts no longer in kubeconfig and seeds the Hotbar
// with the active cluster (plus the first few contexts) on first run or reset.
func (s *State) ensureHotbar() {
	if len(s.contexts) == 0 {
		s.hotbar = nil
		return
	}
	known := make(map[string]bool, len(s.contexts))
	for _, ctx := range s.contexts {
		known[ctx.Name] = true
	}
	cleaned := make([]string, 0, len(s.hotbar))
	seen := make(map[string]bool, len(s.hotbar))
	for _, name := range s.hotbar {
		if known[name] && !seen[name] {
			seen[name] = true
			cleaned = append(cleaned, name)
		}
	}
	if len(cleaned) == 0 {
		if s.active != "" && known[s.active] {
			cleaned = append(cleaned, s.active)
			seen[s.active] = true
		}
		for _, ctx := range s.contexts {
			if len(cleaned) >= hotbarDefaultCap {
				break
			}
			if !seen[ctx.Name] {
				seen[ctx.Name] = true
				cleaned = append(cleaned, ctx.Name)
			}
		}
	}
	s.hotbar = cleaned
}

func (s *State) isClusterPinned(name string) bool {
	return slices.Contains(s.hotbar, name)
}

func (s *State) pinCluster(name string) {
	if name == "" || s.isClusterPinned(name) {
		return
	}
	if _, ok := s.contextIndex(name); !ok {
		return
	}
	s.hotbar = append(slices.Clone(s.hotbar), name)
	s.status = "pinned cluster " + name + " to hotbar"
	s.persist()
}

func (s *State) unpinCluster(name string) {
	i := slices.Index(s.hotbar, name)
	if i < 0 {
		return
	}
	s.hotbar = append(slices.Clone(s.hotbar[:i]), s.hotbar[i+1:]...)
	s.status = "removed " + name + " from hotbar"
	s.persist()
}

func (s *State) dragHotbarCluster(from, to int) {
	n := len(s.hotbar)
	if from < 0 || from >= n || from == to || from+1 == to {
		return
	}
	moved := s.hotbar[from]
	rest := make([]string, 0, n-1)
	rest = append(rest, s.hotbar[:from]...)
	rest = append(rest, s.hotbar[from+1:]...)
	if to > n {
		to = n
	}
	at := to
	if from < to {
		at = to - 1
	}
	if at < 0 {
		at = 0
	}
	if at > len(rest) {
		at = len(rest)
	}
	out := make([]string, 0, n)
	out = append(out, rest[:at]...)
	out = append(out, moved)
	out = append(out, rest[at:]...)
	s.hotbar = out
	s.status = "moved " + moved + " to slot " + strconv.Itoa(at+1)
	s.persist()
	s.requestFrame()
}

func (s *State) moveActiveCluster(delta int) {
	if s.active == "" {
		return
	}
	from := slices.Index(s.hotbar, s.active)
	if from < 0 {
		s.status = s.active + " is not pinned to the hotbar"
		return
	}
	to := from + delta
	if to < 0 || to >= len(s.hotbar) {
		if delta < 0 {
			s.status = "already the first cluster in hotbar"
		} else {
			s.status = "already the last cluster in hotbar"
		}
		return
	}
	next := slices.Clone(s.hotbar)
	next[from], next[to] = next[to], next[from]
	s.hotbar = next
	s.status = "moved " + s.active + " to slot " + strconv.Itoa(to+1)
	s.persist()
	s.requestFrame()
}

// hotbarRail renders the leftmost Lens-style vertical cluster Hotbar rail.
// Only Kubernetes clusters may be pinned here; resource browsing lives in the
// adjacent Catalog sidebar.
func (s *State) hotbarRail(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(hotbarRailWidth).Shrink(0).FillHeight().Background(subtleSurface(t)).
		Padding(8, 0, 8, 0).AlignItems(ui.Center).Gap(6).Children(func() {
		if ui.Button(c, "⊞").Width(38).Tooltip(s.tr("Manage all clusters & kubeconfigs")).Clicked() {
			s.openClusters()
		}
		ui.MenuButton(c, hotbarProfileShort(s.currentHotbarName()), func(m *ui.Menu) { s.hotbarProfilesMenu(m) }).
			Width(42).Tooltip(s.tr("Switch or manage Hotbar groups") + ": " + s.currentHotbarName())
		ui.Divider(c)
		ui.Scroll(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				if len(s.hotbar) == 0 {
					ui.Text(c, "—").FontSize(12).TextColor(t.TextMuted.Alpha(0.5)).Padding(8, 0)
					return
				}
				for i, name := range s.hotbar {
					s.hotbarClusterTile(c, i, name)
				}
				tail := ui.Row(c).Height(10).FillWidth().Tooltip("Drag a cluster here to move it last")
				if _, ok := ui.DragOver[hotbarDrag](tail); ok {
					tail.DrawOver(func(p *ui.Painter, r ui.Rect) {
						p.Fill(ui.Rect{X: r.X + 8, Y: r.Y, W: r.W - 16, H: 2}, t.Accent, 1)
					})
				}
				if from, ok := ui.Drop[hotbarDrag](tail); ok {
					s.dragHotbarCluster(int(from), len(s.hotbar))
				}
			})
		})
		ui.Divider(c)
		ui.MenuButton(c, "+", func(m *ui.Menu) { s.hotbarAddMenu(m) }).
			Width(38).Tooltip(s.tr("Pin a cluster to Hotbar"))
	})
}

func (s *State) hotbarClusterTile(c *ui.Context, i int, name string) {
	t := c.Theme()
	idx, known := s.contextIndex(name)
	var ctx kube.Context
	if known {
		ctx = s.contexts[idx]
	} else {
		ctx = kube.Context{Name: name}
		idx = -1
	}
	active := name == s.active
	health := s.contextHealth(name)
	dot := s.contextDotColor(t, name, health)
	avatarBg, avatarFg := s.clusterAvatarColorsFor(t, name)
	borderColor := t.Border
	if active {
		borderColor = t.Accent
	}

	slot := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Padding(1, 6, 1, 0).Children(func() {
		bar := ui.Box(c).Width(3).Height(28).Radius(2)
		if active {
			bar.Background(t.Accent)
		}
		tile := ui.Column(c).Width(40).Height(40).Radius(9).Border(1.5, borderColor).
			Background(avatarBg).AlignItems(ui.Center).Justify(ui.Center).Gap(1).Children(func() {
			s.clusterBadgeMark(c, name, avatarFg, 11, 16)
			ui.Text(c, "●").FontSize(6).TextColor(dot)
		})
		tile.Tooltip(s.contextTooltip(ctx, health))
	})

	slot.ContextMenu(func(m *ui.Menu) { s.hotbarClusterMenu(m, idx, name) })
	if from, ok := ui.DragOver[hotbarDrag](slot); ok && int(from) != i && int(from) != i+1 {
		slot.DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X + 6, Y: r.Y, W: r.W - 12, H: 2}, t.Accent, 1)
		})
	}
	if from, ok := ui.Drop[hotbarDrag](slot); ok {
		s.dragHotbarCluster(int(from), i)
	}
	slot.Drag(hotbarDrag(i))
	if slot.Clicked() && idx >= 0 {
		s.requestSwitchContext(idx)
	}
}

func (s *State) hotbarClusterMenu(m *ui.Menu, idx int, name string) {
	active := name == s.active
	if active && !s.disconnected && s.phase != phaseNoContext {
		s.menuItem(m, s.tr("Reconnect"), false, 0, ui.KeyF5, func(*ui.Context) { s.reconnect() })
		s.menuItem(m, s.tr("Disconnect"), false, 0, 0, func(*ui.Context) { s.disconnect() })
	} else if idx >= 0 {
		s.menuItem(m, s.tr("Connect"), false, 0, 0, func(*ui.Context) { s.requestSwitchContext(idx) })
	}
	m.Separator()
	s.menuItem(m, s.tr("Copy context name"), false, 0, 0, func(c *ui.Context) {
		c.WriteClipboard(name)
		s.status = "copied " + name
	})
	if idx >= 0 && s.contexts[idx].Server != "" {
		server := s.contexts[idx].Server
		s.menuItem(m, s.tr("Copy server URL"), false, 0, 0, func(c *ui.Context) {
			c.WriteClipboard(server)
			s.status = "copied " + server
		})
	}
	m.Separator()
	curColor := strings.ToLower(strings.TrimSpace(s.clusterPref(name).Color))
	m.Submenu(s.tr("Badge color"), func(sub *ui.Menu) {
		for _, choice := range clusterBadgeColorChoices {
			ch := choice
			on := strings.EqualFold(curColor, ch.val) || (ch.val == "" && curColor == "")
			s.checkItem(sub, s.tr(ch.label), on, false, func(*ui.Context) {
				s.setClusterBadgeColor(name, ch.val)
			})
		}
		sub.Separator()
		s.menuItem(sub, s.tr("Random"), false, 0, 0, func(*ui.Context) {
			s.randomizeClusterBadgeColor(name)
		})
	})
	curEmoji := clusterBadgeEmoji(s.clusterPref(name).Icon)
	m.Submenu(s.tr("Badge emoji"), func(sub *ui.Menu) {
		for _, choice := range clusterBadgeIconChoices {
			ch := choice
			on := ch.val == curEmoji || (ch.val == "" && curEmoji == "")
			label := ch.label
			if ch.val == "" {
				label = s.tr(ch.label)
			}
			s.checkItem(sub, label, on, false, func(*ui.Context) {
				s.setClusterBadgeIcon(name, ch.val)
			})
		}
		sub.Separator()
		s.menuItem(sub, s.tr("Random"), false, 0, 0, func(*ui.Context) {
			s.randomizeClusterBadgeIcon(name)
		})
	})
	m.Separator()
	s.menuItem(m, s.tr("Remove from Hotbar"), len(s.hotbar) <= 1, 0, 0, func(*ui.Context) {
		s.unpinCluster(name)
	})
	s.menuItem(m, s.tr("Cluster settings…"), false, 0, 0, func(*ui.Context) { s.openClusterPrefs(name) })
	s.menuItem(m, s.tr("Manage clusters…"), false, 0, 0, func(*ui.Context) { s.openClusters() })
}

func (s *State) hotbarAddMenu(m *ui.Menu) {
	unpinned := 0
	for _, ctx := range s.contexts {
		if s.isClusterPinned(ctx.Name) {
			continue
		}
		unpinned++
		name := ctx.Name
		s.menuItem(m, s.tr("Pin ")+name, false, 0, 0, func(*ui.Context) {
			s.pinCluster(name)
			if idx, ok := s.contextIndex(name); ok {
				s.requestSwitchContext(idx)
			}
		})
	}
	if unpinned == 0 {
		s.menuItem(m, s.tr("All kubeconfig clusters are pinned"), true, 0, 0, nil)
	}
	m.Separator()
	if s.pickPaths != nil {
		s.menuItem(m, s.tr("Add kubeconfig file…"), false, 0, 0, func(*ui.Context) { s.browseKubeconfig() })
	}
	s.menuItem(m, s.tr("Manage clusters & kubeconfigs…"), false, 0, 0, func(*ui.Context) { s.openClusters() })
}

func (s *State) hotbarTooltipSummary() string {
	return fmt.Sprintf("%d clusters pinned", len(s.hotbar))
}

func shortContextLabel(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "no cluster"
	}
	return name
}

func hotbarProfileShort(name string) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) == 0 {
		return "Def"
	}
	if len(r) > 4 {
		return string(r[:4])
	}
	return string(r)
}

func (s *State) currentHotbarName() string {
	if strings.TrimSpace(s.activeHotbar) != "" {
		return s.activeHotbar
	}
	if len(s.hotbarProfiles) > 0 {
		return s.hotbarProfiles[0].Name
	}
	return "Default"
}

func (s *State) ensureHotbarProfiles() {
	if len(s.hotbarProfiles) == 0 {
		s.hotbarProfiles = []store.HotbarProfile{{Name: "Default", Clusters: slices.Clone(s.hotbar)}}
		s.activeHotbar = "Default"
		return
	}
	if s.activeHotbar == "" {
		s.activeHotbar = s.hotbarProfiles[0].Name
	}
}

func (s *State) syncHotbarProfileOnLoad() {
	if len(s.hotbarProfiles) == 0 {
		s.hotbarProfiles = []store.HotbarProfile{{Name: "Default", Clusters: slices.Clone(s.hotbar)}}
		s.activeHotbar = "Default"
		return
	}
	if s.activeHotbar == "" {
		s.activeHotbar = s.hotbarProfiles[0].Name
	}
	// Migrate legacy config where Default profile was persisted empty alongside HotbarClusters.
	if len(s.hotbarProfiles) == 1 && s.hotbarProfiles[0].Name == "Default" && len(s.hotbarProfiles[0].Clusters) == 0 && len(s.hotbar) > 0 {
		s.hotbarProfiles[0].Clusters = slices.Clone(s.hotbar)
		return
	}
	for _, p := range s.hotbarProfiles {
		if p.Name == s.activeHotbar {
			s.hotbar = slices.Clone(p.Clusters)
			return
		}
	}
	s.activeHotbar = s.hotbarProfiles[0].Name
	s.hotbar = slices.Clone(s.hotbarProfiles[0].Clusters)
}

func (s *State) syncActiveHotbarToProfiles() {
	s.ensureHotbarProfiles()
	name := s.currentHotbarName()
	for i := range s.hotbarProfiles {
		if s.hotbarProfiles[i].Name == name {
			s.hotbarProfiles[i].Clusters = slices.Clone(s.hotbar)
			return
		}
	}
	s.hotbarProfiles = append(s.hotbarProfiles, store.HotbarProfile{Name: name, Clusters: slices.Clone(s.hotbar)})
}

func (s *State) switchHotbarProfile(name string) {
	s.syncActiveHotbarToProfiles()
	for _, p := range s.hotbarProfiles {
		if p.Name == name {
			s.activeHotbar = name
			s.hotbar = slices.Clone(p.Clusters)
			s.ensureHotbar()
			s.status = "switched Hotbar to " + name
			s.persist()
			return
		}
	}
}

func (s *State) createHotbarProfile(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	s.syncActiveHotbarToProfiles()
	for _, p := range s.hotbarProfiles {
		if strings.EqualFold(p.Name, name) {
			s.switchHotbarProfile(p.Name)
			return
		}
	}
	var initial []string
	if s.active != "" {
		initial = []string{s.active}
	}
	s.hotbarProfiles = append(s.hotbarProfiles, store.HotbarProfile{Name: name, Clusters: initial})
	s.activeHotbar = name
	s.hotbar = initial
	s.ensureHotbar()
	s.status = "created Hotbar group " + name
	s.persist()
}

func (s *State) deleteHotbarProfile(name string) {
	if len(s.hotbarProfiles) <= 1 {
		return
	}
	for i, p := range s.hotbarProfiles {
		if p.Name == name {
			s.hotbarProfiles = append(s.hotbarProfiles[:i], s.hotbarProfiles[i+1:]...)
			if s.activeHotbar == name {
				s.activeHotbar = s.hotbarProfiles[0].Name
				s.hotbar = slices.Clone(s.hotbarProfiles[0].Clusters)
				s.ensureHotbar()
			}
			s.status = "deleted Hotbar group " + name
			s.persist()
			return
		}
	}
}

func (s *State) hotbarProfilesMenu(m *ui.Menu) {
	s.ensureHotbarProfiles()
	cur := s.currentHotbarName()
	for _, p := range s.hotbarProfiles {
		name := p.Name
		s.checkItem(m, name, name == cur, false, func(*ui.Context) {
			s.switchHotbarProfile(name)
		})
	}
	m.Separator()
	s.menuItem(m, s.tr("New Hotbar group…"), false, 0, 0, func(*ui.Context) {
		s.hotbarProfileNew = ""
		s.hotbarProfileOpen = true
	})
	if len(s.hotbarProfiles) > 1 {
		s.menuItem(m, s.tr("Delete")+" "+cur, false, 0, 0, func(*ui.Context) {
			s.deleteHotbarProfile(cur)
		})
	}
}

func (s *State) hotbarProfileModal(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, s.tr("New Hotbar group")).FontSize(16).Bold()
	ui.Text(c, s.tr("Group clusters by environment or team and switch from the Hotbar rail.")).
		FontSize(11).TextColor(t.TextMuted).MaxWidth(420)
	ui.Divider(c)
	field := ui.TextInput(c, &s.hotbarProfileNew).AutoFocus().Label(s.tr("Group name")).Placeholder("Production").Width(320)
	if field.Submitted() && strings.TrimSpace(s.hotbarProfileNew) != "" {
		s.createHotbarProfile(s.hotbarProfileNew)
		s.hotbarProfileOpen = false
		return
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, s.tr("Cancel")).Clicked() {
			s.hotbarProfileOpen = false
		}
		if ui.PrimaryButton(c, s.tr("Create")).Clicked() {
			s.createHotbarProfile(s.hotbarProfileNew)
			s.hotbarProfileOpen = false
		}
	})
}
