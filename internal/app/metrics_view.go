package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
)

// metricsTab is the panel page that draws the metrics, after Overview and YAML.
const metricsTab = 2

// metricsWindow is how far back the charts reach, how finely they sample and
// how often they ask again. A day of samples cannot be asked on the rhythm of a
// quarter hour: the step widens with the window so every chart holds a few
// dozen points, and the refresh slows with it so a page left open costs the
// Prometheus a handful of queries a minute rather than a dozen.
type metricsWindow struct {
	label string
	span  time.Duration
	step  time.Duration
	every time.Duration
}

// metricsWindows are the windows the page offers, the first as its default.
var metricsWindows = []metricsWindow{
	{label: "15m", span: 15 * time.Minute, step: 15 * time.Second, every: 30 * time.Second},
	{label: "1h", span: time.Hour, step: time.Minute, every: time.Minute},
	{label: "6h", span: 6 * time.Hour, step: 5 * time.Minute, every: 2 * time.Minute},
	{label: "24h", span: 24 * time.Hour, step: 15 * time.Minute, every: 5 * time.Minute},
}

// windowAt reads the window at i, or the default one for an index that is not
// there: a settings file written by another version still opens a page.
func windowAt(i int) metricsWindow {
	if i < 0 || i >= len(metricsWindows) {
		return metricsWindows[0]
	}
	return metricsWindows[i]
}

// windowIndexOf names the index of a saved window label, 0 when the label is
// one this version does not offer.
func windowIndexOf(label string) int {
	for i, w := range metricsWindows {
		if w.label == label {
			return i
		}
	}
	return 0
}

// rateWindow is how much of the past a rate() covers: a rate over less than a
// step would sample the same scrape twice, and over a fixed two minutes would
// miss every spike on a day-long chart.
func (w metricsWindow) rateWindow() time.Duration {
	if w.step > 2*time.Minute {
		return w.step
	}
	return 2 * time.Minute
}

// promTime writes a duration the way PromQL reads one: 90s, 5m, 1h.
func promTime(d time.Duration) string {
	switch {
	case d%time.Hour == 0 && d >= time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	case d%time.Minute == 0 && d >= time.Minute:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	}
	return strconv.Itoa(int(d/time.Second)) + "s"
}

// metricRef is a line drawn across a chart at a value it is judged by: what a
// pod asked for, what it is held to, what a node may offer.
type metricRef struct {
	label string
	value float64
}

// metricPanel is one chart of a metrics page: the lines it shows, what they are
// measured in, the reference lines they are read against, and what keeps it from
// being drawn.
type metricPanel struct {
	title  string
	empty  string
	series []metrics.Series
	refs   []metricRef
	// combine adds a line that sums the series into one, for a pod whose
	// containers are the answer's detail rather than the question.
	combine bool
	format  func(float64) string
	axis    func(float64) string
	err     string
}

// metricRefQuery is a question whose answer is a reference line rather than a
// chart of its own.
type metricRefQuery struct {
	panel int
	label string
	query string
}

// metricPlan is what a metrics page asks: one query per panel, in order, and the
// questions whose answers become reference lines.
type metricPlan struct {
	panels  []metricPanel
	queries []string
	refs    []metricRefQuery
}

// metricCharts is what the panel shows of one object's metrics: the panels the
// Prometheus answered, the window they cover, or why they are not there.
type metricCharts struct {
	key      string
	window   metricsWindow
	from, to time.Time
	panels   []metricPanel
	warnings []string
	err      string
	busy     bool
	asked    time.Time
}

// metricAnswer is what the background brought from the Prometheus.
type metricAnswer struct {
	gen      int
	key      string
	window   metricsWindow
	from, to time.Time
	panels   []metricPanel
	warnings []string
	err      error
}

// metricsFor returns the plan of the object the panel shows, without the
// containers of a pod: the page needs to know whether the kind has metrics at
// all before it offers the page, and the containers are read with the query.
func (s *State) metricsFor() (kind, namespace, name string, ok bool) {
	if s.detail == nil {
		return "", "", "", false
	}
	kind = s.detailKind()
	switch strings.ToLower(strings.TrimSuffix(kind, "s")) {
	case "pod", "node":
		return kind, s.detail.Namespace, s.detail.Name, true
	}
	return "", "", "", false
}

