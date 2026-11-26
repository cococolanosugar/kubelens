package app

// The thousand-pod numbers of DESIGN §10.3: a cluster's worth of pods over a
// real HTTP API server, a real client-go informer and the window's own table.
//
// The correctness test runs with the rest of `just ci`; the measurement is
// gated, because it prints numbers rather than checking behaviour:
//
//	KUBELENS_PERF=1 mise exec -- go test ./internal/app -run TestThousandPodsCosts -v
//
// The pods are the test's own API server's: the machine has one node, and two
// hundred pods is already more than it schedules comfortably (real_perf_test.go
// is the one that puts pods on it for real, without new ones here).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// scalePods is the size of the cluster this file measures: a large namespace,
// which is the shape a table stops being free in.
const scalePods = 1000

// scalePodsOf builds n pods as an API server would list them: names with a
// ReplicaSet's suffix, four namespaces, a few of them failing.
func scalePodsOf(n int, from int) []corev1.Pod {
	pods := make([]corev1.Pod, n)
	created := metav1.NewTime(time.Now().Add(-3 * time.Hour))
	for i := range pods {
		status := corev1.ContainerStatus{Name: "app", Ready: true}
		phase := corev1.PodRunning
		switch i % 13 {
		case 4:
			status.Ready = false
			status.RestartCount = 3
			status.State.Waiting = &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}
		case 9:
			phase = corev1.PodPending
		}
		pods[i] = corev1.Pod{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
			ObjectMeta: metav1.ObjectMeta{
				Namespace:         fmt.Sprintf("team-%02d", (from+i)%4),
				Name:              fmt.Sprintf("api-%06d-%s", from+i, suffixOf(from+i)),
				ResourceVersion:   "1",
				CreationTimestamp: created,
			},
			Spec: corev1.PodSpec{
				NodeName:   "desktop-control-plane",
				Containers: []corev1.Container{{Name: "app", Image: "ghcr.io/example/api:1"}},
			},
			Status: corev1.PodStatus{Phase: phase, ContainerStatuses: []corev1.ContainerStatus{status}},
		}
	}
	return pods
}

// scaleCluster is an API server holding the pods, whose watch streams whatever
// a test sends it: the burst of events a real cluster sends when a namespace
// comes back from a partition.
type scaleCluster struct {
	server *httptest.Server
	events chan corev1.Pod
}

// newScaleCluster serves the pods as a list and streams events from the channel
// the test writes to.
func newScaleCluster(t *testing.T, pods []corev1.Pod) *scaleCluster {
	t.Helper()
	c := &scaleCluster{events: make(chan corev1.Pod, 4*scalePods)}
	list := corev1.PodList{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"},
		ListMeta: metav1.ListMeta{ResourceVersion: "1"},
		Items:    pods,
	}
	namespaces := corev1.NamespaceList{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "NamespaceList"},
		ListMeta: metav1.ListMeta{ResourceVersion: "1"},
	}
	for i := 0; i < 4; i++ {
		namespaces.Items = append(namespaces.Items, corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("team-%02d", i)},
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, namespaces)
	})
	mux.HandleFunc("/api/v1/pods", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("watch") != "true" {
			writeJSON(t, w, list)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		if flusher != nil {
			flusher.Flush()
		}
		encoder := json.NewEncoder(w)
		for {
			select {
			case pod := <-c.events:
				// A watch line, as the API server writes one.
				if err := encoder.Encode(metav1.WatchEvent{
					Type:   "ADDED",
					Object: rawObject(t, pod),
				}); err != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			case <-r.Context().Done():
				return
			}
		}
	})
	c.server = httptest.NewServer(mux)
	t.Cleanup(c.server.Close)
	return c
}

// writeJSON answers one request with obj.
func writeJSON(t *testing.T, w http.ResponseWriter, obj any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(obj); err != nil {
		t.Logf("write: %v", err)
	}
}

// rawObject is one watch event's object, encoded as the API server sends it.
func rawObject(t *testing.T, obj any) k8sruntime.RawExtension {
	t.Helper()
	raw, err := json.Marshal(obj)
	if err != nil {
		t.Fatalf("encode the watch object: %v", err)
	}
	return k8sruntime.RawExtension{Raw: raw}
}

// waitTable drives the window's frames until done says the table is what the
// test waits for, or fails after timeout.
func waitTable(t *testing.T, s *State, timeout time.Duration, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("waited %s for %s (phase %v, rows %d, error %q)", timeout, what, s.phase, len(s.rows), s.connErr)
}

