package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
	"github.com/xushc/kubelens/internal/model"
)

// kindClusterOverview is the Prometheus-free cluster summary page under Cluster:
// node readiness, pod health distribution, attention-needed workloads, and
// recent warning events sourced straight from the cluster watch pool.
const kindClusterOverview = "Overview"

// kindWorkloadsOverview is the Workloads -> Overview summary page.
const kindWorkloadsOverview = "Workloads overview"

func workloadsOverviewKind() kube.Kind {
	return kube.Kind{
		Name:     kindWorkloadsOverview,
		Label:    "Overview",
		KindName: "Workloads overview",
		Group:    kube.GroupWorkloads,
	}
}

// workloadsOverviewBody summarizes all workload controller kinds from the watch pool.
func (s *State) workloadsOverviewBody(c *ui.Context) {
	t := c.Theme()
	if s.src == nil || s.phase != phaseLive {
		s.note(c, "No live cluster", "Connect to a cluster to see workloads overview.")
		return
	}
	workloadKinds := []string{
		kube.KindPods, kube.KindDeployments, kube.KindDaemonSets,
		kube.KindStatefulSets, kube.KindReplicaSets, kube.KindJobs, kube.KindCronJobs,
	}
	for _, k := range workloadKinds {
		s.src.Warm(k, s.ns)
	}
	pods, _ := s.src.TakeOf(kube.KindPods, s.ns)
	deploys, _ := s.src.TakeOf(kube.KindDeployments, s.ns)
	events, _ := s.src.TakeOf(kube.KindEvents, s.ns)
	snap := buildClusterSnapshot(nil, pods, deploys, events)

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(16, 18).Gap(14).FillWidth().Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, s.tr("Workloads overview")).FontSize(18).Bold()
					scope := "all namespaces"
					if s.ns != "" {
						scope = "namespace " + s.ns
					}
					ui.Text(c, s.clusterName()+" · "+scope).FontSize(11).TextColor(t.TextMuted)
				})
				if s.phase == phaseLive && len(s.nsOptions) > 1 {
					ui.MenuButton(c, s.namespaceDropdownLabel(), func(m *ui.Menu) {
						s.namespaceMenu(m)
					}).Width(190).Tooltip(s.namespaceTooltip())
				} else {
					ui.Text(c, s.namespaceLabel()).FontSize(12).TextColor(t.TextMuted)
				}
			})
			// Row 1: Pods, Deployments, Daemon Sets, Stateful Sets
			// Row 2: Replica Sets, Jobs, Cron Jobs
			for start := 0; start < len(workloadKinds); start += 4 {
				end := min(start+4, len(workloadKinds))
				ui.Row(c).Gap(12).FillWidth().Children(func() {
					for _, kName := range workloadKinds[start:end] {
						kn := kName
						rows, synced := s.src.TakeOf(kn, s.ns)
						sub := fmt.Sprintf("%d total", len(rows))
						accent := t.Accent
						if !synced {
							sub = "syncing…"
							accent = t.TextMuted
						} else if kn == kube.KindPods && snap.podsProblem > 0 {
							accent = t.Danger
							sub = fmt.Sprintf("%d running · %d failing", snap.podsRunning, snap.podsProblem)
						} else if kn == kube.KindDeployments {
							sub = fmt.Sprintf("%d / %d available", snap.deploysOK, snap.deploysTot)
						}
						s.overviewCard(c, kn, fmt.Sprint(len(rows)), sub, accent, func() {
							s.openView(kn, s.nsValue)
						})
					}
				})
			}
			s.podDistributionBar(c, snap)
			s.overviewAttentionColumn(c, snap.unhealthy)
		})
	})
}

