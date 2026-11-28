package app

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
)

// kindClusterMetrics is the catalog's page for the cluster as a whole: what it
// uses against what it has, which pods use the most of it, and which nodes carry
// it. Like Helm it is a kind of the catalog without a watch of its own.
const kindClusterMetrics = "Cluster metrics"

// clusterMetricsKind is the catalog entry of the cluster's own page. It sits
// under the Cluster heading with Nodes and Events: a heading of its own would
// read as a second group of the same name, and folding would show two of them.
func clusterMetricsKind() kube.Kind {
	return kube.Kind{Name: kindClusterMetrics, KindName: "Cluster metrics", Group: kube.GroupCluster}
}

// topEntry is one line of a ranking: what it is and how much of it there is.
type topEntry struct {
	label string
	value float64
}

// clusterMetrics is what the cluster page shows: its own numbers, the capacity
// they are read against, and the rankings over the window.
type clusterMetrics struct {
	window    metricsWindow
	from, to  time.Time
	cpu       []metrics.Series
	memory    []metrics.Series
	cpuCap    float64
	memCap    float64
	topCPU    []topEntry
	topMemory []topEntry
	nodes     []topEntry
	warnings  []string
	err       string
	busy      bool
	asked     time.Time
}

// clusterAnswer is what the background brought for the cluster page.
type clusterAnswer struct {
	window   metricsWindow
	from, to time.Time
	data     clusterMetrics
	err      error
}