// metricPlanFor builds the questions of an object's page. The containers of a
// pod are where its requests and limits come from, so a pod page is planned
// with them; a node's are read from the cluster's own bookkeeping, which only a
// kube-state-metrics keeps, so a cluster without one draws no reference lines.
func metricPlanFor(kind, namespace, name string, w metricsWindow, containers []kube.Container) (metricPlan, bool) {
	rate := promTime(w.rateWindow())
	switch strings.ToLower(strings.TrimSuffix(kind, "s")) {
	case "pod":
		plan := metricPlan{
			panels: []metricPanel{
				{
					title:   "CPU · cores",
					empty:   "no CPU samples for this pod",
					combine: len(containers) > 1,
					format:  formatCores,
					axis:    formatAxis,
				},
				{
					title:   "Memory",
					empty:   "no memory samples for this pod",
					combine: len(containers) > 1,
					format:  formatBytes,
					axis:    formatBytes,
				},
				{
					title:  "Network in",
					empty:  "no receive samples for this pod",
					format: formatRate,
					axis:   formatAxis,
				},
				{
					title:  "Network out",
					empty:  "no transmit samples for this pod",
					format: formatRate,
					axis:   formatAxis,
				},
			},
			queries: []string{
				fmt.Sprintf(`sum by (container) (rate(container_cpu_usage_seconds_total{namespace=%q,pod=%q,container!=""}[%s]))`, namespace, name, rate),
				fmt.Sprintf(`sum by (container) (container_memory_working_set_bytes{namespace=%q,pod=%q,container!=""})`, namespace, name),
				fmt.Sprintf(`sum(rate(container_network_receive_bytes_total{namespace=%q,pod=%q}[%s]))`, namespace, name, rate),
				fmt.Sprintf(`sum(rate(container_network_transmit_bytes_total{namespace=%q,pod=%q}[%s]))`, namespace, name, rate),
			},
		}
		var cpuRequest, cpuLimit, memoryRequest, memoryLimit float64
		for _, container := range containers {
			if container.Init {
				continue
			}
			cpuRequest += container.CPURequest
			cpuLimit += container.CPULimit
			memoryRequest += container.MemoryRequest
			memoryLimit += container.MemoryLimit
		}
		// A pod that names no request asks for nothing, which is not a line at
		// zero: the line is only drawn when a container actually named one.
		if cpuRequest > 0 {
			plan.panels[0].refs = append(plan.panels[0].refs, metricRef{"requested", cpuRequest})
		}
		if cpuLimit > 0 {
			plan.panels[0].refs = append(plan.panels[0].refs, metricRef{"limit", cpuLimit})
		}
		if memoryRequest > 0 {
			plan.panels[1].refs = append(plan.panels[1].refs, metricRef{"requested", memoryRequest})
		}
		if memoryLimit > 0 {
			plan.panels[1].refs = append(plan.panels[1].refs, metricRef{"limit", memoryLimit})
		}
		return plan, true
	case "node":
		instance := name + ".*"
		plan := metricPlan{
			panels: []metricPanel{
				{
					title:  "CPU · cores",
					empty:  "no CPU samples for this node",
					format: formatCores,
					axis:   formatAxis,
				},
				{
					title:  "Memory",
					empty:  "no memory samples for this node",
					format: formatBytes,
					axis:   formatBytes,
				},
				{
					title:  "Network in",
					empty:  "no receive samples for this node",
					format: formatRate,
					axis:   formatAxis,
				},
				{
					title:  "Network out",
					empty:  "no transmit samples for this node",
					format: formatRate,
					axis:   formatAxis,
				},
			},
			queries: []string{
				fmt.Sprintf(`sum by (instance) (rate(node_cpu_seconds_total{mode!="idle",instance=~%q}[%s]))`, instance, rate),
				fmt.Sprintf(`max by (instance) (node_memory_MemTotal_bytes{instance=~%q}) - max by (instance) (node_memory_MemAvailable_bytes{instance=~%q})`, instance, instance),
				fmt.Sprintf(`sum by (instance) (rate(node_network_receive_bytes_total{instance=~%q,device!~"lo|veth.*|docker.*|br-.*|cni.*"}[%s]))`, instance, rate),
				fmt.Sprintf(`sum by (instance) (rate(node_network_transmit_bytes_total{instance=~%q,device!~"lo|veth.*|docker.*|br-.*|cni.*"}[%s]))`, instance, rate),
			},
			refs: []metricRefQuery{
				{panel: 0, label: "allocatable", query: fmt.Sprintf(`kube_node_status_allocatable{node=~%q,resource="cpu",unit="core"}`, name)},
				{panel: 1, label: "allocatable", query: fmt.Sprintf(`kube_node_status_allocatable{node=~%q,resource="memory",unit="byte"}`, name)},
			},
		}
		return plan, true
	}
	return metricPlan{}, false
}