// clusterOverviewKind defines the top-level Overview entry in the Navigator.
func clusterOverviewKind() kube.Kind {
	return kube.Kind{
		Name:          kindClusterOverview,
		KindName:      "Cluster overview",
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

var overviewScopeOptions = []string{"All nodes", "Worker nodes", "Control plane"}

// clusterOverviewBody draws the Lens 2024 style Cluster Overview dashboard:
// toolbar (node scope / time window / CPU-Memory switch), left time-series
// bar chart, right CPU / Memory / Pods concentric donut rings, summary cards,
// and attention-needed workloads + warnings.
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
	if s.overviewScope == "" {
		s.overviewScope = overviewScopeOptions[0]
	}
	filteredNodes := filterOverviewNodes(nodes, s.overviewScope)
	snap := buildClusterSnapshot(filteredNodes, pods, deploys, events)
	liveCPU, liveMem, _ := s.liveClusterTotals(filteredNodes)
	var cap model.ClusterCapacity
	var hasCap bool
	if cs, ok := s.src.(CapacitySource); ok {
		cap, hasCap = cs.Capacity()
	}

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(16, 18).Gap(14).FillWidth().Children(func() {
			s.overviewTopBar(c)

			s.overviewDashboardRow(c, snap, cap, hasCap, liveCPU, liveMem)

			ui.Row(c).Gap(12).FillWidth().Children(func() {
				s.overviewCard(c, s.tr("Nodes"), fmt.Sprintf("%d / %d", snap.nodesReady, snap.nodesTotal),
					s.tr("ready"), t.Success, func() { s.openView(kube.KindNodes, allNamespaces) })
				podAccent := t.Success
				if snap.podsProblem > 0 {
					podAccent = t.Danger
				} else if snap.podsPending > 0 {
					podAccent = t.Warning
				}
				s.overviewCard(c, s.tr("Pods"), fmt.Sprintf("%d / %d", snap.podsRunning, snap.podsTotal),
					fmt.Sprintf("%d pending · %d failing", snap.podsPending, snap.podsProblem),
					podAccent, func() { s.openView(kube.KindPods, allNamespaces) })
				s.overviewCard(c, s.tr("Deployments"), fmt.Sprintf("%d / %d", snap.deploysOK, snap.deploysTot),
					s.tr("available"), t.Accent, func() { s.openView(kube.KindDeployments, allNamespaces) })
				warnAccent := t.TextMuted
				if len(snap.warnings) > 0 {
					warnAccent = t.Warning
				}
				s.overviewCard(c, s.tr("Warnings"), fmt.Sprint(len(snap.warnings)),
					s.tr("recent cluster warnings"), warnAccent, func() { s.openView(kube.KindEvents, allNamespaces) })
			})

			s.podDistributionBar(c, snap)

			ui.Row(c).Gap(14).AlignItems(ui.Start).FillWidth().Children(func() {
				s.overviewAttentionColumn(c, snap.unhealthy)
				s.overviewWarningsColumn(c, snap.warnings)
			})
		})
	})
}

func filterOverviewNodes(nodes []model.Row, scope string) []model.Row {
	if scope == "" || scope == overviewScopeOptions[0] {
		return nodes
	}
	wantControl := scope == "Control plane"
	out := make([]model.Row, 0, len(nodes))
	for _, n := range nodes {
		roles := strings.ToLower(n.Value(model.KeyRoles))
		isControl := strings.Contains(roles, "control-plane") || strings.Contains(roles, "master")
		if isControl == wantControl {
			out = append(out, n)
		}
	}
	return out
}

func (s *State) overviewTopBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Text(c, s.clusterName()).FontSize(18).Bold()
			if server := s.clusterServer(); server != "" {
				ui.Text(c, server).FontSize(11).TextColor(t.TextMuted)
			}
		})
		ui.Select(c, &s.overviewScope, overviewScopeOptions).Width(135)
		if s.prom != nil {
			chosenWin := s.metricsWindowIdx
			if ui.Segmented(c, &chosenWin, "15m", "1h", "6h", "24h").Changed() && chosenWin != s.metricsWindowIdx {
				s.metricsWindowIdx = chosenWin
				s.cluster.asked = time.Time{}
				s.persist()
				s.tickClusterMetrics()
			}
			chosenMetric := s.overviewMetric
			if ui.Segmented(c, &chosenMetric, "CPU", "Memory").Changed() {
				s.overviewMetric = chosenMetric
			}
		}
		if ui.Button(c, "Cluster metrics").Tooltip("Open full Prometheus rankings for pods and nodes").Clicked() {
			s.openView(kindClusterMetrics, allNamespaces)
		}
	})
}

