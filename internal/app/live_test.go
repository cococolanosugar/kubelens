package app

import (
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/xushc/kubelens/internal/model"
)

// This file runs the whole chain the window uses, with nothing faked in Go: a
// kubeconfig on disk, client-go over HTTP, an informer, rows, and the table. The
// API server is the test's own, which answers the two endpoints a pod watch
// needs, so the test runs offline and needs no cluster.

// fakeAPIServer serves namespaces and pods as a cluster would.
func fakeAPIServer(t *testing.T, pods []corev1.Pod, namespaces []string) *httptest.Server {
	t.Helper()
	podList := corev1.PodList{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"},
		ListMeta: metav1.ListMeta{ResourceVersion: "1"},
		Items:    pods,
	}
	namespaceList := corev1.NamespaceList{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "NamespaceList"},
		ListMeta: metav1.ListMeta{ResourceVersion: "1"},
	}
	for _, name := range namespaces {
		namespaceList.Items = append(namespaceList.Items, corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: name},
		})
	}

	write := func(w http.ResponseWriter, obj any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(obj); err != nil {
			t.Logf("write: %v", err)
		}
	}
	podsFor := func(namespace string) corev1.PodList {
		if namespace == "" {
			return podList
		}
		filtered := podList
		filtered.Items = nil
		for _, pod := range podList.Items {
			if pod.Namespace == namespace {
				filtered.Items = append(filtered.Items, pod)
			}
		}
		return filtered
	}
	servePods := func(w http.ResponseWriter, r *http.Request, namespace string) {
		if r.URL.Query().Get("watch") == "true" {
			// An open, quiet stream: the initial list already brought the pods.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			<-r.Context().Done()
			return
		}
		write(w, podsFor(namespace))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces", func(w http.ResponseWriter, r *http.Request) {
		write(w, namespaceList)
	})
	mux.HandleFunc("/api/v1/pods", func(w http.ResponseWriter, r *http.Request) {
		servePods(w, r, "")
	})
	mux.HandleFunc("/api/v1/namespaces/", func(w http.ResponseWriter, r *http.Request) {
		// /api/v1/namespaces/{namespace}/pods
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/namespaces/")
		namespace, _, _ := strings.Cut(path, "/")
		servePods(w, r, namespace)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// writeKubeconfig points KUBECONFIG at a context that reaches server.
func writeKubeconfig(t *testing.T, server string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	config := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: test
clusters:
- name: test
  cluster: {server: %s}
contexts:
- name: test
  context: {cluster: test, user: test}
users:
- name: test
  user: {}
`, server)
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
}

func testClusterPods() []corev1.Pod {
	pod := func(namespace, name, node string, restarts int32, ready bool, phase corev1.PodPhase) corev1.Pod {
		status := corev1.ContainerStatus{Name: "app", Ready: ready, RestartCount: restarts}
		if !ready && restarts > 0 {
			status.State.Waiting = &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}
		}
		return corev1.Pod{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
			ObjectMeta: metav1.ObjectMeta{
				Namespace:         namespace,
				Name:              name,
				ResourceVersion:   "1",
				CreationTimestamp: metav1.NewTime(time.Now().Add(-90 * time.Minute)),
			},
			Spec: corev1.PodSpec{
				NodeName:   node,
				Containers: []corev1.Container{{Name: "app", Image: "ghcr.io/example/app:1"}},
			},
			Status: corev1.PodStatus{
				Phase:             phase,
				ContainerStatuses: []corev1.ContainerStatus{status},
			},
		}
	}
	return []corev1.Pod{
		pod("default", "api-7d9f2c-2kx", "worker-1", 0, true, corev1.PodRunning),
		pod("default", "api-7d9f2c-9xq", "worker-3", 7, false, corev1.PodRunning),
		pod("default", "worker-5c8f7b-4mn", "worker-2", 0, true, corev1.PodRunning),
		pod("kube-system", "coredns-5c8f7b", "worker-2", 0, true, corev1.PodRunning),
		pod("kube-system", "metrics-agent-k2x9", "worker-3", 1, true, corev1.PodRunning),
	}
}

// waitForPods flushes the frames until the table holds want rows.
func waitForPods(t *testing.T, s *State, want int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.phase == phaseLive && len(s.rows) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("table holds %d rows, want %d (phase %v, error %q)", len(s.rows), want, s.phase, s.connErr)
}

// TestLivePodsOverHTTP runs the chain a real cluster takes, without one.
func TestLivePodsOverHTTP(t *testing.T) {
	server := fakeAPIServer(t, testClusterPods(), []string{"default", "kube-system"})
	writeKubeconfig(t, server.URL)

	s := New()
	defer s.Close()
	s.Start()
	waitForPods(t, s, 5)

	tt := ui.NewTester(s.View, 1280, 800)
	for _, want := range []string{"live", "api-7d9f2c-2kx", "CrashLoopBackOff", "coredns-5c8f7b", "default"} {
		if !tt.HasText(want) {
			t.Errorf("view has no %q after a live list; texts %q", want, tt.Texts())
		}
	}
	if len(s.nsOptions) != 3 {
		t.Errorf("namespace filter %v, want all namespaces plus two", s.nsOptions)
	}

	// The namespace filter asks the cluster for one namespace only.
	s.nsValue = "kube-system"
	s.flush()
	time.Sleep(50 * time.Millisecond)
	waitForPods(t, s, 2)
	if len(s.shown) != 2 {
		t.Errorf("%d rows in kube-system, want 2", len(s.shown))
	}
}

// TestScreenshot renders the window to a PNG to look at without a display. It
// writes only what KUBELENS_SHOT names, so a normal test run skips it:
//
//	KUBELENS_SHOT=build/shot.png go test ./internal/app -run TestScreenshot
func TestScreenshot(t *testing.T) {
	out := os.Getenv("KUBELENS_SHOT")
	if out == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to render the window to a file")
	}

	server := fakeAPIServer(t, testClusterPods(), []string{"default", "kube-system"})
	writeKubeconfig(t, server.URL)

	s := New()
	defer s.Close()
	s.Start()
	waitForPods(t, s, 5)

	shot := func(path string, state *State) {
		frame := ui.Render(state.View, 1440, 900, 1)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, frame); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", path)
	}
	shot(out, s)

	// A second shot of a row chosen, so the status line shows it.
	s.podIdx = 1
	s.selectRow()
	shot(strings.TrimSuffix(out, ".png")+"-selected.png", s)

	// And one of the detail panel, on the pod that is failing.
	s.openDetail()
	shot(strings.TrimSuffix(out, ".png")+"-detail.png", s)
	s.detailTab = 1
	shot(strings.TrimSuffix(out, ".png")+"-yaml.png", s)

	// And one of a context that does not answer, the state a laptop shows
	// before its cluster is up.
	writeKubeconfig(t, "http://127.0.0.1:1")
	offline := New()
	defer offline.Close()
	offline.Start()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && offline.phase == phaseConnecting {
		offline.flush()
		time.Sleep(10 * time.Millisecond)
	}
	shot(strings.TrimSuffix(out, ".png")+"-offline.png", offline)
	t.Logf("offline phase %v, error %q", offline.phase, offline.connErr)
	_ = model.KeyName
}