// containerSource is a connection that can list a pod's containers with their
// requests and limits. A test's source need not have it: a page without them is
// a page without its reference lines, not an error.
type containerSource interface {
	PodContainers(ctx context.Context, namespace, pod string) ([]kube.Container, error)
}

// tickMetrics asks the Prometheus for the metrics of the object the panel shows,
// while the metrics page shows it: one request at a time, on the window's own
// rhythm, and never for an object whose kind has no such metrics.
func (s *State) tickMetrics() {
	if s.prom == nil || !s.detailOpen || s.detailTab != metricsTab || s.detail == nil {
		return
	}
	if _, _, _, ok := s.metricsFor(); !ok {
		return
	}
	if s.metrics.busy {
		return
	}
	w := windowAt(s.metricsWindowIdx)
	now := time.Now()
	key := s.detail.Namespace + "/" + s.detail.Name
	same := s.metrics.key == key && s.metrics.window.label == w.label
	if same && time.Since(s.metrics.asked) < w.every {
		// The page is asked on the window's rhythm, refusals included: a page
		// left open must not hammer a Prometheus that keeps saying no.
		return
	}
	detail := s.detail
	kind := s.detailKind()
	gen := s.metricGen
	prom := s.prom
	s.metrics.busy = true
	s.metrics.key, s.metrics.err, s.metrics.asked = key, "", now
	namespace, name := detail.Namespace, detail.Name
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
		defer cancel()
		var containers []kube.Container
		if strings.EqualFold(strings.TrimSuffix(kind, "s"), "pod") {
			if src, ok := s.src.(containerSource); ok {
				// A failed read costs the page its reference lines, not its
				// charts: the numbers are the Prometheus's business.
				if list, err := src.PodContainers(ctx, namespace, name); err == nil {
					containers = list
				}
			}
		}
		answer := metricAnswer{gen: gen, key: key, window: w, from: now.Add(-w.span), to: now}
		plan, ok := metricPlanFor(kind, namespace, name, w, containers)
		if !ok {
			answer.err = fmt.Errorf("no metrics for a %s", kind)
			s.metricAsk <- answer
			if wake := s.wake; wake != nil {
				wake()
			}
			return
		}
		panels, warnings := s.runMetricPlan(ctx, prom, plan, answer.from, answer.to, w.step)
		answer.panels, answer.warnings = panels, warnings
		s.metricAsk <- answer
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// runMetricPlan asks every question of a plan, one at a time: a Prometheus that
// is slow should not be asked several at once from a drawer. A question that
// fails leaves its own panel saying so while the others are drawn, and the
// warnings of every answer are collected for the page to show.
func (s *State) runMetricPlan(ctx context.Context, prom *metrics.Client, plan metricPlan,
	from, to time.Time, step time.Duration) ([]metricPanel, []string) {
	panels := plan.panels
	var warnings []string
	seen := map[string]bool{}
	addWarnings := func(list []string) {
		for _, warning := range list {
			if warning != "" && !seen[warning] {
				seen[warning] = true
				warnings = append(warnings, warning)
			}
		}
	}
	for i, query := range plan.queries {
		series, warned, err := prom.QueryWithWarnings(ctx, query, from, to, step)
		addWarnings(warned)
		if err != nil {
			panels[i].err = err.Error()
			continue
		}
		panels[i].series = series
	}
	for _, ref := range plan.refs {
		series, warned, err := prom.QueryWithWarnings(ctx, ref.query, from, to, step)
		addWarnings(warned)
		if err != nil || len(series) == 0 {
			// A cluster that keeps no such series has no line to draw, which is
			// not an error: without kube-state-metrics there is no allocatable.
			continue
		}
		panels[ref.panel].refs = append(panels[ref.panel].refs, metricRef{ref.label, lastValue(series)})
	}
	return panels, warnings
}

// lastValue reads the value a reference line is drawn at: the highest of the
// last samples, since a reference that moved within the window is drawn where it
// stands now.
func lastValue(series []metrics.Series) float64 {
	var high float64
	for _, line := range series {
		if len(line.Points) == 0 {
			continue
		}
		if value := line.Points[len(line.Points)-1].Value; value > high {
			high = value
		}
	}
	return high
}

// applyMetrics takes what the background brought from the Prometheus. An answer
// about another object, another window or another cluster is dropped: the page
// shows what it is of.
func (s *State) applyMetrics(answer metricAnswer) {
	if answer.gen != s.metricGen {
		return
	}
	if s.detail == nil || s.detail.Namespace+"/"+s.detail.Name != answer.key ||
		answer.window.label != windowAt(s.metricsWindowIdx).label {
		// The panel moved on while the answer was on its way: the request is
		// over, and the next frame asks about what is shown now.
		s.metrics.busy = false
		return
	}
	s.metrics.busy = false
	s.metrics.key, s.metrics.window = answer.key, answer.window
	s.metrics.from, s.metrics.to = answer.from, answer.to
	if answer.err != nil {
		s.metrics.err = answer.err.Error()
		s.metrics.panels, s.metrics.warnings = nil, nil
		crashlog.Errorf("metrics of %s: %v", answer.key, answer.err)
		return
	}
	s.metrics.err, s.metrics.panels, s.metrics.warnings = "", answer.panels, answer.warnings
	// A Prometheus that refused every question has one thing to say, not the
	// same refusal four times over the four charts: the page says it once.
	failed := 0
	for _, panel := range answer.panels {
		if panel.err != "" {
			failed++
		}
	}
	if failed > 0 && failed == len(answer.panels) {
		s.metrics.err = answer.panels[0].err
		s.metrics.panels = nil
		crashlog.Errorf("metrics of %s: %s", answer.key, s.metrics.err)
	}
}

// forgetMetrics drops what the panel showed of another object's metrics.
func (s *State) forgetMetrics() {
	s.metricGen++
	s.metrics = metricCharts{window: windowAt(s.metricsWindowIdx)}
}

// metricsTab is the panel's third page: the object's CPU, memory and network
// over the window chosen, the requests and limits they are read against, or what
// keeps them from being drawn.
func (s *State) metricsTab(c *ui.Context) {
	t := c.Theme()
	if s.detail == nil {
		return
	}
	if _, _, _, ok := s.metricsFor(); !ok {
		s.note(c, "No metrics for this kind",
			"Kubelens draws metrics for pods and nodes, where the kubelet and node-exporter write them.")
		return
	}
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
	ui.Column(c).Grow(1).Children(func() {
		// The window is chosen here rather than in Settings: it is a question
		// about this chart, asked while reading it.
		ui.Row(c).Padding(10, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Window").FontSize(11).TextColor(t.TextMuted)
			chosen := s.metricsWindowIdx
			if ui.Segmented(c, &chosen, "15m", "1h", "6h", "24h").Changed() && chosen != s.metricsWindowIdx {
				s.metricsWindowIdx = chosen
				// Another window is another question: the answer on screen is
				// not about it.
				s.metrics.asked = time.Time{}
				s.metrics.key = ""
				s.persist()
				s.tickMetrics()
			}
		})
		ui.Divider(c)
		s.metricsBody(c, w)
	})
}