type donutRing struct {
	label string
	value float64
	color ui.Color
}

type donutLegend struct {
	label string
	value string
	color ui.Color
}

type donutSpec struct {
	title    string
	total    float64
	percent  string
	rings    []donutRing
	legends  []donutLegend
	barLabel string
	barPct   float64
	barSub   string
}

func (s *State) overviewDashboardRow(c *ui.Context, snap clusterSnapshot, cap model.ClusterCapacity, hasCap bool, liveCPU, liveMem float64) {
	t := c.Theme()
	if s.prom == nil {
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(10).Padding(8, 12).Radius(8).Border(1, t.Border).Background(subtleSurface(t)).
				AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Text(c, s.tr("Prometheus not configured")).FontSize(12).Bold().TextColor(t.Text)
				ui.Text(c, s.tr("Add a Prometheus URL in Settings to plot cluster CPU & memory time series.")).
					FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
				if ui.Button(c, s.tr("Configure Prometheus")).Clicked() {
					s.openSettings()
				}
			})
			ui.Row(c).Gap(12).FillWidth().Children(func() {
				s.overviewDonutCard(c, buildCPUDonutSpec(t, s.cluster, cap, hasCap, liveCPU))
				s.overviewDonutCard(c, buildMemoryDonutSpec(t, s.cluster, cap, hasCap, liveMem))
				s.overviewDonutCard(c, buildPodsDonutSpec(t, snap, cap, hasCap))
			})
		})
		return
	}
	ui.Row(c).Gap(12).FillWidth().AlignItems(ui.Stretch).Children(func() {
		s.overviewSeriesPanel(c)
		ui.Row(c).Gap(10).Grow(4).Children(func() {
			cpuSpec := buildCPUDonutSpec(t, s.cluster, cap, hasCap, liveCPU)
			memSpec := buildMemoryDonutSpec(t, s.cluster, cap, hasCap, liveMem)
			podSpec := buildPodsDonutSpec(t, snap, cap, hasCap)
			s.overviewDonutCard(c, cpuSpec)
			s.overviewDonutCard(c, memSpec)
			s.overviewDonutCard(c, podSpec)
		})
	})
}

