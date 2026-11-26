package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
)

// startPrometheusDeep runs a Prometheus in Docker with recording rules that
// write every series the three metrics pages ask for — a pod's two containers
// with their CPU, memory and network, a node's CPU, memory and network, and the
// cluster's allocatable — so the pages are drawn from a real Prometheus over
// real HTTP rather than from a scripted server.
func startPrometheusDeep(t *testing.T, namespace, pod, node string) string {
	t.Helper()
	if !dockerAvailable() {
		t.Skip("no Docker here to run a Prometheus in")
	}
	// One recording rule per series: the value is a constant, except for the
	// counters, which increase with the clock so that rate() has something to
	// measure.
	rule := func(name, labels, expr string) string {
		return fmt.Sprintf("      - record: %s\n        expr: %s\n", name, expr)
	}
	labels := func(expr string, pairs ...string) string {
		for i := 0; i < len(pairs); i += 2 {
			expr = fmt.Sprintf(`label_replace(%s, %q, %q, "", "")`, expr, pairs[i], pairs[i+1])
		}
		return expr
	}
	instance := node + ":9100"
	rules := "" +
		rule("container_cpu_usage_seconds_total", "",
			labels("vector(0.05) * time()", "namespace", namespace, "pod", pod, "container", "app")) +
		rule("container_cpu_usage_seconds_total", "",
			labels("vector(0.02) * time()", "namespace", namespace, "pod", pod, "container", "sidecar")) +
		rule("container_memory_working_set_bytes", "",
			labels("vector(52428800)", "namespace", namespace, "pod", pod, "container", "app")) +
		rule("container_memory_working_set_bytes", "",
			labels("vector(20971520)", "namespace", namespace, "pod", pod, "container", "sidecar")) +
		rule("container_network_receive_bytes_total", "",
			labels("vector(1024) * time()", "namespace", namespace, "pod", pod)) +
		rule("container_network_transmit_bytes_total", "",
			labels("vector(512) * time()", "namespace", namespace, "pod", pod)) +
		rule("node_cpu_seconds_total", "",
			labels("vector(2) * time()", "instance", instance, "mode", "user")) +
		rule("node_cpu_seconds_total", "",
			labels("vector(100) * time()", "instance", instance, "mode", "idle")) +
		rule("node_memory_MemTotal_bytes", "",
			labels("vector(8589934592)", "instance", instance)) +
		rule("node_memory_MemAvailable_bytes", "",
			labels("vector(6442450944)", "instance", instance)) +
		rule("node_network_receive_bytes_total", "",
			labels("vector(4096) * time()", "instance", instance, "device", "eth0")) +
		rule("node_network_transmit_bytes_total", "",
			labels("vector(2048) * time()", "instance", instance, "device", "eth0")) +
		rule("kube_node_status_allocatable", "",
			labels("vector(8)", "node", node, "resource", "cpu", "unit", "core")) +
		rule("kube_node_status_allocatable", "",
			labels("vector(17179869184)", "node", node, "resource", "memory", "unit", "byte"))

	dir := t.TempDir()
	config := `global:
  scrape_interval: 1s
  evaluation_interval: 1s
rule_files:
  - /etc/prometheus/rules.yml
scrape_configs:
  - job_name: prometheus
    static_configs:
      - targets: ['localhost:9090']
`
	if err := os.WriteFile(dir+"/prometheus.yml", []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/rules.yml", []byte("groups:\n  - name: kubelens\n    interval: 1s\n    rules:\n"+rules), 0o644); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	name := fmt.Sprintf("kubelens-deep-%d", time.Now().UnixNano()%1000000)
	start := exec.Command("docker", "run", "-d", "--rm",
		"--name", name,
		"-p", fmt.Sprintf("%d:9090", port),
		"-v", dir+":/etc/prometheus:ro",
		"prom/prometheus:v3.6.0",
		"--config.file=/etc/prometheus/prometheus.yml",
	)
	if out, err := start.CombinedOutput(); err != nil {
		t.Skipf("cannot run a Prometheus in Docker here: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		_ = exec.Command("docker", "rm", "-f", name).Run()
	})
	address := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(address + "/-/ready")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				// The rules need an evaluation before they have samples.
				time.Sleep(4 * time.Second)
				return address
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("the Prometheus in Docker never became ready at %s", address)
	return ""
}

// waitFor drives the window until ok, or fails with what it saw.
func waitWithFlush(t *testing.T, s *State, timeout time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("waited for %s: metrics error %q, cluster error %q, phase %v",
		what, s.metrics.err, s.cluster.err, s.phase)
}

// openPodMetrics selects a pod of the namespace shown and opens its metrics page.
func openPodMetrics(t *testing.T, s *State, namespace, pod string) {
	t.Helper()
	s.nsValue = namespace
	s.flush()
	waitWithFlush(t, s, 60*time.Second, "the pod table", func() bool { return len(s.shown) > 0 })
	index := -1
	for i, row := range s.shown {
		if row.Name == pod {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatalf("the table of %s holds no %s: %+v", namespace, pod, s.shown)
	}
	s.rowIdx = index
	s.openDetail()
	s.detailTab = metricsTab
}

// TestRealClusterMetricsWindows draws the object and cluster pages from a real
// Prometheus over several windows, checks what each page asked for arrived, and
// shoots them.
func TestRealClusterMetricsWindows(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	namespace, pod := startTalker(t, client)
	real, err := client.CoreV1().Pods(namespace).Get(context.Background(), pod, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the pod's node: %v", err)
	}
	node := real.Spec.NodeName
	if node == "" {
		t.Fatal("the pod has no node yet")
	}
	address := startPrometheusDeep(t, namespace, pod, node)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 60*time.Second)
	s.prom = metrics.New(address)
	openPodMetrics(t, s, namespace, pod)

	// The pod page: two containers, the pod's total, the network, and the
	// requests and limits of the containers the pod really runs.
	waitWithFlush(t, s, 90*time.Second, "the pod's charts", func() bool {
		return len(s.metrics.panels) == 4 && len(s.metrics.panels[0].series) > 0 &&
			len(s.metrics.panels[1].series) > 0
	})
	if s.metrics.err != "" {
		t.Fatalf("the pod page failed: %s", s.metrics.err)
	}
	if got := len(s.metrics.panels[0].series); got != 2 {
		t.Errorf("%d CPU series, want the pod's two containers", got)
	}
	refs := s.metrics.panels[0].refs
	if len(refs) != 2 {
		t.Fatalf("CPU reference lines = %+v, want a request and a limit", refs)
	}
	if refs[0].value < 0.09 || refs[0].value > 0.11 {
		t.Errorf("requested %v cores, want 0.1 for two containers at 50m", refs[0].value)
	}
	if refs[1].value < 0.39 || refs[1].value > 0.41 {
		t.Errorf("limited %v cores, want 0.4 for two containers at 200m", refs[1].value)
	}
	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		// A line needs more than a scrape before it is worth shooting: wait for
		// the rule to have written a few samples into the window.
		waitWithFlush(t, s, 180*time.Second, "a few CPU samples", func() bool {
			return len(s.metrics.panels[0].series) > 0 && len(s.metrics.panels[0].series[0].Points) >= 4
		})
	}
	// The usage is measured, not zero: a counter that does not move would draw
	// a line along the axis and prove nothing.
	if series := s.metrics.panels[0].series; len(series) > 0 {
		last := series[0].Points[len(series[0].Points)-1].Value
		if last <= 0.001 {
			t.Errorf("the CPU of the pod reads %v cores, want the measured usage", last)
		}
	}
	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		shot(t, path+"-pod-15m.png", s)
	}

	// Another window is another question over another span.
	s.metricsWindowIdx = windowIndexOf("1h")
	s.metrics.key, s.metrics.asked = "", time.Time{}
	waitWithFlush(t, s, 90*time.Second, "the hour's charts", func() bool {
		return s.metrics.window.label == "1h" && len(s.metrics.panels) == 4 &&
			len(s.metrics.panels[0].series) > 0
	})
	if span := s.metrics.to.Sub(s.metrics.from); span < 59*time.Minute || span > 61*time.Minute {
		t.Errorf("the hour's charts span %v, want an hour", span)
	}
	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		shot(t, path+"-pod-1h.png", s)
	}

	// The cluster page: usage against allocatable, and the pod that uses the
	// most.
	s.openView(kindClusterMetrics, allNamespaces)
	waitWithFlush(t, s, 90*time.Second, "the cluster's charts", func() bool {
		return len(s.cluster.cpu) > 0 && len(s.cluster.memory) > 0
	})
	if s.cluster.cpuCap != 8 {
		t.Errorf("allocatable CPU = %v cores, want the 8 the rules write", s.cluster.cpuCap)
	}
	if s.cluster.memCap != 17179869184 {
		t.Errorf("allocatable memory = %v bytes, want 16 GiB", s.cluster.memCap)
	}
	found := false
	for _, entry := range s.cluster.topCPU {
		if entry.label == namespace+"/"+pod {
			found = true
		}
	}
	if !found {
		t.Errorf("the top pods by CPU = %+v, want %s/%s among them", s.cluster.topCPU, namespace, pod)
	}
	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		shot(t, path+"-cluster.png", s)
	}

	// A node's own page: CPU cores, memory, network, and the allocatable line.
	s.openView(kube.KindNodes, allNamespaces)
	waitWithFlush(t, s, 60*time.Second, "the node table", func() bool { return len(s.shown) > 0 })
	found = false
	for i, row := range s.shown {
		if row.Name == node {
			s.rowIdx = i
			found = true
		}
	}
	if !found {
		t.Fatalf("the node table holds no %s: %+v", node, s.shown)
	}
	s.openDetail()
	s.detailTab = metricsTab
	s.metrics.key, s.metrics.asked = "", time.Time{}
	waitWithFlush(t, s, 90*time.Second, "the node's charts", func() bool {
		return len(s.metrics.panels) == 4 && len(s.metrics.panels[0].series) > 0
	})
	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		shot(t, path+"-node.png", s)
	}

	// A Prometheus that cannot be reached is said, and offers to try again.
	s.prom = metrics.New("http://127.0.0.1:1")
	s.metrics = metricCharts{window: windowAt(s.metricsWindowIdx)}
	s.metricGen++
	s.flush()
	waitWithFlush(t, s, 30*time.Second, "the unreachable answer", func() bool { return s.metrics.err != "" })
	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		shot(t, path+"-unreachable.png", s)
	}
}
