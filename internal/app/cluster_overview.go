package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// kindClusterOverview is the Prometheus-free cluster summary page under Cluster:
// node readiness, pod health distribution, attention-needed workloads, and
// recent warning events sourced straight from the cluster watch pool.
const kindClusterOverview = "Cluster overview"

// clusterOverviewKind defines the catalog entry under GroupCluster.
func clusterOverviewKind() kube.Kind {
	return kube.Kind{
		Name:          kindClusterOverview,
		KindName:      kindClusterOverview,
		Group:         kube.GroupCluster,
		ClusterScoped: true,
	}
}

type clusterSnapshot struct {
	nodesReady  int
	nodesTotal  int
	podsRunning int
	podsPending int
	podsProblem int
	podsDone    int
	podsTotal   int
	deploysOK   int
	deploysTot  int
	warnings    []model.Row
	unhealthy   []model.Row
}

// CapacitySource computes cluster CPU/memory request vs allocatable totals
// from Kubernetes objects without requiring Prometheus.
type CapacitySource interface {
	Capacity() (model.ClusterCapacity, bool)
}

// clusterOverviewBody draws the Prometheus-free Cluster Overview page.
func (s *State) clusterOverviewBody(c *ui.Context) {
	t := c.Theme()
	if s.src == nil || s.phase != phaseLive {
		s.note(c, "No live cluster", "Connect to a cluster to see its live overview.")
		return
	}
	s.src.Warm(kube.KindNodes, "")
	s.src.Warm(kube.KindPods, "")
	s.src.Warm(kube.KindDeployments, "")
	s.src.Warm(kube.KindEvents, "")

	nodes, _ := s.src.TakeOf(kube.KindNodes, "")
	pods, _ := s.src.TakeOf(kube.KindPods, "")
	deploys, _ := s.src.TakeOf(kube.KindDeployments, "")
	events, _ := s.src.TakeOf(kube.KindEvents, "")
	snap := buildClusterSnapshot(nodes, pods, deploys, events)

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(16, 18).Gap(16).FillWidth().Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, s.clusterName()).FontSize(18).Bold()
					if server := s.clusterServer(); server != "" {
						ui.Text(c, server).FontSize(11).TextColor(t.TextMuted)
					}
				})
				if ui.Button(c, "Cluster metrics").Tooltip("Open Prometheus charts for CPU, memory and top pods").Clicked() {
					s.openView(kindClusterMetrics, allNamespaces)
				}
			})

			ui.Row(c).Gap(12).FillWidth().Children(func() {
				s.overviewCard(c, "Nodes", fmt.Sprintf("%d / %d", snap.nodesReady, snap.nodesTotal),
					"ready", t.Success, func() { s.openView(kube.KindNodes, allNamespaces) })
				podAccent := t.Success
				if snap.podsProblem > 0 {
					podAccent = t.Danger
				} else if snap.podsPending > 0 {
					podAccent = t.Warning
				}
				s.overviewCard(c, "Pods", fmt.Sprintf("%d / %d", snap.podsRunning, snap.podsTotal),
					fmt.Sprintf("%d pending · %d failing", snap.podsPending, snap.podsProblem),
					podAccent, func() { s.openView(kube.KindPods, allNamespaces) })
				s.overviewCard(c, "Deployments", fmt.Sprintf("%d / %d", snap.deploysOK, snap.deploysTot),
					"available", t.Accent, func() { s.openView(kube.KindDeployments, allNamespaces) })
				warnAccent := t.TextMuted
				if len(snap.warnings) > 0 {
					warnAccent = t.Warning
				}
				s.overviewCard(c, "Warnings", fmt.Sprint(len(snap.warnings)),
					"recent cluster warnings", warnAccent, func() { s.openView(kube.KindEvents, allNamespaces) })
			})

			s.podDistributionBar(c, snap)

			if cs, ok := s.src.(CapacitySource); ok {
				if cap, ready := cs.Capacity(); ready && (cap.CPUAllocatableMillis > 0 || cap.MemAllocatableBytes > 0) {
					s.clusterCapacityRow(c, cap)
				}
			}

			ui.Row(c).Gap(14).AlignItems(ui.Start).FillWidth().Children(func() {
				s.overviewAttentionColumn(c, snap.unhealthy)
				s.overviewWarningsColumn(c, snap.warnings)
			})
		})
	})
}