func (s *State) overviewSeriesPanel(c *ui.Context) {
	t := c.Theme()
	useMem := s.overviewMetric == 1
	title := s.tr("CPU usage history")
	series := s.cluster.cpu
	formatVal := formatCores
	if useMem {
		title = s.tr("Memory usage history")
		series = s.cluster.memory
		formatVal = formatBytes
	}
	var pts []metrics.Point
	if len(series) > 0 {
		pts = series[0].Points
	}

	ui.Column(c).Grow(3).Gap(8).Padding(12, 14).Radius(8).Border(1, t.Border).Background(t.Surface).
		Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, title).FontSize(12.5).Bold().Grow(1)
				if len(pts) > 0 {
					ui.Text(c, formatVal(pts[len(pts)-1].Value)).FontSize(12).Bold().TextColor(t.Accent)
				} else if s.prom != nil {
					ui.Text(c, windowAt(s.metricsWindowIdx).label).FontSize(11).TextColor(t.TextMuted)
				}
			})
			switch {
			case s.prom == nil:
				ui.Column(c).Grow(1).Gap(6).Justify(ui.Center).AlignItems(ui.Center).Padding(24, 12).Children(func() {
					ui.Text(c, s.tr("Prometheus not configured")).FontSize(12).Bold().TextColor(t.TextMuted)
					ui.Text(c, s.tr("Add a Prometheus URL in Settings to plot cluster CPU & memory time series.")).
						FontSize(11).TextColor(t.TextMuted).MaxWidth(280)
					if ui.Button(c, s.tr("Configure Prometheus")).Clicked() {
						s.openSettings()
					}
				})
			case s.cluster.err != "":
				ui.Column(c).Grow(1).Gap(6).Justify(ui.Center).AlignItems(ui.Center).Padding(24, 12).Children(func() {
					ui.Text(c, s.tr("Metrics unavailable")).FontSize(12).Bold().TextColor(t.Danger)
					ui.Text(c, s.cluster.err).FontSize(10.5).TextColor(t.TextMuted).MaxWidth(300)
					if ui.Button(c, s.tr("Retry")).Clicked() {
						s.cluster.asked = time.Time{}
						s.tickClusterMetrics()
					}
				})
			case len(pts) == 0:
				ui.Column(c).Grow(1).Gap(4).Justify(ui.Center).AlignItems(ui.Center).Padding(28, 12).Children(func() {
					ui.Text(c, s.tr("Waiting for cluster samples…")).FontSize(11.5).TextColor(t.TextMuted)
				})
			default:
				s.overviewBarHistogram(c, pts, formatVal)
			}
		})
}

func histogramHoverIndex(box ui.Element, count int) int {
	if count <= 0 {
		return -1
	}
	px, _, over := box.PointerPosition()
	if !over {
		return -1
	}
	bw := box.Bounds().W
	if bw <= 0 {
		return -1
	}
	idx := int(px / (bw / float32(count)))
	if idx < 0 {
		return 0
	}
	if idx >= count {
		return count - 1
	}
	return idx
}

func (s *State) overviewBarHistogram(c *ui.Context, pts []metrics.Point, formatVal func(float64) string) {
	t := c.Theme()
	high := 0.0
	for _, pt := range pts {
		if pt.Value > high {
			high = pt.Value
		}
	}
	if high <= 0 {
		high = 1
	}
	ui.Column(c).Gap(4).FillWidth().Children(func() {
		var box ui.Element
		hoverIdx := -1
		ui.Row(c).Gap(6).FillWidth().AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(56).Height(148).AlignItems(ui.End).Children(func() {
				ui.Text(c, formatVal(high)).FontSize(9.5).TextColor(t.TextMuted).SingleLine()
				ui.Spacer(c)
				ui.Text(c, formatVal(high/2)).FontSize(9.5).TextColor(t.TextMuted).SingleLine()
				ui.Spacer(c)
				ui.Text(c, "0").FontSize(9.5).TextColor(t.TextMuted).SingleLine()
			})
			box = ui.Box(c).Grow(1).Height(148)
			hoverIdx = histogramHoverIndex(box, len(pts))
			if hoverIdx >= 0 {
				hp := pts[hoverIdx]
				box.Tooltip(hp.At.Local().Format("15:04:05") + " · " + formatVal(hp.Value))
			}
			box.Draw(func(p *ui.Painter, r ui.Rect) {
				if r.W <= 0 || r.H <= 0 || len(pts) == 0 {
					return
				}
				// Horizontal guide lines (3 bands).
				for i := 1; i <= 3; i++ {
					y := r.Y + r.H*float32(i)/4
					p.Line(r.X, y, r.X+r.W, y, 1, t.Border.Alpha(0.55))
				}
				slot := r.W / float32(len(pts))
				barW := slot * 0.72
				if barW < 2 {
					barW = 2
				}
				gap := (slot - barW) / 2
				for i, pt := range pts {
					ratio := float32(pt.Value / high)
					if ratio < 0 {
						ratio = 0
					}
					if ratio > 1 {
						ratio = 1
					}
					h := r.H * ratio
					if h < 2 && pt.Value > 0 {
						h = 2
					}
					x := r.X + float32(i)*slot + gap
					color := t.Accent.Alpha(0.8)
					if i == hoverIdx {
						p.Line(x+barW/2, r.Y, x+barW/2, r.Y+r.H, 1, t.TextMuted.Alpha(0.4))
						color = t.Accent
					}
					p.Fill(ui.Rect{X: x, Y: r.Y + r.H - h, W: barW, H: h}, color, 1.5)
				}
			})
		})
		ui.Row(c).Padding(0, 0, 0, 62).FillWidth().Children(func() {
			ui.Text(c, pts[0].At.Local().Format("15:04")).FontSize(10).TextColor(t.TextMuted)
			ui.Spacer(c)
			if hoverIdx >= 0 {
				hp := pts[hoverIdx]
				ui.Text(c, hp.At.Local().Format("15:04:05")+" · "+formatVal(hp.Value)).
					FontSize(10).Bold().TextColor(t.Accent)
				ui.Spacer(c)
			}
			ui.Text(c, "peak "+formatVal(high)).FontSize(10).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, pts[len(pts)-1].At.Local().Format("15:04")).FontSize(10).TextColor(t.TextMuted)
		})
	})
}

