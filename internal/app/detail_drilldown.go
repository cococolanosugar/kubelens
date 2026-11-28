package app

import (
	"fmt"
	"sort"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// NodeCapacitySource computes single-node CPU/memory request vs allocatable
// totals from the node and pods informer caches.
type NodeCapacitySource interface {
	NodeCapacity(node string) (model.ClusterCapacity, bool)
}

func (s *State) detailNodeCapacity(c *ui.Context, detail *model.Detail) {
	if detail == nil || detail.Kind != "Node" || s.src == nil || s.phase != phaseLive {
		return
	}
	s.src.Warm(kube.KindNodes, "")
	s.src.Warm(kube.KindPods, "")
	ncs, ok := s.src.(NodeCapacitySource)
	if !ok {
		return
	}
	cap, ready := ncs.NodeCapacity(detail.Name)
	if !ready || (cap.CPUAllocatableMillis <= 0 && cap.MemAllocatableBytes <= 0) {
		return
	}
	s.section(c, "CAPACITY")
	ui.Column(c).Gap(8).FillWidth().Children(func() {
		cpuPct := ratioPct(float64(cap.CPURequestMillis), float64(cap.CPUAllocatableMillis))
		cpuSub := fmt.Sprintf("Req %s / Alloc %s · Lim %s",
			formatMilliCores(cap.CPURequestMillis), formatMilliCores(cap.CPUAllocatableMillis), formatMilliCores(cap.CPULimitMillis))
		s.capacityCard(c, "CPU requests", cpuPct, cpuSub)

		memPct := ratioPct(float64(cap.MemRequestBytes), float64(cap.MemAllocatableBytes))
		memSub := fmt.Sprintf("Req %s / Alloc %s · Lim %s",
			formatBytesIEC(cap.MemRequestBytes), formatBytesIEC(cap.MemAllocatableBytes), formatBytesIEC(cap.MemLimitBytes))
		s.capacityCard(c, "Memory requests", memPct, memSub)

		if cap.PodCapacity > 0 {
			t := c.Theme()
			ui.Text(c, fmt.Sprintf("Pods scheduled: %d / %d", cap.PodCount, cap.PodCapacity)).
				FontSize(11).TextColor(t.TextMuted)
		}
	})
}

func (s *State) detailRelatedPodsSection(c *ui.Context, detail *model.Detail) {
	if detail == nil || s.src == nil || s.phase != phaseLive {
		return
	}
	var watchNS, title string
	switch {
	case detail.Kind == "Node":
		watchNS, title = "", "PODS ON NODE"
	case detail.Kind == "Namespace":
		watchNS, title = detail.Name, "PODS"
	case len(detail.Selector) > 0:
		watchNS, title = detail.Namespace, "PODS"
	default:
		return
	}
	if !s.src.Warm(kube.KindPods, watchNS) {
		return
	}
	rows, changed := s.src.TakeOf(kube.KindPods, watchNS)
	key := detail.Kind + "/" + detail.Namespace + "/" + detail.Name
	if changed || s.detailPodsFor != key {
		s.detailPods = filterRelatedPods(rows, detail)
		s.detailPodsFor = key
	}

	s.section(c, fmt.Sprintf("%s (%d)", title, len(s.detailPods)))
	t := c.Theme()
	if len(s.detailPods) == 0 {
		ui.Text(c, "No matching pods running.").FontSize(11).TextColor(t.TextMuted)
		return
	}
	limit := min(len(s.detailPods), 20)
	ui.Column(c).Gap(4).FillWidth().Children(func() {
		for _, pod := range s.detailPods[:limit] {
			p := pod
			bg, fg := statusPillColors(t, p.Status)
			row := ui.Row(c).Gap(8).Padding(5, 8).Radius(5).Background(subtleSurface(t)).
				AlignItems(ui.Center).FillWidth().Tooltip("Open Pod " + p.Name)
			row.Children(func() {
				ui.Column(c).Gap(1).Grow(1).Children(func() {
					ui.Text(c, p.Name).FontSize(11.5).Bold().SingleLine()
					sub := p.Value(model.KeyReady)
					if detail.Kind == "Node" && p.Namespace != "" {
						if sub != "" {
							sub = p.Namespace + " · " + sub
						} else {
							sub = p.Namespace
						}
					}
					if sub != "" {
						ui.Text(c, sub).FontSize(10).TextColor(t.TextMuted).SingleLine()
					}
				})
				ui.Text(c, p.Status).FontSize(10).TextColor(fg).
					Padding(1, 6).Radius(999).Background(bg).SingleLine()
			})
			if row.Clicked() {
				s.navigateToObject("", "Pod", p.Namespace, p.Name, true)
			}
		}
		if len(s.detailPods) > limit {
			if ui.Button(c, fmt.Sprintf("Show all %d pods in table", len(s.detailPods))).Clicked() {
				ns := allNamespaces
				if watchNS != "" {
					ns = watchNS
				}
				s.openView(kube.KindPods, ns)
			}
		}
	})
}

func filterRelatedPods(rows []model.Row, detail *model.Detail) []model.Row {
	if detail == nil || len(rows) == 0 {
		return nil
	}
	var out []model.Row
	for _, r := range rows {
		switch {
		case detail.Kind == "Node":
			if r.Value(model.KeyNode) != detail.Name {
				continue
			}
		case detail.Kind == "Namespace":
			if r.Namespace != detail.Name {
				continue
			}
		case len(detail.Selector) > 0:
			if detail.Namespace != "" && r.Namespace != detail.Namespace {
				continue
			}
			if !labelsMatchSelector(r.Labels, detail.Selector) {
				continue
			}
		default:
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func labelsMatchSelector(labels, selector map[string]string) bool {
	if len(selector) == 0 || len(labels) == 0 {
		return false
	}
	for k, v := range selector {
		if lv, ok := labels[k]; !ok || lv != v {
			return false
		}
	}
	return true
}
