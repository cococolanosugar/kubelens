package app

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/xushc/kubelens/internal/metrics"
)

// dockerAvailable reports whether a container can be started here, which the
// real metrics test needs and CI does not have.
func dockerAvailable() bool {
	return exec.Command("docker", "version", "--format", "{{.Server.Version}}").Run() == nil
}

// freePort returns a port nothing listens on, for Prometheus to publish.
func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("a port of the test's own: %v", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// startPrometheus runs a Prometheus 3 in Docker that scrapes itself, with a
// recording rule that writes the CPU and memory series of one pod from its own
// counters: the cluster this test runs against keeps no kubelet metrics, and the
// chart is still drawn from what a real Prometheus answered. It returns the
// address the window reads and stops the container with the test.
func startPrometheus(t *testing.T, namespace, pod string) string {
	t.Helper()
	if !dockerAvailable() {
		t.Skip("no Docker here to run a Prometheus in")
	}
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
	// The recording rule reuses the names the kubelet writes, with the labels
	// of the pod the window shows; the numbers come from Prometheus itself.
	rule := fmt.Sprintf(`groups:
  - name: kubelens
    interval: 1s
    rules:
      - record: container_cpu_usage_seconds_total
        expr: label_replace(label_replace(label_replace(sum(rate(prometheus_tsdb_head_samples_appended_total[1m])) / 1000, "namespace", %[1]q, "", ""), "pod", %[2]q, "", ""), "container", "app", "", "")
      - record: container_memory_working_set_bytes
        expr: label_replace(label_replace(label_replace(prometheus_tsdb_head_series * 1024 * 1024, "namespace", %[1]q, "", ""), "pod", %[2]q, "", ""), "container", "app", "", "")
`, namespace, pod)
	if err := os.WriteFile(dir+"/prometheus.yml", []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/rules.yml", []byte(rule), 0o644); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	name := fmt.Sprintf("kubelens-prom-%d", time.Now().UnixNano()%1000000)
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
				return address
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("the Prometheus in Docker never became ready at %s", address)
	return ""
}

// TestRealClusterMetrics draws a pod's CPU and memory from a Prometheus that
// really runs, over HTTP, and checks the chart has data in it.
func TestRealClusterMetrics(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	namespace, pod := startTalker(t, client)
	address := startPrometheus(t, namespace, pod)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)

	// The panel of the pod the Prometheus writes about.
	s.nsValue = namespace
	s.flush()
	waitAtLeastRows(t, s, 1, 90*time.Second)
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
	s.prom = metrics.New(address)

	// The recording rule needs a few evaluations before it has a sample.
	cpuSeries := func() []metrics.Series {
		if len(s.metrics.panels) < 1 {
			return nil
		}
		return s.metrics.panels[0].series
	}
	memorySeries := func() []metrics.Series {
		if len(s.metrics.panels) < 2 {
			return nil
		}
		return s.metrics.panels[1].series
	}
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if len(cpuSeries()) > 0 && len(memorySeries()) > 0 {
			break
		}
		if s.metrics.err != "" {
			t.Fatalf("the Prometheus answered with an error: %s", s.metrics.err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if len(cpuSeries()) == 0 || len(memorySeries()) == 0 {
		t.Fatalf("no metrics after two minutes: %d CPU series, %d memory series",
			len(cpuSeries()), len(memorySeries()))
	}
	// The chart is worth looking at once the rule has written a line rather
	// than a pair of points.
	longer := time.Now().Add(time.Minute)
	for time.Now().Before(longer) && len(cpuSeries()[0].Points) < 10 {
		s.flush()
		time.Sleep(500 * time.Millisecond)
	}
	t.Logf("%d CPU samples and %d memory samples of %s/%s, from %s",
		len(cpuSeries()[0].Points), len(memorySeries()[0].Points), namespace, pod, address)

	if path := repoPath(os.Getenv("KUBELENS_SHOT")); path != "" {
		shot(t, path+"-metrics.png", s)
	}
}
