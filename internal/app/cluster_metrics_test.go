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

// The answers of the cluster page: one series each, on the timestamps the other
// fake answers use.
const (
	clusterCPUAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
	 {"metric":{},"values":[[1764000000,"1.5"],[1764000015,"2.0"]]}
	]}}`
	clusterMemAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
	 {"metric":{},"values":[[1764000000,"1073741824"],[1764000015,"2147483648"]]}
	]}}`
	clusterCPUCapAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
	 {"metric":{},"values":[[1764000015,"8"]]}
	]}}`
	clusterMemCapAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
	 {"metric":{},"values":[[1764000015,"17179869184"]]}
	]}}`
	clusterTopCPUAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
	 {"metric":{"namespace":"team-a","pod":"api-1"},"values":[[1764000015,"1.25"]]},
	 {"metric":{"namespace":"team-a","pod":"api-2"},"values":[[1764000015,"0.5"]]}
	]}}`
	clusterTopMemAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
	 {"metric":{"namespace":"team-b","pod":"web-1"},"values":[[1764000015,"536870912"]]}
	]}}`
	clusterNodesAnswer = `{"status":"success","data":{"resultType":"matrix","result":[
	 {"metric":{"instance":"worker-1"},"values":[[1764000015,"3.5"]]}
	]}}`
)

// clusterPrometheus answers the seven questions of the cluster page by what each
// names, and records them.
type clusterPrometheus struct {
	server *httptest.Server
	mu     sync.Mutex
	asked  []string
}

// newClusterPrometheus is a Prometheus that answers the cluster page.
func newClusterPrometheus(t *testing.T) *clusterPrometheus {
	t.Helper()
	p := &clusterPrometheus{}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("query")
		p.mu.Lock()
		p.asked = append(p.asked, query)
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(query, "kube_node_status_allocatable"):
			if strings.Contains(query, `resource="memory"`) {
				fmt.Fprint(w, clusterMemCapAnswer)
			} else {
				fmt.Fprint(w, clusterCPUCapAnswer)
			}
		case strings.HasPrefix(query, "topk(8, sum by (namespace, pod) (rate("):
			fmt.Fprint(w, clusterTopCPUAnswer)
		case strings.HasPrefix(query, "topk(8, sum by (namespace, pod) (container_memory"):
			fmt.Fprint(w, clusterTopMemAnswer)
		case strings.Contains(query, "node_cpu_seconds_total"):
			fmt.Fprint(w, clusterNodesAnswer)
		case strings.Contains(query, "container_memory_working_set_bytes"):
			fmt.Fprint(w, clusterMemAnswer)
		default:
			fmt.Fprint(w, clusterCPUAnswer)
		}
	}))
	t.Cleanup(p.server.Close)
	return p
}

// count is how many questions the Prometheus was asked.
func (p *clusterPrometheus) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.asked)
}

// queries are the questions the Prometheus was asked, in order.
func (p *clusterPrometheus) queries() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.asked...)
}

// openClusterPage opens the cluster page's tab and waits for its answer.
func openClusterPage(t *testing.T, s *State) {
	t.Helper()
	s.openView(kindClusterMetrics, allNamespaces)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.cluster.busy && !s.cluster.asked.IsZero() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the cluster page never answered: busy %v, error %q", s.cluster.busy, s.cluster.err)
}