func buildCPUDonutSpec(t *ui.Theme, cluster clusterMetrics, cap model.ClusterCapacity, hasCap bool, liveUsage float64) donutSpec {
	usage := lastPointValue(cluster.cpu)
	if usage <= 0 && liveUsage > 0 {
		usage = liveUsage
	}
	req := float64(cap.CPURequestMillis) / 1000
	lim := float64(cap.CPULimitMillis) / 1000
	alloc := float64(cap.CPUAllocatableMillis) / 1000
	if alloc <= 0 {
		alloc = cluster.cpuCap
	}
	totalCap := float64(cap.CPUCapacityMillis) / 1000
	denom := alloc
	if denom <= 0 {
		denom = totalCap
	}
	pct := "—"
	if denom > 0 {
		if usage > 0 {
			pct = fmt.Sprintf("%.0f%%", ratioPct(usage, denom))
		} else if hasCap {
			pct = fmt.Sprintf("%.0f%%", ratioPct(req, denom))
		}
	}
	usageColor := ui.Hex("#C056F0")
	limColor := ui.Hex("#3B9EFF")
	rings := []donutRing{
		{label: "Requests", value: req, color: t.Success},
		{label: "Limits", value: lim, color: limColor},
	}
	var legends []donutLegend
	if usage > 0 {
		rings = append([]donutRing{{label: "Usage", value: usage, color: usageColor}}, rings...)
		legends = append(legends, donutLegend{"Usage", formatCores(usage), usageColor})
	}
	var barLabel, barSub string
	var barPct float64
	if hasCap && cap.CPUAllocatableMillis > 0 {
		barLabel = "CPU requests"
		barPct = ratioPct(float64(cap.CPURequestMillis), float64(cap.CPUAllocatableMillis))
		barSub = formatMilliCores(cap.CPURequestMillis) + " / " + formatMilliCores(cap.CPUAllocatableMillis)
		if cap.CPULimitMillis > 0 {
			legends = append(legends, donutLegend{"Limits", formatMilliCores(cap.CPULimitMillis), limColor})
		}
	} else {
		if hasCap {
			legends = append(legends,
				donutLegend{"Requests", formatMilliCores(cap.CPURequestMillis), t.Success},
				donutLegend{"Limits", formatMilliCores(cap.CPULimitMillis), limColor},
			)
		}
		if alloc > 0 {
			legends = append(legends, donutLegend{"Allocatable", formatCores(alloc), t.Accent.Alpha(0.75)})
		}
	}
	if totalCap > 0 {
		legends = append(legends, donutLegend{"Capacity", formatCores(totalCap), t.TextMuted})
	}
	return donutSpec{
		title: "CPU", total: denom, percent: pct, rings: rings, legends: legends,
		barLabel: barLabel, barPct: barPct, barSub: barSub,
	}
}

