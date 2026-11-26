package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
)

// cpuAnswer is what a Prometheus answers for a pod's CPU: two containers, two
// samples each.
const cpuAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
 {"metric":{"container":"app","pod":"api-7d9f2c-2kx"},"values":[[1764000000,"0.25"],[1764000015,"0.5"]]},
 {"metric":{"container":"sidecar","pod":"api-7d9f2c-2kx"},"values":[[1764000000,"0.1"],[1764000015,"0.25"]]}
]}}`

// memoryAnswer is what it answers for the pod's memory.
const memoryAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
 {"metric":{"container":"app","pod":"api-7d9f2c-2kx"},"values":[[1764000000,"524288"],[1764000015,"1048576"]]}
]}}`

// rateAnswer is what it answers for one direction of the pod's network.
const rateAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
 {"metric":{"pod":"api-7d9f2c-2kx"},"values":[[1764000000,"1024"],[1764000015,"2048"]]}
]}}`

// emptyAnswer is a Prometheus that keeps no such series.
const emptyAnswer = `{"status":"success","data":{"resultType":"matrix","result":[]}}`

// askedQuery is one question a fake Prometheus was asked: what it was and how
// finely it was to be sampled.
type askedQuery struct {
	query string
	step  string
	span  int64
}

// prometheusAnswers is a fake Prometheus that answers by the metric a query
// names, records every question, and may be told to warn.
type prometheusAnswers struct {
	server   *httptest.Server
	mu       sync.Mutex
	asked    []askedQuery
	warnings []string
	// refuse makes every answer an error with this type.
	refuse string
}

// newPrometheus is a Prometheus that answers the queries of the metrics page.
func newPrometheus(t *testing.T) *prometheusAnswers {
	t.Helper()
	p := &prometheusAnswers{}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("query")
		p.mu.Lock()
		p.asked = append(p.asked, askedQuery{
			query: query,
			step:  r.URL.Query().Get("step"),
			span:  spanOf(r),
		})
		warnings, refuse := p.warnings, p.refuse
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if refuse != "" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"status":"error","errorType":%q,"error":"invalid parameter \"query\""}`, refuse)
			return
		}
		answer := cpuAnswer
		switch {
		case strings.Contains(query, "container_memory_working_set_bytes"):
			answer = memoryAnswer
		case strings.Contains(query, "container_network_"):
			answer = rateAnswer
		case strings.Contains(query, "node_"):
			answer = emptyAnswer
		}
		if len(warnings) > 0 {
			list := make([]string, 0, len(warnings))
			for _, warning := range warnings {
				list = append(list, fmt.Sprintf("%q", warning))
			}
			answer = strings.Replace(answer, `{"status":"success",`,
				`{"status":"success","warnings":[`+strings.Join(list, ",")+`],`, 1)
		}
		fmt.Fprint(w, answer)
	}))
	t.Cleanup(p.server.Close)
	return p
}

// spanOf is how much of the past a question asked for, in seconds.
func spanOf(r *http.Request) int64 {
	start, end := r.URL.Query().Get("start"), r.URL.Query().Get("end")
	var from, to int64
	fmt.Sscanf(start, "%d", &from)
	fmt.Sscanf(end, "%d", &to)
	return to - from
}

// count is how many questions the Prometheus was asked.
func (p *prometheusAnswers) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.asked)
}

// last is the question asked last, and whether there was one.
func (p *prometheusAnswers) last() (askedQuery, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.asked) == 0 {
		return askedQuery{}, false
	}
	return p.asked[len(p.asked)-1], true
}

// waitingForAnswers drives the state until the Prometheus answered, or fails.
func waitingForAnswers(t *testing.T, s *State) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		// An answer is in when the ask is over; it may hold no series at all,
		// which the page says rather than draws.
		if !s.metrics.busy && !s.metrics.asked.IsZero() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no answer from the Prometheus: busy %v, error %q", s.metrics.busy, s.metrics.err)
}

// openMetricsTab opens the chosen pod's panel on its metrics page.
func openMetricsTab(t *testing.T, s *State) {
	t.Helper()
	s.rowIdx = 0
	s.detailTab = metricsTab
	s.openDetail()
	s.detailTab = metricsTab
}