// clusterQueries names the questions of the cluster page.
func clusterQueries(namespace string, w metricsWindow) []string {
	rate := promTime(w.rateWindow())
	scope := ""
	if namespace != "" {
		scope = fmt.Sprintf(",namespace=%q", namespace)
	}
	return []string{
		fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{container!=""%s}[%s]))`, scope, rate),
		fmt.Sprintf(`sum(container_memory_working_set_bytes{container!=""%s})`, scope),
		`sum(kube_node_status_allocatable{resource="cpu",unit="core"})`,
		`sum(kube_node_status_allocatable{resource="memory",unit="byte"})`,
		fmt.Sprintf(`topk(8, sum by (namespace, pod) (rate(container_cpu_usage_seconds_total{container!=""%s}[%s])))`, scope, rate),
		fmt.Sprintf(`topk(8, sum by (namespace, pod) (container_memory_working_set_bytes{container!=""%s}))`, scope),
		fmt.Sprintf(`sum by (instance) (rate(node_cpu_seconds_total{mode!="idle"}[%s]))`, rate),
	}
}

// tickClusterMetrics asks the Prometheus for the cluster page, while that page
// shows: one request at a time, on the window's rhythm, and only for a live
// cluster.
func (s *State) tickClusterMetrics() {
	if s.prom == nil || (s.kind != kindClusterMetrics && s.kind != kindClusterOverview) || s.phase != phaseLive {
		return
	}
	if s.cluster.busy {
		return
	}
	w := windowAt(s.metricsWindowIdx)
	if !s.cluster.asked.IsZero() && s.cluster.window.label == w.label && time.Since(s.cluster.asked) < w.every {
		return
	}
	now := time.Now()
	s.cluster.busy, s.cluster.asked, s.cluster.err = true, now, ""
	prom := s.prom
	// The page is the cluster's own: it asks about the whole cluster even when
	// the tab was opened from a pin that named a namespace, since the bar above
	// it says cluster-wide.
	namespace := ""
	s.cluster.window = w
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, 25*time.Second)
		defer cancel()
		answer := clusterAnswer{window: w, from: now.Add(-w.span), to: now}
		answer.data.window, answer.data.from, answer.data.to = w, answer.from, answer.to
		queries := clusterQueries(namespace, w)
		results := make([][]metrics.Series, len(queries))
		seen := map[string]bool{}
		for i, query := range queries {
			series, warned, err := prom.QueryWithWarnings(ctx, query, answer.from, answer.to, w.step)
			for _, warning := range warned {
				if warning != "" && !seen[warning] {
					seen[warning] = true
					answer.data.warnings = append(answer.data.warnings, warning)
				}
			}
			if err != nil {
				// A question that failed leaves its section empty rather than
				// the whole page: the cluster's usage is not the capacity's
				// business.
				answer.data.warnings = append(answer.data.warnings, "query failed: "+err.Error())
				continue
			}
			results[i] = series
		}
		answer.data.cpu = results[0]
		answer.data.memory = results[1]
		answer.data.cpuCap = lastValue(results[2])
		answer.data.memCap = lastValue(results[3])
		answer.data.topCPU = ranking(results[4], "pod")
		answer.data.topMemory = ranking(results[5], "pod")
		answer.data.nodes = ranking(results[6], "instance")
		s.clusterAsk <- answer
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// ranking turns the series of a topk question into a ranking, highest first.
func ranking(series []metrics.Series, label string) []topEntry {
	out := make([]topEntry, 0, len(series))
	for _, line := range series {
		if len(line.Points) == 0 {
			continue
		}
		name := line.Labels[label]
		if namespace := line.Labels["namespace"]; namespace != "" && label == "pod" {
			name = namespace + "/" + name
		}
		if name == "" {
			name = line.Name()
		}
		out = append(out, topEntry{label: name, value: line.Points[len(line.Points)-1].Value})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].value > out[j].value })
	return out
}

// applyClusterMetrics takes what the background brought for the cluster page.
func (s *State) applyClusterMetrics(answer clusterAnswer) {
	if s.kind != kindClusterMetrics && s.kind != kindClusterOverview {
		return
	}
	if answer.window.label != windowAt(s.metricsWindowIdx).label {
		// Another window was chosen while the answer was on its way.
		s.cluster.busy = false
		return
	}
	s.cluster.busy = false
	if answer.err != nil {
		s.cluster.err = answer.err.Error()
		crashlog.Errorf("cluster metrics: %v", answer.err)
		return
	}
	asked := s.cluster.asked
	s.cluster = answer.data
	s.cluster.asked = asked
}

// clusterMetricsBody draws the cluster page: the window it covers, then what it
// answered.
func (s *State) clusterMetricsBody(c *ui.Context) {
	ui.Column(c).Grow(1).Children(func() {
		s.clusterWindowRow(c)
		ui.Divider(c)
		s.clusterMetricsContent(c)
	})
}

// clusterMetricsContent draws what the cluster page shows, or why it cannot.
func (s *State) clusterMetricsContent(c *ui.Context) {
	t := c.Theme()
	if s.prom == nil {
		if s.promDiscovering {
			s.note(c, "Discovering Prometheus…", "Scanning cluster services for a Prometheus endpoint.")
			return
		}
		s.noteWith(c, "No Prometheus configured",
			"Set prometheusUrl in "+settingsPathHint()+" to the Prometheus that scrapes this cluster, "+
				"or start Kubelens with KUBELENS_PROMETHEUS=http://host:9090, and open this page again.",
			"Open settings", s.openSettings)
		return
	}
	w := windowAt(s.metricsWindowIdx)
	if s.cluster.err != "" {
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(12, 14).Gap(8).Children(func() {
				ui.Text(c, "The Prometheus did not answer").FontSize(13).Bold().TextColor(t.Danger)
				ui.Text(c, s.cluster.err).FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, s.prom.Address()).FontSize(11).TextColor(t.TextMuted)
				if ui.Button(c, "Try again").Clicked() {
					s.cluster.asked = time.Time{}
					s.tickClusterMetrics()
				}
			})
		})
		return
	}
	if s.cluster.window.label != w.label || s.cluster.from.IsZero() {
		s.note(c, "Reading the cluster's metrics",
			"Asking "+s.prom.Address()+" for the last "+w.label+".")
		return
	}
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 14).Gap(14).Children(func() {
			cpu := metricPanel{
				title:  "Cluster CPU · cores",
				empty:  "no CPU samples for this cluster",
				series: s.cluster.cpu,
				format: formatCores,
				axis:   formatAxis,
			}
			if s.cluster.cpuCap > 0 {
				cpu.refs = []metricRef{{"allocatable", s.cluster.cpuCap}}
			}
			s.metricPanelChart(c, &cpu, s.cluster.from, s.cluster.to)
			memory := metricPanel{
				title:  "Cluster memory",
				empty:  "no memory samples for this cluster",
				series: s.cluster.memory,
				format: formatBytes,
				axis:   formatBytes,
			}
			if s.cluster.memCap > 0 {
				memory.refs = []metricRef{{"allocatable", s.cluster.memCap}}
			}
			s.metricPanelChart(c, &memory, s.cluster.from, s.cluster.to)
			s.ranking(c, "Pods using the most CPU", s.cluster.topCPU, formatCores)
			s.ranking(c, "Pods using the most memory", s.cluster.topMemory, formatBytes)
			s.ranking(c, "Nodes by CPU", s.cluster.nodes, formatCores)
			ui.Text(c, fmt.Sprintf("%s · %s, refreshed every %s",
				s.prom.Address(), w.label, promTime(w.every))).FontSize(10).TextColor(t.TextMuted)
			for _, warning := range s.cluster.warnings {
				ui.Text(c, "prometheus: "+warning).FontSize(10).TextColor(t.Warning)
			}
		})
	})
}

// ranking draws a list of objects as bars, longest first: a number per row says
// how much, a bar says how much of the heaviest.
func (s *State) ranking(c *ui.Context, title string, entries []topEntry, format func(float64) string) {
	t := c.Theme()
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(550)
		if len(entries) == 0 {
			ui.Text(c, "no samples in this window").FontSize(11).TextColor(t.TextMuted)
			return
		}
		high := entries[0].value
		if high <= 0 {
			high = 1
		}
		for _, entry := range entries {
			label := entry.label
			value := entry.value
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(11).Width(280).SingleLine()
				ui.Box(c).Grow(1).Height(10).Radius(2).Background(t.Border).
					Draw(func(p *ui.Painter, r ui.Rect) {
						width := r.W * float32(value/high)
						if width < 1 {
							width = 1
						}
						p.Fill(ui.Rect{X: r.X, Y: r.Y, W: width, H: r.H}, t.Accent, 2)
					})
				ui.Text(c, format(value)).FontSize(10).TextColor(t.TextMuted).Width(96)
			})
		}
	})
}

// clusterWindowRow is the window choice of the cluster page, shared with the
// object page's charts: the same window means the same window everywhere.
func (s *State) clusterWindowRow(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(10, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, s.tr("Cluster metrics")).FontSize(13).Bold()
		ui.Text(c, s.tr("cluster-wide")).FontSize(11).TextColor(t.TextMuted).
			Padding(2, 7).Radius(4).Background(subtleSurface(t))
		ui.Spacer(c)
		ui.Text(c, "Window").FontSize(11).TextColor(t.TextMuted)
		chosen := s.metricsWindowIdx
		if ui.Segmented(c, &chosen, "15m", "1h", "6h", "24h").Changed() && chosen != s.metricsWindowIdx {
			s.metricsWindowIdx = chosen
			s.cluster.asked = time.Time{}
			s.persist()
			s.tickClusterMetrics()
		}
	})
}

// clusterScopedKind is gone: the cluster page is cluster-wide in its own body,
// and the table's namespace filter never applies to it.