func buildMemoryDonutSpec(t *ui.Theme, cluster clusterMetrics, cap model.ClusterCapacity, hasCap bool, liveUsage float64) donutSpec {
	usage := lastPointValue(cluster.memory)
	if usage <= 0 && liveUsage > 0 {
		usage = liveUsage
	}
	req := float64(cap.MemRequestBytes)
	lim := float64(cap.MemLimitBytes)
	alloc := float64(cap.MemAllocatableBytes)
	if alloc <= 0 {
		alloc = cluster.memCap
	}
	totalCap := float64(cap.MemCapacityBytes)
	denom := alloc
	if denom <= 0 {
		denom = totalCap
	}
	pct := "—"
	if denom > 0 {
		if usage > 0 {
			pct = fmt.Sprintf("%.0f%%", ratioPct(usage, denom))
		} else if hasCap {
			pct = fmt.Sprintf("%.0f%%", ratioPct(req, denom))
		}
	}
	usageColor := ui.Hex("#C056F0")
	limColor := ui.Hex("#3B9EFF")
	rings := []donutRing{
		{label: "Requests", value: req, color: t.Success},
		{label: "Limits", value: lim, color: limColor},
	}
	var legends []donutLegend
	if usage > 0 {
		rings = append([]donutRing{{label: "Usage", value: usage, color: usageColor}}, rings...)
		legends = append(legends, donutLegend{"Usage", formatBytes(usage), usageColor})
	}
	var barLabel, barSub string
	var barPct float64
	if hasCap && cap.MemAllocatableBytes > 0 {
		barLabel = "Memory requests"
		barPct = ratioPct(float64(cap.MemRequestBytes), float64(cap.MemAllocatableBytes))
		barSub = formatBytesIEC(cap.MemRequestBytes) + " / " + formatBytesIEC(cap.MemAllocatableBytes)
		if cap.MemLimitBytes > 0 {
			legends = append(legends, donutLegend{"Limits", formatBytesIEC(cap.MemLimitBytes), limColor})
		}
	} else {
		if hasCap {
			legends = append(legends,
				donutLegend{"Requests", formatBytesIEC(cap.MemRequestBytes), t.Success},
				donutLegend{"Limits", formatBytesIEC(cap.MemLimitBytes), limColor},
			)
		}
		if alloc > 0 {
			legends = append(legends, donutLegend{"Allocatable", formatBytes(alloc), t.Accent.Alpha(0.75)})
		}
	}
	if totalCap > 0 {
		legends = append(legends, donutLegend{"Capacity", formatBytes(totalCap), t.TextMuted})
	}
	return donutSpec{
		title: "Memory", total: denom, percent: pct, rings: rings, legends: legends,
		barLabel: barLabel, barPct: barPct, barSub: barSub,
	}
}

func buildPodsDonutSpec(t *ui.Theme, snap clusterSnapshot, cap model.ClusterCapacity, hasCap bool) donutSpec {
	used := float64(snap.podsTotal)
	if hasCap && cap.PodCount > 0 {
		used = float64(cap.PodCount)
	}
	alloc := float64(cap.PodCapacity)
	pct := "—"
	if alloc > 0 {
		pct = fmt.Sprintf("%.0f%%", ratioPct(used, alloc))
	}
	rings := []donutRing{
		{label: "Running", value: float64(snap.podsRunning), color: t.Success},
	}
	if snap.podsProblem > 0 {
		rings = append(rings, donutRing{label: "Failing", value: float64(snap.podsProblem), color: t.Danger})
	}
	legends := []donutLegend{
		{"Usage", fmt.Sprintf("%.0f", used), t.Success},
	}
	if alloc > 0 {
		legends = append(legends, donutLegend{"Allocatable", fmt.Sprintf("%.0f", alloc), t.TextMuted})
	}
	legends = append(legends, donutLegend{"Running", fmt.Sprint(snap.podsRunning), t.Accent})
	return donutSpec{title: "Pods", total: alloc, percent: pct, rings: rings, legends: legends}
}