func TestTheMetricsPageDrawsWhatThePrometheusAnswered(t *testing.T) {
	prom := newPrometheus(t)
	s, _ := testState(t)
	s.src.(*fakeSource).containers = []kube.Container{
		{Name: "app", CPURequest: 0.5, CPULimit: 1, MemoryRequest: 128 << 20, MemoryLimit: 256 << 20},
		{Name: "sidecar", CPURequest: 0.25},
	}
	s.prom = metrics.New(prom.server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)

	// CPU, memory, network in, network out: the pod's page asks four.
	if got := prom.count(); got != 4 {
		t.Errorf("%d queries, want four", got)
	}
	if len(s.metrics.panels) != 4 {
		t.Fatalf("%d panels, want four", len(s.metrics.panels))
	}
	if got := len(s.metrics.panels[0].series); got != 2 {
		t.Errorf("%d CPU series, want two containers", got)
	}
	if got := len(s.metrics.panels[1].series); got != 1 {
		t.Errorf("%d memory series, want one", got)
	}
	// The containers' requests and limits are the lines the usage is read
	// against, summed over the pod.
	cpuRefs := s.metrics.panels[0].refs
	if len(cpuRefs) != 2 || cpuRefs[0].value != 0.75 || cpuRefs[1].value != 1 {
		t.Errorf("CPU reference lines = %+v, want requested 0.75 and limit 1", cpuRefs)
	}
	memoryRefs := s.metrics.panels[1].refs
	if len(memoryRefs) != 2 || memoryRefs[0].value != 128<<20 || memoryRefs[1].value != 256<<20 {
		t.Errorf("memory reference lines = %+v", memoryRefs)
	}

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"CPU", "Memory", "Network in", "Network out",
		"app", "sidecar", "0.500 cores", "1.0 MiB", "requested", "limit", "Window"} {
		if !tt.HasText(want) {
			t.Errorf("the metrics page has no %q; texts %q", want, tt.Texts())
		}
	}
}

// The page asks once and leaves the Prometheus alone until its window's rhythm
// is due, and stops asking when the panel closes.
func TestTheMetricsPageAsksOnlyWhileItShows(t *testing.T) {
	prom := newPrometheus(t)
	s, _ := testState(t)
	s.prom = metrics.New(prom.server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)

	for i := 0; i < 5; i++ {
		s.flush()
	}
	if got := prom.count(); got != 4 {
		t.Errorf("%d queries while the page sat open, want the four of the first ask", got)
	}

	s.closeDetail()
	for i := 0; i < 5; i++ {
		s.flush()
	}
	if got := prom.count(); got != 4 {
		t.Errorf("%d queries after the panel closed, want no more", got)
	}
}

func TestTheMetricsPageSaysWhereToPointAPrometheus(t *testing.T) {
	s, _ := testState(t)
	openMetricsTab(t, s)
	s.flush()
	if s.prom != nil {
		t.Fatalf("the test's window reads %q, want no Prometheus", s.prom.Address())
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Metrics", "No Prometheus configured", "prometheusUrl", "KUBELENS_PROMETHEUS"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
}

func TestTheMetricsPageReportsWhatPrometheusRefused(t *testing.T) {
	prom := newPrometheus(t)
	prom.refuse = "bad_data"
	s, _ := testState(t)
	s.prom = metrics.New(prom.server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)
	if !strings.Contains(s.metrics.err, "bad_data") {
		t.Fatalf("error %q, want what the Prometheus refused with", s.metrics.err)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"The Prometheus did not answer", "Try again", "bad_data"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
}

// Only the kinds whose metrics a Prometheus keeps get the page: a deployment's
// panel has two, as it always had.
func TestTheMetricsPageIsForPodsAndNodesOnly(t *testing.T) {
	plan, ok := metricPlanFor("Pod", "default", "api-1", windowAt(0), nil)
	if !ok || len(plan.queries) != 4 ||
		!strings.Contains(plan.queries[0], "container_cpu_usage_seconds_total") ||
		!strings.Contains(plan.queries[1], "container_memory_working_set_bytes") ||
		!strings.Contains(plan.queries[2], "container_network_receive_bytes_total") ||
		!strings.Contains(plan.queries[3], "container_network_transmit_bytes_total") {
		t.Errorf("a pod's plan = %+v", plan.queries)
	}
	if plan, ok := metricPlanFor("Node", "", "worker-1", windowAt(0), nil); !ok ||
		!strings.Contains(plan.queries[0], "node_cpu_seconds_total") ||
		!strings.Contains(plan.queries[1], "node_memory_MemTotal_bytes") ||
		len(plan.refs) != 2 {
		t.Errorf("a node's plan = %+v", plan)
	}
	if _, ok := metricPlanFor("Deployment", "default", "api", windowAt(0), nil); ok {
		t.Error("a deployment has a metrics page, want none")
	}
}

// The chart says the cluster keeps no such series rather than drawing an empty
// line as if the object used nothing.
func TestAnEmptyAnswerIsSaidNotDrawn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, emptyAnswer)
	}))
	defer server.Close()
	s, _ := testState(t)
	s.prom = metrics.New(server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)
	if s.metrics.err != "" {
		t.Fatalf("error %q, want the empty answer to be no error", s.metrics.err)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("no CPU samples for this pod") {
		t.Errorf("the page drew a chart with nothing in it; texts %q", tt.Texts())
	}
}