// The cluster is a page of the catalog like Helm: it opens as a tab, it asks
// seven questions, and it draws what they answered.
func TestTheClusterPageDrawsWhatItWasAnswered(t *testing.T) {
	prom := newClusterPrometheus(t)
	s, _ := testState(t)
	s.prom = metrics.New(prom.server.URL)
	openClusterPage(t, s)

	if s.kind != kindClusterMetrics {
		t.Fatalf("the tab shows %q, want the cluster page", s.kind)
	}
	if got := prom.count(); got != 7 {
		t.Errorf("%d questions asked, want seven", got)
	}
	if len(s.cluster.cpu) != 1 || len(s.cluster.memory) != 1 {
		t.Errorf("the cluster answered %d CPU and %d memory series", len(s.cluster.cpu), len(s.cluster.memory))
	}
	if s.cluster.cpuCap != 8 || s.cluster.memCap != 17179869184 {
		t.Errorf("capacity = %v cores, %v bytes, want 8 and 16 GiB", s.cluster.cpuCap, s.cluster.memCap)
	}
	if len(s.cluster.topCPU) != 2 || s.cluster.topCPU[0].label != "team-a/api-1" {
		t.Errorf("top pods by CPU = %+v, want team-a/api-1 first", s.cluster.topCPU)
	}
	if len(s.cluster.nodes) != 1 || s.cluster.nodes[0].label != "worker-1" {
		t.Errorf("nodes = %+v, want worker-1", s.cluster.nodes)
	}

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{
		"Cluster metrics", "Cluster CPU · cores", "Cluster memory",
		"Pods using the most CPU", "team-a/api-1", "2.000 cores",
		"allocatable", "Window", "cluster-wide",
	} {
		if !tt.HasText(want) {
			t.Errorf("the cluster page has no %q; texts %q", want, tt.Texts())
		}
	}
}

// The page asks on its window's rhythm and stops when the tab is left.
func TestTheClusterPageAsksOnlyWhileItShows(t *testing.T) {
	prom := newClusterPrometheus(t)
	s, _ := testState(t)
	s.prom = metrics.New(prom.server.URL)
	openClusterPage(t, s)
	for i := 0; i < 5; i++ {
		s.flush()
	}
	if got := prom.count(); got != 7 {
		t.Errorf("%d questions while the page sat open, want the seven of the first ask", got)
	}
	s.openView(kube.KindPods, allNamespaces)
	for i := 0; i < 5; i++ {
		s.flush()
	}
	if got := prom.count(); got != 7 {
		t.Errorf("%d questions after leaving the page, want no more", got)
	}
}

// The cluster page is the whole cluster even when its tab was opened with a
// namespace: the bar above it says cluster-wide, so its questions must be too.
func TestTheClusterPageIsAlwaysClusterWide(t *testing.T) {
	prom := newClusterPrometheus(t)
	s, _ := testState(t)
	s.prom = metrics.New(prom.server.URL)
	openClusterPage(t, s)
	// A tab opened from a pin that named a namespace leaves the window on it.
	s.ns = "kube-system"
	s.cluster.asked = time.Time{}
	s.flush()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && prom.count() < 14 {
		s.flush()
		time.Sleep(5 * time.Millisecond)
	}
	for _, query := range prom.queries() {
		if strings.Contains(query, "namespace=") {
			t.Errorf("the cluster page asked a namespaced question: %s", query)
		}
	}
}

// Without a Prometheus the cluster page says where to point one rather than
// drawing an empty cluster.
func TestTheClusterPageSaysWhereToPointAPrometheus(t *testing.T) {
	s, _ := testState(t)
	s.openView(kindClusterMetrics, allNamespaces)
	s.flush()
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"No Prometheus configured", "prometheusUrl"} {
		if !tt.HasText(want) {
			t.Errorf("the cluster page has no %q; texts %q", want, tt.Texts())
		}
	}
}

// A cluster without kube-state-metrics keeps no allocatable series: the charts
// are drawn without the line they are read against, rather than with a line at
// zero.
func TestAClusterWithoutAllocatableDrawsNoLine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Query().Get("query"), "kube_node_status_allocatable") {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
			return
		}
		fmt.Fprint(w, clusterCPUAnswer)
	}))
	defer server.Close()
	s, _ := testState(t)
	s.prom = metrics.New(server.URL)
	openClusterPage(t, s)
	if s.cluster.cpuCap != 0 || s.cluster.memCap != 0 {
		t.Errorf("capacity = %v / %v, want none without kube-state-metrics", s.cluster.cpuCap, s.cluster.memCap)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if tt.HasText("allocatable") {
		t.Errorf("the page drew an allocatable line a cluster without one keeps; texts %q", tt.Texts())
	}
}