func (s *State) overviewCard(c *ui.Context, title, headline, sub string, accent ui.Color, onClick func()) {
	t := c.Theme()
	card := ui.Column(c).Grow(1).Gap(4).Padding(12, 14).Radius(8).
		Border(1, t.Border).Background(t.Surface).
		Tooltip("Open " + title)
	card.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(8).Height(8).Radius(4).Background(accent)
			ui.Text(c, title).FontSize(11).TextColor(t.TextMuted).Bold()
		})
		ui.Text(c, headline).FontSize(20).Bold()
		ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
	if card.Clicked() && onClick != nil {
		onClick()
	}
}

func (s *State) podDistributionBar(c *ui.Context, snap clusterSnapshot) {
	t := c.Theme()
	ui.Column(c).Gap(6).Padding(12, 14).Radius(8).Border(1, t.Border).Background(t.Surface).
		FillWidth().Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Pod health distribution").FontSize(12).Bold().Grow(1)
			ui.Text(c, fmt.Sprintf("%d running · %d pending · %d failing · %d completed",
				snap.podsRunning, snap.podsPending, snap.podsProblem, snap.podsDone)).
				FontSize(11).TextColor(t.TextMuted)
		})
		total := snap.podsTotal
		ui.Box(c).FillWidth().Height(8).Radius(4).Background(subtleSurface(t)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				if total <= 0 || r.W <= 0 {
					return
				}
				segs := []struct {
					n int
					c ui.Color
				}{
					{snap.podsRunning, t.Success},
					{snap.podsPending, t.Warning},
					{snap.podsProblem, t.Danger},
					{snap.podsDone, t.TextMuted},
				}
				x := r.X
				for _, seg := range segs {
					if seg.n <= 0 {
						continue
					}
					w := r.W * float32(seg.n) / float32(total)
					if w < 2 {
						w = 2
					}
					if x+w > r.X+r.W {
						w = r.X + r.W - x
					}
					p.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, seg.c, 2)
					x += w
				}
			})
	})
}

func (s *State) clusterCapacityRow(c *ui.Context, cap model.ClusterCapacity) {
	ui.Row(c).Gap(12).FillWidth().Children(func() {
		cpuPct := ratioPct(float64(cap.CPURequestMillis), float64(cap.CPUAllocatableMillis))
		cpuSub := fmt.Sprintf("Requests %s / Allocatable %s · Limits %s",
			formatMilliCores(cap.CPURequestMillis), formatMilliCores(cap.CPUAllocatableMillis), formatMilliCores(cap.CPULimitMillis))
		s.capacityCard(c, "CPU requests", cpuPct, cpuSub)

		memPct := ratioPct(float64(cap.MemRequestBytes), float64(cap.MemAllocatableBytes))
		memSub := fmt.Sprintf("Requests %s / Allocatable %s · Limits %s",
			formatBytesIEC(cap.MemRequestBytes), formatBytesIEC(cap.MemAllocatableBytes), formatBytesIEC(cap.MemLimitBytes))
		s.capacityCard(c, "Memory requests", memPct, memSub)
	})
}