// A Prometheus that answers with a warning had something to say about the query
// it still answered: a chart missing a line says why rather than looking empty.
func TestWhatThePrometheusWarmedAboutIsShown(t *testing.T) {
	prom := newPrometheus(t)
	prom.warnings = []string{"metric name not found, returning empty result"}
	s, _ := testState(t)
	s.prom = metrics.New(prom.server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("metric name not found") {
		t.Errorf("the page kept the warning to itself; texts %q", tt.Texts())
	}
}

// The window decides how finely the charts sample and how much of the past they
// cover: the same rhythm for a day would be thousands of points.
func TestTheWindowDecidesTheStepAndTheRhythm(t *testing.T) {
	quarter := windowAt(windowIndexOf("15m"))
	if quarter.span != 15*time.Minute || quarter.step != 15*time.Second || quarter.every != 30*time.Second {
		t.Errorf("the quarter hour = %+v", quarter)
	}
	if got := quarter.rateWindow(); got != 2*time.Minute {
		t.Errorf("the quarter hour's rate covers %v, want two minutes", got)
	}
	day := windowAt(windowIndexOf("24h"))
	if day.span != 24*time.Hour || day.step != 15*time.Minute || day.every != 5*time.Minute {
		t.Errorf("the day = %+v", day)
	}
	if got := day.rateWindow(); got != 15*time.Minute {
		t.Errorf("the day's rate covers %v, want its own step", got)
	}
	if got := windowAt(windowIndexOf("nonsense")); got.label != "15m" {
		t.Errorf("an unknown window = %q, want the default", got.label)
	}
}

// Choosing a window is choosing a question: the page asks again, over the new
// span and with the new step, and the choice outlives the window.
func TestAnotherWindowAsksAgainOverTheNewSpan(t *testing.T) {
	prom := newPrometheus(t)
	s, _ := testState(t)
	s.prom = metrics.New(prom.server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)

	s.metricsWindowIdx = windowIndexOf("1h")
	s.metrics.key, s.metrics.asked = "", time.Time{}
	s.flush()
	waitingForAnswers(t, s)
	last, ok := prom.last()
	if !ok {
		t.Fatal("the page asked nothing for the new window")
	}
	if last.step != "60" {
		t.Errorf("the hour is sampled every %s seconds, want a minute", last.step)
	}
	if last.span < int64((time.Hour-time.Minute).Seconds()) || last.span > int64(time.Hour.Seconds()) {
		t.Errorf("the hour's question spans %d seconds, want an hour", last.span)
	}
	if got := s.settings().MetricsWindow; got != "1h" {
		t.Errorf("the settings keep window %q, want 1h", got)
	}
}

// Clicking a window on the page is choosing another question: it asks again
// over the new span, with the step that window needs.
func TestClickingAWindowAsksAgainOverIt(t *testing.T) {
	prom := newPrometheus(t)
	s, _ := testState(t)
	s.prom = metrics.New(prom.server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)

	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("6h"); err != nil {
		t.Fatalf("click the six-hour window: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.metrics.window.label == "6h" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := s.metrics.window.label; got != "6h" {
		t.Fatalf("the page shows the %q window after a click, want 6h", got)
	}
	last, ok := prom.last()
	if !ok {
		t.Fatal("the page asked nothing for the six-hour window")
	}
	if last.step != "300" {
		t.Errorf("six hours are sampled every %s seconds, want five minutes", last.step)
	}
	if got := s.settings().MetricsWindow; got != "6h" {
		t.Errorf("the settings keep window %q after a click, want 6h", got)
	}
}

// A pod with several containers is summed into one line as well: the pod's own
// usage is the question, its containers are the answer's detail.
func TestAPodsContainersAreSummedInOneLine(t *testing.T) {
	series := []metrics.Series{
		{Labels: map[string]string{"container": "app"}, Points: []metrics.Point{
			{At: time.Unix(1764000000, 0), Value: 0.25},
			{At: time.Unix(1764000015, 0), Value: 0.5},
		}},
		{Labels: map[string]string{"container": "sidecar"}, Points: []metrics.Point{
			{At: time.Unix(1764000000, 0), Value: 0.1},
			{At: time.Unix(1764000015, 0), Value: 0.25},
		}},
	}
	total := totalSeries(series)
	if total.Name() != "pod" {
		t.Errorf("the summed line is named %q, want pod", total.Name())
	}
	if len(total.Points) != 2 || total.Points[0].Value != 0.35 || total.Points[1].Value != 0.75 {
		t.Errorf("the summed line = %+v", total.Points)
	}
}

// CPU is counted in cores and memory in bytes, as the kubelet counts them, and a
// rate in the byte scale a person reads.
func TestMetricUnitsReadLikeKubernetes(t *testing.T) {
	cores := map[float64]string{0.0005: "0.50 mCPU", 0.25: "0.250 cores"}
	for value, want := range cores {
		if got := formatCores(value); got != want {
			t.Errorf("formatCores(%v) = %q, want %q", value, got, want)
		}
	}
	bytes := map[float64]string{1024: "1.0 KiB", 1048576: "1.0 MiB", 134217728: "128.0 MiB"}
	for value, want := range bytes {
		if got := formatBytes(value); got != want {
			t.Errorf("formatBytes(%v) = %q, want %q", value, got, want)
		}
	}
	if got := formatRate(2048); got != "2.0 KiB/s" {
		t.Errorf("formatRate(2048) = %q, want 2.0 KiB/s", got)
	}
}