func lastPointValue(series []metrics.Series) float64 {
	if len(series) == 0 || len(series[0].Points) == 0 {
		return 0
	}
	pts := series[0].Points
	return pts[len(pts)-1].Value
}

func (s *State) overviewDonutCard(c *ui.Context, spec donutSpec) {
	t := c.Theme()
	ui.Column(c).Grow(1).Gap(8).Padding(12, 12).Radius(8).Border(1, t.Border).Background(t.Surface).
		AlignItems(ui.Center).Children(func() {
		ui.Text(c, s.tr(spec.title)).FontSize(12.5).Bold()
		box := ui.Box(c).Size(92, 92)
		box.Children(func() {
			ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, spec.percent).FontSize(14).Bold()
			})
		})
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			baseR := min(r.W, r.H)/2 - 6
			if baseR <= 8 {
				return
			}
			const strokeW float32 = 5.5
			const ringGap float32 = 7.5
			for idx, ring := range spec.rings {
				if idx >= 3 {
					break
				}
				radius := baseR - float32(idx)*ringGap
				if radius <= 6 {
					break
				}
				track := circleTopPath(cx, cy, radius)
				p.StrokePath(track, strokeW, t.Border.Alpha(0.35))
				if spec.total > 0 && ring.value > 0 {
					frac := float32(ring.value / spec.total)
					if frac > 1 {
						frac = 1
					}
					if frac < 0.02 {
						frac = 0.02
					}
					arc := circleTopPath(cx, cy, radius).Trim(0, frac)
					arc.Cap(ui.RoundCap)
					p.StrokePath(arc, strokeW, ring.color)
				}
			}
		})
		ui.Column(c).Gap(3).FillWidth().Children(func() {
			for _, item := range spec.legends {
				ui.Row(c).Gap(5).AlignItems(ui.Center).FillWidth().Children(func() {
					ui.Box(c).Size(6, 6).Radius(2).Background(item.color).Shrink(0)
					ui.Text(c, s.tr(item.label)).FontSize(10.5).TextColor(t.TextMuted).Grow(1).SingleLine()
					ui.Text(c, item.value).FontSize(10.5).TextColor(t.Text).SingleLine()
				})
			}
			if spec.barLabel != "" {
				s.donutRequestBar(c, spec.barLabel, spec.barPct, spec.barSub)
			}
		})
	})
}

func (s *State) requestMeterBar(c *ui.Context, label string, pct float64, detail string, compact bool) {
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
	titleSize, barH, radius, minBarW := float32(12), float32(8), float32(4), float32(3)
	detailSize := float32(11)
	if compact {
		titleSize, barH, radius, minBarW, detailSize = 10, 5, 2.5, 2, 10
	}
	ui.Row(c).AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, s.tr(label)).FontSize(titleSize).Bold().TextColor(t.TextMuted).Grow(1).SingleLine()
		ui.Text(c, fmt.Sprintf("%.0f%%", pct)).FontSize(titleSize).Bold().TextColor(fill)
	})
	ui.Box(c).FillWidth().Height(barH).Radius(radius).Background(subtleSurface(t)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if clamped <= 0 || r.W <= 0 {
				return
			}
			w := max(r.W*float32(clamped/100), minBarW)
			if w > r.W {
				w = r.W
			}
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, fill, radius)
		})
	ui.Text(c, detail).FontSize(detailSize).TextColor(t.TextMuted).SingleLine()
}

func (s *State) donutRequestBar(c *ui.Context, label string, pct float64, detail string) {
	ui.Column(c).Gap(2).Padding(4, 0, 0, 0).FillWidth().Children(func() {
		s.requestMeterBar(c, label, pct, detail, true)
	})
}

