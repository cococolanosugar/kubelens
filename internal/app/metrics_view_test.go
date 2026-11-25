package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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

// metricsPrometheus is a Prometheus that answers the CPU query with cpu and the
// memory query with memory, and counts the queries it was asked.
func metricsPrometheus(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var asked atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Query().Get("query"), "container_memory_working_set_bytes") {
			fmt.Fprint(w, memoryAnswer)
			return
		}
		fmt.Fprint(w, cpuAnswer)
	}))
	t.Cleanup(server.Close)
	return server, &asked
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
	server, asked := metricsPrometheus(t)
	s, _ := testState(t)
	s.prom = metrics.New(server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)

	if asked.Load() != 2 {
		t.Errorf("%d queries, want the CPU and the memory one", asked.Load())
	}
	if len(s.metrics.cpu) != 2 {
		t.Errorf("%d CPU series, want two containers", len(s.metrics.cpu))
	}
	if len(s.metrics.memory) != 1 {
		t.Errorf("%d memory series, want one", len(s.metrics.memory))
	}

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"CPU", "Memory", "app", "sidecar", "0.500 cores", "1.0 MiB"} {
		if !tt.HasText(want) {
			t.Errorf("the metrics page has no %q; texts %q", want, tt.Texts())
		}
	}
}

// The page asks once and leaves the Prometheus alone until its half minute is
// over, and stops asking when the panel closes.
func TestTheMetricsPageAsksOnlyWhileItShows(t *testing.T) {
	server, asked := metricsPrometheus(t)
	s, _ := testState(t)
	s.prom = metrics.New(server.URL)
	openMetricsTab(t, s)
	waitingForAnswers(t, s)

	for i := 0; i < 5; i++ {
		s.flush()
	}
	if got := asked.Load(); got != 2 {
		t.Errorf("%d queries while the page sat open, want the two of the first ask", got)
	}

	s.closeDetail()
	for i := 0; i < 5; i++ {
		s.flush()
	}
	if got := asked.Load(); got != 2 {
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"status":"error","errorType":"bad_data","error":"invalid parameter \"query\""}`)
	}))
	defer server.Close()
	s, _ := testState(t)
	s.prom = metrics.New(server.URL)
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
	cpu, memory, ok := metricQueries("Pod", "default", "api-1")
	if !ok || !strings.Contains(cpu, "container_cpu_usage_seconds_total") ||
		!strings.Contains(memory, "container_memory_working_set_bytes") {
		t.Errorf("a pod's queries = %q, %q", cpu, memory)
	}
	if cpu, memory, ok := metricQueries("Node", "", "worker-1"); !ok ||
		!strings.Contains(cpu, "node_cpu_seconds_total") || !strings.Contains(memory, "node_memory_MemTotal_bytes") {
		t.Errorf("a node's queries = %q, %q", cpu, memory)
	}
	if _, _, ok := metricQueries("Deployment", "default", "api"); ok {
		t.Error("a deployment has a metrics page, want none")
	}
}

// The chart says the cluster keeps no such series rather than drawing an empty
// line as if the object used nothing.
func TestAnEmptyAnswerIsSaidNotDrawn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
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
	if !tt.HasText("no samples in the last 15 minutes") {
		t.Errorf("the page drew a chart with nothing in it; texts %q", tt.Texts())
	}
}

// CPU is counted in cores and memory in bytes, as the kubelet counts them.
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
}