// metricsBody draws what the window answered, or why it could not be asked.
func (s *State) metricsBody(c *ui.Context, w metricsWindow) {
	t := c.Theme()
	key := s.detail.Namespace + "/" + s.detail.Name
	switch {
	case s.metrics.err != "":
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(12, 14).Gap(8).Children(func() {
				ui.Text(c, "The Prometheus did not answer").FontSize(13).Bold().TextColor(t.Danger)
				ui.Text(c, s.metrics.err).FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, s.prom.Address()).FontSize(11).TextColor(t.TextMuted)
				if ui.Button(c, "Try again").Clicked() {
					s.metrics.asked = time.Time{}
					s.tickMetrics()
				}
			})
		})
	case s.metrics.panels == nil || s.metrics.key != key || s.metrics.window.label != w.label:
		s.note(c, "Reading the metrics",
			"Asking "+s.prom.Address()+" for the last "+w.label+".")
	default:
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(12, 14).Gap(12).Children(func() {
				for i := range s.metrics.panels {
					s.metricPanelChart(c, &s.metrics.panels[i], s.metrics.from, s.metrics.to)
				}
				ui.Text(c, fmt.Sprintf("%s · %s, refreshed every %s",
					s.prom.Address(), w.label, promTime(w.every))).FontSize(10).TextColor(t.TextMuted)
				for _, warning := range s.metrics.warnings {
					ui.Text(c, "prometheus: "+warning).FontSize(10).TextColor(t.Warning)
				}
			})
		})
	}
}