func (s *State) capacityCard(c *ui.Context, title string, pct float64, detail string) {
	t := c.Theme()
	fill := t.Accent
	switch {
	case pct >= 85:
		fill = t.Danger
	case pct >= 70:
		fill = t.Warning
	}
	clamped := pct
	if clamped < 0 {
		clamped = 0
	}
	if clamped > 100 {
		clamped = 100
	}
	ui.Column(c).Grow(1).Gap(6).Padding(12, 14).Radius(8).Border(1, t.Border).Background(t.Surface).
		Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(12).Bold().Grow(1)
				ui.Text(c, fmt.Sprintf("%.0f%%", pct)).FontSize(12).Bold().TextColor(fill)
			})
			ui.Box(c).FillWidth().Height(8).Radius(4).Background(subtleSurface(t)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					if clamped <= 0 || r.W <= 0 {
						return
					}
					w := r.W * float32(clamped/100)
					if w < 3 {
						w = 3
					}
					if w > r.W {
						w = r.W
					}
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, fill, 4)
				})
			ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
}

func ratioPct(used, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return used / total * 100
}

func formatMilliCores(millis int64) string {
	return fmt.Sprintf("%.2f cores", float64(millis)/1000)
}

func formatBytesIEC(b int64) string {
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case b >= gib:
		return fmt.Sprintf("%.1f GiB", float64(b)/float64(gib))
	case b >= mib:
		return fmt.Sprintf("%.0f MiB", float64(b)/float64(mib))
	case b >= kib:
		return fmt.Sprintf("%.0f KiB", float64(b)/float64(kib))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func (s *State) overviewAttentionColumn(c *ui.Context, unhealthy []model.Row) {
	t := c.Theme()
	ui.Column(c).Grow(1).Gap(6).Padding(12, 14).Radius(8).Border(1, t.Border).Background(t.Surface).
		Children(func() {
			ui.Text(c, "Pods needing attention").FontSize(12.5).Bold()
			if len(unhealthy) == 0 {
				ui.Text(c, "All pods are running or completed.").FontSize(11.5).TextColor(t.TextMuted).Padding(6, 0)
				return
			}
			limit := min(len(unhealthy), 8)
			for _, pod := range unhealthy[:limit] {
				p := pod
				bg, fg := statusPillColors(t, p.Status)
				row := ui.Row(c).Gap(8).Padding(6, 8).Radius(6).Background(t.Background).
					AlignItems(ui.Center).FillWidth().Tooltip("Open Pod " + p.Name)
				row.Children(func() {
					ui.Column(c).Gap(1).Grow(1).Children(func() {
						ui.Text(c, p.Name).FontSize(12).Bold().SingleLine()
						ui.Text(c, p.Namespace).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
					})
					ui.Text(c, p.Status).FontSize(10.5).TextColor(fg).
						Padding(2, 7).Radius(999).Background(bg).SingleLine()
				})
				if row.Clicked() {
					s.navigateToObject("", "Pod", p.Namespace, p.Name, true)
				}
			}
		})
}

func (s *State) overviewWarningsColumn(c *ui.Context, warnings []model.Row) {
	t := c.Theme()
	ui.Column(c).Grow(1).Gap(6).Padding(12, 14).Radius(8).Border(1, t.Border).Background(t.Surface).
		Children(func() {
			ui.Text(c, "Recent warnings").FontSize(12.5).Bold()
			if len(warnings) == 0 {
				ui.Text(c, "No warning events in the cluster.").FontSize(11.5).TextColor(t.TextMuted).Padding(6, 0)
				return
			}
			limit := min(len(warnings), 8)
			for _, ev := range warnings[:limit] {
				e := ev
				row := ui.Column(c).Gap(2).Padding(6, 8).Radius(6).Background(t.Background).
					FillWidth().Tooltip("Open " + e.Value(model.KeyObject))
				row.Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "●").FontSize(7).TextColor(t.Warning)
						ui.Text(c, e.Value(model.KeyReason)).FontSize(11.5).Bold().SingleLine()
						ui.Text(c, e.Value(model.KeyObject)).FontSize(11).TextColor(t.Accent).Grow(1).SingleLine()
						ui.Text(c, e.Value(model.KeyAge)).FontSize(10).TextColor(t.TextMuted)
					})
					ui.Text(c, e.Value(model.KeyMessage)).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
				if row.Clicked() {
					s.navigateToObject(e.Value(model.KeyObjectAPI), e.Value(model.KeyObjectKind),
						e.Value(model.KeyObjectNamespace), e.Value(model.KeyObjectName), true)
				}
			}
		})
}