// TestThousandPodsFromTheAPIServer runs a thousand pods through the whole chain
// and checks the table holds them: the list arrives, the watch adds to it, the
// sort and the filter still find rows in it.
func TestThousandPodsFromTheAPIServer(t *testing.T) {
	cluster := newScaleCluster(t, scalePodsOf(scalePods, 0))
	writeKubeconfig(t, cluster.server.URL)

	s := New()
	defer s.Close()
	s.Start()
	waitTable(t, s, 30*time.Second, "the thousand pods", func() bool {
		return s.phase == phaseLive && len(s.rows) == scalePods
	})
	if s.kind != kube.KindPods {
		t.Fatalf("the window shows %q, want pods", s.kind)
	}
	if len(s.shown) != scalePods {
		t.Fatalf("%d rows shown of %d", len(s.shown), scalePods)
	}
	first, last := s.shown[0].Name, s.shown[len(s.shown)-1].Name
	if !strings.HasPrefix(first, "api-000000") || !strings.HasPrefix(last, "api-000999") {
		t.Errorf("the table runs from %q to %q, want the first and last pod", first, last)
	}

	// The sort is over a thousand rows, and picks the order out of the names.
	s.sortOrder, s.sortApplied = ui.SortOrder{Column: model.KeyStatus}, ui.SortOrder{Column: "\x00"}
	s.refresh()
	if got := len(s.shown); got != scalePods {
		t.Fatalf("%d rows after a sort of %d", got, scalePods)
	}
	s.sortOrder, s.sortApplied = ui.SortOrder{Column: model.KeyName}, ui.SortOrder{Column: "\x00"}
	s.refresh()

	// The filter reaches into the thousand.
	s.query = "api-0005"
	s.refreshAll()
	if len(s.shown) == 0 || len(s.shown) > 200 {
		t.Fatalf("%d rows match api-0005 of %d", len(s.shown), scalePods)
	}
	s.query = ""
	s.refreshAll()

	// A pod appearing after the list comes through the watch, and the table
	// grows by it.
	cluster.events <- scalePodsOf(1, scalePods)[0]
	waitTable(t, s, 15*time.Second, "the pod the watch added", func() bool {
		return len(s.rows) == scalePods+1
	})
	found := false
	for _, row := range s.rows {
		if strings.HasPrefix(row.Name, fmt.Sprintf("api-%06d", scalePods)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the pod the watch added is not in the table")
	}
}

// TestThousandPodsCosts is the measurement behind DESIGN §10.3: what a thousand
// pods cost to arrive, to draw, to burst onto and to search.
//
//	KUBELENS_PERF=1 mise exec -- go test ./internal/app -run TestThousandPodsCosts -v
func TestThousandPodsCosts(t *testing.T) {
	if os.Getenv("KUBELENS_PERF") == "" {
		t.Skip("set KUBELENS_PERF=1 to measure a thousand-pod cluster")
	}
	var out []string
	line := func(format string, args ...any) {
		text := fmt.Sprintf(format, args...)
		t.Log(text)
		out = append(out, text)
	}

	cluster := newScaleCluster(t, scalePodsOf(scalePods, 0))
	writeKubeconfig(t, cluster.server.URL)

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	s := New()
	defer s.Close()
	start := time.Now()
	s.Start()
	waitTable(t, s, 60*time.Second, "the thousand pods", func() bool {
		return s.phase == phaseLive && len(s.rows) == scalePods
	})
	listed := time.Since(start)
	runtime.GC()
	runtime.ReadMemStats(&after)
	// What the pipeline costs: client-go's decoded objects, the rows built from
	// them, and the clients' own memory, before any frame is drawn.
	pipeline := after.HeapAlloc - before.HeapAlloc
	line("pods=%d connect+list+synced=%.1fms heap through informer+rows=%.0f B/pod (%d KiB)",
		scalePods, ms(listed), float64(pipeline)/scalePods, pipeline/1024)

	draw := time.Now()
	ui.Render(s.View, 1440, 900, 1)
	firstFrame := time.Since(draw)
	runtime.GC()
	runtime.ReadMemStats(&after)
	frameBuffer := after.HeapAlloc - before.HeapAlloc - pipeline
	line("first frame=%.1fms, what drawing it keeps=%.0f KiB", ms(firstFrame), float64(frameBuffer)/1024)

	for _, column := range []string{model.KeyName, model.KeyNamespace, model.KeyStatus, model.KeyReady, model.KeyRestarts, model.KeyAge} {
		s.sortOrder, s.sortApplied = ui.SortOrder{Column: column}, ui.SortOrder{Column: "\x00"}
		at := time.Now()
		s.refresh()
		line("sort %-10s %.1fms", column, ms(time.Since(at)))
	}
	s.sortOrder, s.sortApplied = ui.SortOrder{Column: model.KeyName}, ui.SortOrder{Column: "\x00"}
	s.refresh()

	var worst, total time.Duration
	typed := ""
	const query = "api-000"
	for _, r := range query {
		typed += string(r)
		s.query = typed
		at := time.Now()
		s.refreshAll()
		d := time.Since(at)
		total += d
		if d > worst {
			worst = d
		}
	}
	line("filter keystrokes: %d, average %.1fms, worst %.1fms", len(query), ms(total/time.Duration(len(query))), ms(worst))
	s.query = ""
	s.refreshAll()

	// A burst: every pod of a namespace comes back at once, as after a
	// partition. The window rebuilds once a frame, so the cost that matters is
	// the worst frame while the burst lands.
	for _, pod := range scalePodsOf(scalePods, scalePods) {
		cluster.events <- pod
	}
	deadline := time.Now().Add(60 * time.Second)
	var worstFrame time.Duration
	frames := 0
	for time.Now().Before(deadline) && len(s.rows) < 2*scalePods {
		at := time.Now()
		s.flush()
		d := time.Since(at)
		frames++
		if d > worstFrame {
			worstFrame = d
		}
		time.Sleep(time.Millisecond)
	}
	if got := len(s.rows); got != 2*scalePods {
		t.Fatalf("%d rows after the burst, want %d", got, 2*scalePods)
	}
	line("burst: %d more pods, %d frames, worst frame=%.2fms", scalePods, frames, ms(worstFrame))

	if dir := os.Getenv("KUBELENS_PERF_OUT"); dir != "" {
		path := filepath.Join(dir, "perf-scale.txt")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		text := ""
		for _, l := range out {
			text += l + "\n"
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", path)
	}
}