// detailKind is the kind of the object the panel shows: the object's own when it
// names one, else the tab's, which a test's fake may be the only one to know.
func (s *State) detailKind() string {
	if s.detail != nil && s.detail.Kind != "" {
		return s.detail.Kind
	}
	return s.kind
}

// chartPalette is the colors a chart draws its series in: the series first, so
// two lines of a pod are told apart before a threshold is read.
func chartPalette(t *ui.Theme) []ui.Color {
	return []ui.Color{t.Accent, t.Warning, t.Success, t.Danger}
}

// metricPanelChart draws one panel: a line per series, the reference lines it is
// read against, and the value the first line ends at.
func (s *State) metricPanelChart(c *ui.Context, panel *metricPanel, from, to time.Time) {
	t := c.Theme()
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, panel.title).FontSize(12).FontWeight(550)
		if panel.err != "" {
			ui.Text(c, panel.err).FontSize(11).TextColor(t.Danger)
			return
		}
		series := panel.series
		if len(series) == 0 {
			ui.Text(c, panel.empty).FontSize(11).TextColor(t.TextMuted)
			return
		}
		if panel.combine && len(series) > 1 {
			series = append(append([]metrics.Series(nil), series...), totalSeries(series))
		}
		var high float64
		low := from
		end := to
		first := true
		for _, line := range series {
			for _, point := range line.Points {
				if point.Value > high {
					high = point.Value
				}
				if first || point.At.Before(low) {
					low = point.At
				}
				if first || point.At.After(end) {
					end = point.At
				}
				first = false
			}
		}
		// A threshold far above the usage would flatten the line onto the axis:
		// one within twenty times the usage is drawn in the scale, one beyond it
		// is only named in the legend.
		used := high
		if used <= 0 {
			used = 1
		}
		for _, ref := range panel.refs {
			if ref.value > 0 && ref.value <= used*20 && ref.value > high {
				high = ref.value
			}
		}
		if high <= 0 {
			high = 1
		}
		y := chart.NewLinear(0, high).Nice(4)
		y.Format = panel.axis
		ticks := y.Ticks(4)
		x := chart.NewTime(low, end)
		span := float32(end.Sub(low))
		if span <= 0 {
			span = 1
		}
		palette := chartPalette(t)
		chart.Plot(c, chart.Axes{Left: ticks, Bottom: x.Ticks(3)}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				for _, tick := range ticks {
					p.Line(r.X, chart.Y(r, tick.At), r.X+r.W, chart.Y(r, tick.At), 1, t.Border)
				}
				for _, ref := range panel.refs {
					if ref.value <= 0 || ref.value > high {
						continue
					}
					dashedLine(p, r, chart.Y(r, float32(ref.value)), t.TextMuted)
				}
				for i, line := range series {
					xs := make([]float32, len(line.Points))
					ys := make([]float32, len(line.Points))
					for j, point := range line.Points {
						xs[j] = float32(point.At.Sub(low)) / span
						ys[j] = y.At(point.Value)
					}
					width := float32(1.5)
					if line.Labels["total"] != "" {
						width = 2.5
					}
					p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), width, palette[i%len(palette)])
				}
			})
		}).Height(150).Label(panel.title + " · " + timeRange(low, end))
		legend := make([]string, 0, len(series)+len(panel.refs))
		for _, line := range series {
			legend = append(legend, line.Name())
		}
		for _, ref := range panel.refs {
			label := ref.label
			if ref.value > high {
				label += " (above this chart)"
			}
			legend = append(legend, fmt.Sprintf("%s %s", label, panel.format(ref.value)))
		}
		ui.Row(c).Gap(10).Children(func() {
			for i := 0; i < len(series); i++ {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(8).Height(8).Radius(2).Background(palette[i%len(palette)])
					ui.Text(c, legend[i]).FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
			}
			for i := range panel.refs {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(8).Height(2).Background(t.TextMuted)
					ui.Text(c, legend[len(series)+i]).FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
			}
		})
		last := series[0]
		if len(last.Points) > 0 {
			ui.Text(c, panel.format(last.Points[len(last.Points)-1].Value)).FontSize(11).TextColor(t.TextMuted)
		}
	})
}