func (s *State) capacityCard(c *ui.Context, title string, pct float64, detail string) {
	t := c.Theme()
	ui.Column(c).Grow(1).Gap(6).Padding(12, 14).Radius(8).Border(1, t.Border).Background(t.Surface).
		Children(func() {
			s.requestMeterBar(c, title, pct, detail, false)
		})
}

// circleTopPath traces a full circle starting at 12 o'clock clockwise so
// Path.Trim(0, frac) sweeps cleanly from the top just like Lens donut rings.
func circleTopPath(cx, cy, r float32) *ui.Path {
	const k = 0.5522847498
	p := new(ui.Path)
	p.MoveTo(cx, cy-r)
	p.CubeTo(cx+r*k, cy-r, cx+r, cy-r*k, cx+r, cy)
	p.CubeTo(cx+r, cy+r*k, cx+r*k, cy+r, cx, cy+r)
	p.CubeTo(cx-r*k, cy+r, cx-r, cy+r*k, cx-r, cy)
	p.CubeTo(cx-r, cy-r*k, cx-r*k, cy-r, cx, cy-r)
	return p.Close()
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
// per-key Reveal/Hide, Copy, Edit, and Delete buttons (AGENTS.md §9).
func (s *State) secretDataCards(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	ui.Column(c).Gap(6).Children(func() {
		if len(detail.SecretData) == 0 {
			ui.Text(c, s.tr("No keys in this Secret yet.")).FontSize(11).TextColor(t.TextMuted)
			return
		}
		for _, entry := range detail.SecretData {
			e := entry
			keyID := detail.Namespace + "/" + detail.Name + "/" + e.Key
			revealed := s.secretRevealed[keyID]
			ui.Column(c).Gap(4).Padding(8, 10).Radius(6).Border(1, t.Border).Background(t.Background).
				FillWidth().Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Text(c, e.Key).Font("monospace").FontSize(11).Bold().Grow(1).SingleLine()
					ui.Text(c, fmt.Sprintf("%d B", e.Size)).FontSize(10).TextColor(t.TextMuted)
					label := "Reveal"
					if revealed {
						label = "Hide"
					}
					if ui.Button(c, s.tr(label)).Clicked() {
						if s.secretRevealed == nil {
							s.secretRevealed = map[string]bool{}
						}
						s.secretRevealed[keyID] = !revealed
					}
					if ui.Button(c, s.tr("Edit")).Tooltip(s.tr("Edit plaintext key value")).Clicked() {
						s.askEditData(e.Key, e.Value, true)
					}
					if ui.Button(c, s.tr("Copy")).Clicked() {
						c.WriteClipboard(e.Value)
						s.status = "copied secret key " + e.Key
					}
					if ui.Button(c, "×").Tooltip(s.tr("Delete key")).Clicked() {
						s.askDeleteData(e.Key, true)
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

// configDataCards draws ConfigMap key/value entries cleanly in Overview with Edit/Delete actions.
func (s *State) configDataCards(c *ui.Context, entries []model.Label) {
	t := c.Theme()
	ui.Column(c).Gap(6).Children(func() {
		if len(entries) == 0 {
			ui.Text(c, s.tr("No keys in this ConfigMap yet.")).FontSize(11).TextColor(t.TextMuted)
			return
		}
		for _, entry := range entries {
			e := entry
			ui.Column(c).Gap(3).Padding(8, 10).Radius(6).Border(1, t.Border).Background(t.Background).
				FillWidth().Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Text(c, e.Name).Font("monospace").FontSize(11).Bold().Grow(1).SingleLine()
					if ui.Button(c, s.tr("Edit")).Tooltip(s.tr("Edit key value")).Clicked() {
						s.askEditData(e.Name, e.Value, false)
					}
					if ui.Button(c, s.tr("Copy")).Clicked() {
						c.WriteClipboard(e.Value)
						s.status = "copied key " + e.Name
					}
					if ui.Button(c, "×").Tooltip(s.tr("Delete key")).Clicked() {
						s.askDeleteData(e.Name, false)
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
