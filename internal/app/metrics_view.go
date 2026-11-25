package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/metrics"
)

// The metrics page asks a Prometheus for the object it shows every half minute,
// over the last quarter hour: long enough to see a spike, short enough to read.
const (
	metricsEvery  = 30 * time.Second
	metricsWindow = 15 * time.Minute
	metricsStep   = 15 * time.Second
	// metricsTab is the panel page that draws them, after Overview and YAML.
	metricsTab = 2
)

// metricCharts is what the panel shows of one object's metrics: the series the
// Prometheus answered, or why it did not.
type metricCharts struct {
	key    string // namespace/name of the object they are of
	from   time.Time
	to     time.Time
	cpu    []metrics.Series
	memory []metrics.Series
	err    string
	busy   bool
	asked  time.Time
}

// metricAnswer is what the background brought from the Prometheus.
type metricAnswer struct {
	gen    int
	key    string
	from   time.Time
	to     time.Time
	cpu    []metrics.Series
	memory []metrics.Series
	err    error
}

// metricQueries names the two PromQL queries of an object's charts: its CPU and
// its memory, as the kubelet and node-exporter write them. The kind may be the
// object's own ("Pod") or the tab's ("Pods").
func metricQueries(kind, namespace, name string) (cpu, memory string, ok bool) {
	switch strings.ToLower(strings.TrimSuffix(kind, "s")) {
	case "pod":
		cpu = fmt.Sprintf(`rate(container_cpu_usage_seconds_total{namespace=%q,pod=%q,container!=""}[2m])`, namespace, name)
		memory = fmt.Sprintf(`container_memory_working_set_bytes{namespace=%q,pod=%q,container!=""}`, namespace, name)
	case "node":
		cpu = fmt.Sprintf(`1 - avg by (instance) (rate(node_cpu_seconds_total{mode="idle",instance=~%q}[2m]))`, name+".*")
		memory = fmt.Sprintf(`node_memory_MemTotal_bytes{instance=~%q} - node_memory_MemAvailable_bytes{instance=~%q}`, name+".*", name+".*")
	default:
		return "", "", false
	}
	return cpu, memory, true
}

// detailKind is the kind of the object the panel shows: the object's own when it
// names one, else the tab's, which a test's fake may be the only one to know.
func (s *State) detailKind() string {
	if s.detail != nil && s.detail.Kind != "" {
		return s.detail.Kind
	}
	return s.kind
}

// metricsFor returns the queries of the object the panel shows.
func (s *State) metricsFor() (cpu, memory string, ok bool) {
	if s.detail == nil {
		return "", "", false
	}
	return metricQueries(s.detailKind(), s.detail.Namespace, s.detail.Name)
}

// tickMetrics asks the Prometheus for the metrics of the object the panel shows,
// while the metrics page shows it: one request at a time, once every half
// minute, and never for an object whose kind has no such metrics.
func (s *State) tickMetrics() {
	if s.prom == nil || !s.detailOpen || s.detailTab != metricsTab || s.detail == nil {
		return
	}
	detail := s.detail
	cpu, memory, ok := s.metricsFor()
	if !ok {
		return
	}
	key := detail.Namespace + "/" + detail.Name
	if s.metrics.busy {
		return
	}
	if s.metrics.key == key && s.metrics.err == "" && time.Since(s.metrics.asked) < metricsEvery {
		return
	}
	if s.metrics.key == key && s.metrics.err != "" && time.Since(s.metrics.asked) < metricsEvery {
		// A Prometheus that refused is asked again on the same rhythm, not on
		// every frame: a page left open would otherwise hammer it.
		return
	}
	now := time.Now()
	from := now.Add(-metricsWindow)
	s.metrics.busy = true
	s.metrics.key, s.metrics.err, s.metrics.asked = key, "", now
	gen := s.metricGen
	prom := s.prom
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, 12*time.Second)
		defer cancel()
		answer := metricAnswer{gen: gen, key: key, from: from, to: now}
		var err error
		// One query at a time: a Prometheus that is slow should not be asked
		// two questions at once from a drawer.
		if answer.cpu, err = prom.Query(ctx, cpu, from, now, metricsStep); err != nil {
			answer.err = err
		} else if answer.memory, err = prom.Query(ctx, memory, from, now, metricsStep); err != nil {
			answer.err = err
		}
		s.metricAsk <- answer
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// applyMetrics takes what the background brought from the Prometheus. An answer
// about another object or another cluster is dropped: the page shows the object
// it is of.
func (s *State) applyMetrics(answer metricAnswer) {
	if answer.gen != s.metricGen {
		return
	}
	if s.detail == nil || s.detail.Namespace+"/"+s.detail.Name != answer.key {
		// The panel moved on while the answer was on its way: the request is
		// over, and the next frame asks about the object shown now.
		s.metrics.busy = false
		return
	}
	s.metrics.busy = false
	s.metrics.key, s.metrics.from, s.metrics.to = answer.key, answer.from, answer.to
	if answer.err != nil {
		s.metrics.err = answer.err.Error()
		s.metrics.cpu, s.metrics.memory = nil, nil
		crashlog.Errorf("metrics of %s: %v", answer.key, answer.err)
		return
	}
	s.metrics.err, s.metrics.cpu, s.metrics.memory = "", answer.cpu, answer.memory
}

