package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// catalog lists the cluster navigation items in Lens 2024 order: direct
// top-level items (Overview, Applications, Cluster metrics, Nodes at top;
// Namespaces, Events below Storage), collapsible sections (Workloads, Config,
// Network, Gateway API when the cluster serves it, Storage, Device Resources
// when the cluster serves stable DRA, Helm, Access Control), and discovered
// CRD API groups under Custom Resources.
func (s *State) catalog(c *ui.Context) {
	t := c.Theme()
	q := strings.ToLower(strings.TrimSpace(s.catalogQuery))
	if q != "" {
		s.filteredCatalog(c, q)
		return
	}
	focusGroup := 0
	for i := range s.groups {
		for _, k := range s.groups[i].kinds {
			if k.Name == s.kind {
				focusGroup = i
				break
			}
		}
	}
	var dynamicIndices []int
	for i := range s.groups {
		if s.groups[i].dynamic {
			dynamicIndices = append(dynamicIndices, i)
			continue
		}
		s.renderCatalogGroup(c, i, focusGroup, 12)
	}
	if len(dynamicIndices) == 0 {
		return
	}
	open := s.groupOpen("Custom Resources") || s.catalogWalk
	title := "CUSTOM RESOURCES"
	header := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).
		Padding(9, 12, 3, 12).
		Label(title).
		OnClick(func() { s.toggleGroup("Custom Resources") })
	header.Children(func() {
		chevron := "▶"
		if open {
			chevron = "▼"
		}
		ui.Text(c, chevron).FontSize(8).TextColor(t.TextMuted)
		ui.Icon(c, catalogGroupIcon("Custom Resources")).Size(13, 13).TextColor(t.TextMuted)
		ui.Text(c, s.trGroup(title)).FontSize(10).Bold().LetterSpacing(0.9).TextColor(t.TextMuted)
	})
	if !open {
		return
	}
	for _, i := range dynamicIndices {
		s.renderCatalogGroup(c, i, focusGroup, 20)
	}
}

func (s *State) filteredCatalog(c *ui.Context, q string) {
	t := c.Theme()
	shown := 0
	for i := range s.groups {
		group := &s.groups[i]
		groupMatch := !group.direct && strings.Contains(strings.ToLower(group.name), q)
		var matched []int
		for j, k := range group.kinds {
			if groupMatch || strings.Contains(strings.ToLower(k.DisplayName()), q) ||
				strings.Contains(strings.ToLower(k.Name), q) {
				matched = append(matched, j)
			}
		}
		if len(matched) == 0 {
			continue
		}
		shown++
		if !group.direct {
			title := strings.ToUpper(group.name)
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Padding(9, 12, 3, 12).Children(func() {
				ui.Text(c, "▼").FontSize(8).TextColor(t.TextMuted)
				ui.Icon(c, catalogGroupIcon(group.name)).Size(13, 13).TextColor(t.TextMuted)
				ui.Text(c, s.trGroup(title)).FontSize(10).Bold().LetterSpacing(0.9).TextColor(t.TextMuted)
			})
		}
		for _, j := range matched {
			kind := group.kinds[j]
			pad := float32(12)
			if !group.direct {
				pad = 22
			}
			chosen := kind.Name == s.kind
			row := ui.Row(c).FillWidth().Height(t.Space(8)).AlignItems(ui.Center)
			if chosen {
				row = row.Background(selectedSurface(t))
			}
			row.Children(func() {
				if chosen {
					ui.Box(c).Width(2).FillHeight().Background(t.Accent)
				}
				if icon := catalogKindIcon(kind); icon != nil {
					ui.Box(c).Padding(0, 0, 0, pad).Children(func() {
						ui.Icon(c, icon).Size(14, 14).TextColor(t.TextMuted)
					})
					pad = 8
				}
				text := ui.Text(c, s.trKind(kind.DisplayName())).FontSize(13).Padding(0, 12, 0, pad).SingleLine()
				if chosen {
					text.Bold().TextColor(t.Accent)
				}
			})
			if row.Clicked() {
				s.openView(kind.Name, s.nsValue)
			}
		}
	}
	if shown == 0 {
		ui.Text(c, s.tr("No matching resources")).FontSize(11.5).TextColor(t.TextMuted).Padding(12, 14)
	}
}