func buildClusterSnapshot(nodes, pods, deploys, events []model.Row) clusterSnapshot {
	snap := clusterSnapshot{
		nodesTotal: len(nodes),
		podsTotal:  len(pods),
		deploysTot: len(deploys),
	}
	for _, n := range nodes {
		if strings.HasPrefix(n.Status, "Ready") {
			snap.nodesReady++
		}
	}
	for _, d := range deploys {
		if d.Status == "Available" {
			snap.deploysOK++
		}
	}
	for _, p := range pods {
		switch p.Status {
		case "Running":
			snap.podsRunning++
		case "Succeeded", "Completed":
			snap.podsDone++
		case "Pending", "ContainerCreating", "PodInitializing", "Terminating":
			snap.podsPending++
			snap.unhealthy = append(snap.unhealthy, p)
		default:
			snap.podsProblem++
			snap.unhealthy = append(snap.unhealthy, p)
		}
	}
	for _, e := range events {
		if e.Status == "Warning" {
			snap.warnings = append(snap.warnings, e)
		}
	}
	sort.SliceStable(snap.warnings, func(i, j int) bool {
		return snap.warnings[i].Created.After(snap.warnings[j].Created)
	})
	return snap
}

// secretDataCards draws Secret keys with masked values by default and explicit
// per-key Reveal/Hide and Copy buttons (AGENTS.md §9).
func (s *State) secretDataCards(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	ui.Column(c).Gap(6).Children(func() {
		for _, entry := range detail.SecretData {
			e := entry
			keyID := detail.Namespace + "/" + detail.Name + "/" + e.Key
			revealed := s.secretRevealed[keyID]
			ui.Column(c).Gap(4).Padding(8, 10).Radius(6).Border(1, t.Border).Background(t.Background).
				FillWidth().Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, e.Key).Font("monospace").FontSize(11).Bold().Grow(1).SingleLine()
					ui.Text(c, fmt.Sprintf("%d B", e.Size)).FontSize(10).TextColor(t.TextMuted)
					label := "Reveal"
					if revealed {
						label = "Hide"
					}
					if ui.Button(c, label).Clicked() {
						if s.secretRevealed == nil {
							s.secretRevealed = map[string]bool{}
						}
						s.secretRevealed[keyID] = !revealed
					}
					if ui.Button(c, "Copy").Clicked() {
						c.WriteClipboard(e.Value)
						s.status = "copied secret key " + e.Key
					}
				})
				shown := "••••••••"
				if revealed {
					shown = e.Value
				}
				ui.Text(c, shown).Font("monospace").FontSize(10.5).TextColor(t.TextMuted)
			})
		}
	})
}

// configDataCards draws ConfigMap key/value entries cleanly in Overview.
func (s *State) configDataCards(c *ui.Context, entries []model.Label) {
	t := c.Theme()
	ui.Column(c).Gap(6).Children(func() {
		for _, entry := range entries {
			e := entry
			ui.Column(c).Gap(3).Padding(8, 10).Radius(6).Border(1, t.Border).Background(t.Background).
				FillWidth().Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, e.Name).Font("monospace").FontSize(11).Bold().Grow(1).SingleLine()
					if ui.Button(c, "Copy").Clicked() {
						c.WriteClipboard(e.Value)
						s.status = "copied key " + e.Name
					}
				})
				preview := e.Value
				if len(preview) > 240 {
					preview = preview[:240] + "…"
				}
				ui.Text(c, preview).Font("monospace").FontSize(10.5).TextColor(t.TextMuted)
			})
		}
	})
}
