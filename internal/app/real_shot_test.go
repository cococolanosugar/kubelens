package app

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/egoist/mygo/ui"
)

// TestFullScreenShot renders the window the way a person sees it: pods with a
// row chosen, the detail panel open beside them, and a container's log under
// both. It runs against the cluster the kubeconfig points at, as the other
// real-cluster tests do, and writes only what KUBELENS_SHOT names:
//
//	KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/paper-full.png mise exec -- go test ./internal/app -run TestFullScreenShot -v
func TestFullScreenShot(t *testing.T) {
	out := os.Getenv("KUBELENS_SHOT")
	if out == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to render the window to a file")
	}
	realClusterSkip(t)

	client := realClient(t)
	namespace, talker := startTalker(t, client)
	createFixturePods(t, client, namespace)

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 4, 60*time.Second)

	// The row a person would look at is chosen the way a person chooses it: a
	// click on its name, then Enter for the panel. Choosing the row by writing
	// rowIdx would render a screenshot with nothing chosen, which is how the
	// first version of this test lied about what the window looks like.
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click(talker); err != nil {
		t.Fatalf("clicking the row of %s: %v", talker, err)
	}
	// The rows the click left chosen: the window paints a row only while the
	// selection holds its key, so a chosen rowIdx alone paints nothing.
	if want := indexOfPod(s, talker); s.rowIdx != want {
		t.Fatalf("the click chose row %d, want the row of %s at %d", s.rowIdx, talker, want)
	}
	if !s.sel.Has(s.shown[s.rowIdx].ID()) {
		t.Fatalf("the click chose row %d, which the selection does not hold: the row would draw unchosen", s.rowIdx)
	}
	tt.TypeKey(0, ui.KeyEnter, "")
	if !s.detailOpen {
		t.Fatal("Enter on the chosen row did not open the detail panel")
	}
	s.openLogs(namespace, talker)
	tab := s.currentLogTab()
	if tab == nil {
		t.Fatal("no log tab opened")
	}
	waitLogLine(t, s, tab, "app line", 30*time.Second)

	// go test runs in the package's directory, so a relative path names a file
	// beside the sources unless it is taken from the repository: people ask for
	// build/paper-full.png.
	if !filepath.IsAbs(out) {
		out = filepath.Join(repoRoot(t), out)
	}
	dir := parentDir(out)
	save := func(img *image.RGBA, name string) {
		t.Helper()
		path := out
		if dir != "" {
			path = dir + string(os.PathSeparator) + name
		}
		if err := os.MkdirAll(parentDir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, img); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", path)
	}

	s.followSystem = false
	tt.SetWindowActive(true)
	for _, choice := range []themeChoice{themePaper, themeGraphite} {
		s.themeChoice = choice
		s.status = "rendered in " + themeLabel(choice)
		tt.Frame()
		name := "paper-full.png"
		if choice == themeGraphite {
			name = "graphite-full.png"
		}
		save(tt.Image(), name)
	}
	// The catalog as it opens, and with one group opened by a click: the
	// headings fold by default (catalog_test.go), so the sidebar shows groups
	// rather than every kind the cluster has.
	s.themeChoice = themePaper
	s.expanded, s.catalogWalk = nil, false
	s.status = "the catalog folded, as the window opens"
	tt.Frame()
	save(tt.Image(), "catalog-folded.png")
	if err := tt.Click("WORKLOADS"); err != nil {
		t.Fatalf("opening a catalog group: %v", err)
	}
	s.status = "the WORKLOADS group opened"
	tt.Frame()
	save(tt.Image(), "catalog-expanded.png")

	// The same chosen row in a window that does not have the keyboard: the tint
	// fades, and a person must still see which row is chosen.
	s.status = "rendered in Paper, window not focused"
	tt.SetWindowActive(false)
	tt.Frame()
	save(tt.Image(), "paper-full-unfocused.png")
	tt.SetWindowActive(true)
}

// createFixturePods adds the pods a full screen needs to look like work: one
// that runs slowly, and one that keeps failing, so the table shows more than a
// column of identical states.
func createFixturePods(t *testing.T, client kubernetes.Interface, namespace string) {
	t.Helper()
	quiet := func(name, command string) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: namespace,
				Labels:    map[string]string{"app": name, "team": "platform"},
			},
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyAlways,
				Containers: []corev1.Container{{
					Name:    "app",
					Image:   "busybox:1.36",
					Command: []string{"sh", "-c", command},
				}},
			},
		}
	}
	pods := []*corev1.Pod{
		quiet("web-7d9f2c-2kx", "sleep 3600"),
		quiet("worker-5c8f4b-9xq", "sleep 3600"),
		quiet("batch-6b7d8f-1mn", "echo starting; exit 1"),
	}
	for _, pod := range pods {
		if _, err := client.CoreV1().Pods(namespace).Create(context.Background(), pod, metav1.CreateOptions{}); err != nil {
			t.Logf("creating %s: %v", pod.Name, err)
		}
	}
	waitPodsRunning(t, client, namespace, 4)
}

// waitPodsRunning waits until the namespace holds want pods, so the screenshot
// is not a page of Pending.
func waitPodsRunning(t *testing.T, client kubernetes.Interface, namespace string, want int) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		list, err := client.CoreV1().Pods(namespace).List(context.Background(), metav1.ListOptions{})
		if err == nil && len(list.Items) >= want {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("only some of the fixture pods came up")
}

// indexOfPod is the row of a pod by name, or 0 when it is not there.
func indexOfPod(s *State, name string) int {
	for i, row := range s.shown {
		if row.Name == name {
			return i
		}
	}
	return 0
}

// repoRoot is the repository of the tests, the directory go.mod names.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test's directory")
		}
		dir = parent
	}
}

// parentDir is the directory of a path, or empty for one with none.
func parentDir(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == os.PathSeparator || path[i] == '/' {
			return path[:i]
		}
	}
	return ""
}