// forgetMetrics drops what the panel showed of another object's metrics.
func (s *State) forgetMetrics() {
	s.metricGen++
	s.metrics = metricCharts{}
}

// metricsTab is the panel's third page: the object's CPU and memory over the
// last quarter hour, or what keeps them from being drawn.
func (s *State) metricsTab(c *ui.Context) {
	t := c.Theme()
	if s.detail == nil {
		return
	}
	if _, _, ok := s.metricsFor(); !ok {
		s.note(c, "No metrics for this kind",
			"Kubelens draws metrics for pods and nodes, where the kubelet and node-exporter write them.")
		return
	}
	if s.prom == nil {
		s.note(c, "No Prometheus configured",
			"Set prometheusUrl in "+settingsPathHint()+" to the Prometheus that scrapes this cluster, "+
				"or start Kubelens with KUBELENS_PROMETHEUS=http://host:9090, and open this page again.")
		return
	}
	if s.metrics.err != "" {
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
		return
	}
	if s.metrics.busy && s.metrics.key != s.detail.Namespace+"/"+s.detail.Name {
		s.note(c, "Reading the metrics", "Asking "+s.prom.Address()+" for the last 15 minutes.")
		return
	}
	if s.metrics.key != s.detail.Namespace+"/"+s.detail.Name {
		s.note(c, "Reading the metrics", "Asking "+s.prom.Address()+" for the last 15 minutes.")
		return
	}
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 14).Gap(10).Children(func() {
			s.metricChart(c, "CPU · cores", s.metrics.cpu, formatCores, formatAxis)
			s.metricChart(c, "Memory", s.metrics.memory, formatBytes, formatBytes)
			ui.Text(c, fmt.Sprintf("%s · %s, every %s",
				s.prom.Address(), metricsWindow, metricsStep)).FontSize(10).TextColor(t.TextMuted)
		})
	})
}

// metricChart draws one line chart: a line per series over the window the
// Prometheus answered, on a scale of its own and with round ticks, or a note
// when the cluster keeps no such series.
func (s *State) metricChart(c *ui.Context, title string, series []metrics.Series,
	format, axis func(float64) string) {
	t := c.Theme()
	if len(series) == 0 {
		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(12).FontWeight(550)
			ui.Text(c, "no samples in the last 15 minutes").FontSize(11).TextColor(t.TextMuted)
		})
		return
	}
	var high float64
	from, to := s.metrics.from, s.metrics.to
	first := true
	for _, line := range series {
		for _, point := range line.Points {
			if point.Value > high {
				high = point.Value
			}
			// The line spans the samples that came, not the window that was
			// asked for: a Prometheus that keeps an hour of a metric would
			// otherwise draw a line at the far edge of nothing.
			if first || point.At.Before(from) {
				from = point.At
			}
			if first || point.At.After(to) {
				to = point.At
			}
			first = false
		}
	}
	if high <= 0 {
		high = 1
	}
	y := chart.NewLinear(0, high).Nice(4)
	y.Format = axis
	ticks := y.Ticks(4)
	x := chart.NewTime(from, to)
	span := float32(to.Sub(from))
	if span <= 0 {
		span = 1
	}
	palette := []ui.Color{t.Accent, t.Warning, t.Success, t.Danger}
	chart.Plot(c, chart.Axes{Left: ticks, Bottom: x.Ticks(3)}, func(area ui.Element) {
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, tick := range ticks {
				p.Line(r.X, chart.Y(r, tick.At), r.X+r.W, chart.Y(r, tick.At), 1, t.Border)
			}
			for i, line := range series {
				xs := make([]float32, len(line.Points))
				ys := make([]float32, len(line.Points))
				for j, point := range line.Points {
					xs[j] = float32(point.At.Sub(from)) / span
					ys[j] = y.At(point.Value)
				}
				p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2, palette[i%len(palette)])
			}
		})
	}).Height(150).Label(title + " · " + timeRange(from, to))
	if len(series) > 1 {
		ui.Row(c).Gap(10).Children(func() {
			for i, line := range series {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(8).Height(8).Radius(2).Background(palette[i%len(palette)])
					ui.Text(c, line.Name()).FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
			}
		})
	}
	last := series[0].Points[len(series[0].Points)-1].Value
	ui.Text(c, format(last)).FontSize(11).TextColor(t.TextMuted)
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
