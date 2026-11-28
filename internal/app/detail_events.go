package app

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// detailAllowsEvents reports whether the object shown in the detail panel has
// Kubernetes events of its own to filter and show.
func (s *State) detailAllowsEvents() bool {
	if s.detail == nil || s.kind == kindHelm || s.kind == kindApplications || s.kind == kube.KindEvents {
		return false
	}
	return s.detail.Kind != "Event" && s.detail.Kind != "Helm release" && s.detail.Kind != "Application"
}

// detailLinks draws clickable links to related Kubernetes objects (node, owner
// controller, backend service, PVC) inside the detail Overview.
func (s *State) detailLinks(c *ui.Context, links []model.Link) {
	t := c.Theme()
	ui.Column(c).Gap(4).Children(func() {
		for _, link := range links {
			l := link
			row := ui.Row(c).Gap(8).Padding(5, 8).Radius(5).Background(subtleSurface(t)).
				AlignItems(ui.Center).FillWidth().
				Tooltip("Open " + l.Kind + " " + l.Name)
			row.Children(func() {
				ui.Text(c, l.Label).FontSize(11).TextColor(t.TextMuted).Width(110).Shrink(0).SingleLine()
				target := l.Name
				if l.Kind != "" {
					target = l.Kind + "/" + l.Name
				}
				ui.Text(c, target).FontSize(11.5).TextColor(t.Accent).Grow(1).SingleLine()
				ui.Text(c, "→").FontSize(11).TextColor(t.TextMuted)
			})
			if row.Clicked() {
				s.openLinkedObject(l)
			}
		}
	})
}

// detailEventsTab draws the Kubernetes events targeting the object open in the
// detail panel, sourced from the connection's LRU watch pool.
func (s *State) detailEventsTab(c *ui.Context) {
	detail := s.detail
	if detail == nil {
		return
	}
	if s.src == nil || s.phase != phaseLive {
		s.note(c, "No live cluster", "Connect to a cluster to read events for "+detail.Name+".")
		return
	}
	ns := detail.Namespace
	if !s.src.Warm(kube.KindEvents, ns) {
		s.note(c, "Events unavailable", "This cluster connection does not list Kubernetes events.")
		return
	}
	rows, changed := s.src.TakeOf(kube.KindEvents, ns)
	key := detail.Kind + "/" + detail.Namespace + "/" + detail.Name
	if changed || s.detailEventsFor != key {
		s.detailEvents = filterObjectEvents(rows, detail)
		s.detailEventsFor = key
	}
	if len(s.detailEvents) == 0 {
		s.note(c, "No events for "+detail.Name, "Kubernetes retains events for an hour by default.")
		return
	}
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 14).Gap(8).Children(func() {
			for _, ev := range s.detailEvents {
				s.detailEventCard(c, ev)
			}
		})
	})
}

// detailEventCard renders one event card in the detail panel's Events tab.
func (s *State) detailEventCard(c *ui.Context, ev model.Row) {
	t := c.Theme()
	evType := ev.Value(model.KeyStatus)
	if evType == "" {
		evType = ev.Status
	}
	reason := ev.Value(model.KeyReason)
	if reason == "" {
		reason = evType
	}
	count := ev.Value(model.KeyCount)
	age := ev.Value(model.KeyAge)
	msg := ev.Value(model.KeyMessage)
	dot := statusColor(t, evType)
	ui.Column(c).Gap(3).Padding(8, 10).Radius(6).Border(1, t.Border).Background(t.Background).
		FillWidth().Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "●").FontSize(7).TextColor(dot)
			ui.Text(c, reason).FontSize(12).Bold().Grow(1).SingleLine()
			if count != "" && count != "1" {
				ui.Text(c, "×"+count).FontSize(10).TextColor(t.TextMuted).
					Padding(1, 5).Radius(999).Background(subtleSurface(t))
			}
			if age != "" {
				ui.Text(c, age).FontSize(10.5).TextColor(t.TextMuted)
			}
		})
		if msg != "" {
			ui.Text(c, msg).FontSize(11).TextColor(t.TextMuted)
		}
	})
}

// filterObjectEvents filters event rows for those targeting detail, newest first.
func filterObjectEvents(rows []model.Row, detail *model.Detail) []model.Row {
	if detail == nil || len(rows) == 0 {
		return nil
	}
	var out []model.Row
	for _, r := range rows {
		if !strings.EqualFold(r.Value(model.KeyObjectKind), detail.Kind) {
			continue
		}
		if r.Value(model.KeyObjectName) != detail.Name {
			continue
		}
		if detail.Namespace != "" && r.Value(model.KeyObjectNamespace) != detail.Namespace {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Created.After(out[j].Created)
	})
	return out
}