// dashedLine draws a reference line across a chart: a solid line would read as
// another series, and the legend says which series are which.
func dashedLine(p *ui.Painter, r ui.Rect, y float32, color ui.Color) {
	const dash, gap = 6, 4
	for x := r.X; x < r.X+r.W; x += dash + gap {
		to := x + dash
		if to > r.X+r.W {
			to = r.X + r.W
		}
		p.Line(x, y, to, y, 1, color)
	}
}

// totalSeries sums the samples of the series into one line, for a pod whose
// containers are the answer's detail rather than its question. Points are on the
// same grid, so the sum is per timestamp; a timestamp only some series have is
// still summed over those that do.
func totalSeries(series []metrics.Series) metrics.Series {
	sums := map[int64]float64{}
	order := make([]int64, 0, len(series[0].Points))
	for _, line := range series {
		for _, point := range line.Points {
			at := point.At.Unix()
			if _, seen := sums[at]; !seen {
				order = append(order, at)
			}
			sums[at] += point.Value
		}
	}
	slices.Sort(order)
	points := make([]metrics.Point, 0, len(order))
	for _, at := range order {
		points = append(points, metrics.Point{At: time.Unix(at, 0), Value: sums[at]})
	}
	return metrics.Series{
		Labels: map[string]string{"container": "pod", "total": "pod"},
		Points: points,
	}
}

// formatCores writes CPU as cores, which is how the kubelet counts it.
func formatCores(value float64) string {
	if value < 0.001 {
		return fmt.Sprintf("%.2f mCPU", value*1000)
	}
	return fmt.Sprintf("%.3f cores", value)
}

// formatBytes writes memory in the units a person reads it in.
func formatBytes(value float64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%.0f B", value)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	scaled, i := value, 0
	for scaled >= unit && i < len(units)-1 {
		scaled /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", scaled, units[i-1])
}

// formatRate writes a byte rate in the units a person reads it in.
func formatRate(value float64) string {
	return formatBytes(value) + "/s"
}

// formatAxis labels a chart's ticks shortly: the unit is in the title, and a
// tick that repeats it makes every label long.
func formatAxis(value float64) string {
	return strconv.FormatFloat(value, 'g', 3, 64)
}

// timeRange names the window a chart drew, as a person reads it.
func timeRange(from, to time.Time) string {
	span := to.Sub(from)
	switch {
	case span < time.Minute:
		return fmt.Sprintf("%ds", int(span.Seconds()))
	case span < time.Hour:
		return fmt.Sprintf("%dm", int(span.Minutes()))
	}
	return fmt.Sprintf("%.1fh", span.Hours())
}