func (s *State) renderCatalogGroup(c *ui.Context, i, focusGroup int, indent float32) {
	t := c.Theme()
	group := &s.groups[i]
	if !group.direct {
		open := s.groupOpen(group.name) || s.catalogWalk
		title := strings.ToUpper(group.name)
		header := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).
			Padding(9, 12, 3, indent).
			Label(title).
			OnClick(func() { s.toggleGroup(group.name) })
		header.Children(func() {
			chevron := "▶"
			if open {
				chevron = "▼"
			}
			ui.Text(c, chevron).FontSize(8).TextColor(t.TextMuted)
			ui.Icon(c, catalogGroupIcon(group.name)).Size(13, 13).TextColor(t.TextMuted)
			ui.Text(c, s.trGroup(title)).FontSize(10).Bold().LetterSpacing(0.9).TextColor(t.TextMuted)
		})
		if !open {
			return
		}
	}
	rowPad := indent
	if !group.direct {
		rowPad = indent + 10
	}
	list := ui.List(c, &group.list, len(group.kinds), func(j int) { s.kindRow(c, group, j, rowPad) })
	if i == focusGroup && s.focusCatalog {
		// Ctrl+T put the keyboard here: an arrow or a click then opens
		// the kind it lands on in a tab of its own.
		list.Focus()
		s.focusCatalog = false
	}
	// A click on a row leaves the click to the list, which writes the
	// choice into idx; the view opens the kind it chose in a tab of its own
	// here, as the catalog does.
	if group.idx != group.last {
		group.last = group.idx
		s.catalogWalk = false
		s.openView(group.kinds[group.idx].Name, s.nsValue)
	}
}

// groupOpen reports whether a catalog heading is open. A heading nothing says
// is open starts folded: the catalog is long.
func (s *State) groupOpen(name string) bool {
	return s.expanded[name]
}

// toggleGroup opens or folds a catalog heading, and keeps it that way.
func (s *State) toggleGroup(name string) {
	if s.expanded == nil {
		s.expanded = map[string]bool{}
	}
	s.expanded[name] = !s.expanded[name]
	s.persist()
}

// kindRow shows one kind of the catalog, the chosen one in a heavier weight.
func (s *State) kindRow(c *ui.Context, group *kindGroup, j int, leftPad float32) {
	if j < 0 || j >= len(group.kinds) {
		return
	}
	kind := group.kinds[j]
	chosen := kind.Name == s.kind
	t := c.Theme()
	row := ui.Row(c).FillWidth().Height(t.Space(8)).AlignItems(ui.Center)
	if chosen {
		row = row.Background(selectedSurface(t))
	}
	row.Children(func() {
		if chosen {
			ui.Box(c).Width(2).FillHeight().Background(t.Accent)
		}
		pad := leftPad
		if icon := catalogKindIcon(kind); icon != nil {
			iconColor := t.TextMuted
			if chosen {
				iconColor = t.Accent
			}
			ui.Box(c).Padding(0, 0, 0, leftPad).Children(func() {
				ui.Icon(c, icon).Size(14, 14).TextColor(iconColor)
			})
			pad = 8
		}
		text := ui.Text(c, s.trKind(kind.DisplayName())).FontSize(13).Padding(0, 12, 0, pad).SingleLine()
		if chosen {
			text.Bold().TextColor(t.Accent)
		}
		// The kind's own menu: opening it in a tab.
		text.ContextMenu(func(m *ui.Menu) { s.kindMenu(m, group, j) })
	})
}
