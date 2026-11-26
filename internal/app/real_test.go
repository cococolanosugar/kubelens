package app

import (
	"context"
	"encoding/csv"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// This file tests the window against a cluster that is really there: the one
// the user's kubeconfig points at. Both tests skip unless KUBELENS_CLUSTER is
// set, so a normal `just ci` stays offline:
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealCluster -v
//
// The first dumps every kind's table as TSV, to compare with kubectl by eye.
// The second changes the cluster and checks the table keeps up.

// realClusterSkip skips a test that needs a cluster that is really there, and
// gives it settings of its own: a window opened here must not inherit the
// namespace or the hotbar another test left behind, nor keep any for the next.
func realClusterSkip(t *testing.T) {
	t.Helper()
	if os.Getenv("KUBELENS_CLUSTER") == "" {
		t.Skip("set KUBELENS_CLUSTER=1 to test against the kubeconfig's current context")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	// Marked as onboarded: a test opens on the table, not on the welcome page a
	// real first run shows, which has tests of its own.
	if err := os.WriteFile(path, []byte("{\"version\":1,\"onboarded\":true}\n"), 0o600); err != nil {
		t.Fatalf("the test's settings: %v", err)
	}
	t.Setenv("KUBELENS_CONFIG", path)
}

// realClient opens the kubeconfig's current context for the test itself, the
// way the window does, so a test can change the cluster the window watches.
func realClient(t *testing.T) kubernetes.Interface {
	t.Helper()
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{},
	).ClientConfig()
	if err != nil {
		t.Fatalf("kubeconfig: %v", err)
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return client
}

// startTalker puts a pod of two busybox containers that keep writing in a
// namespace of its own, and returns the namespace and the pod's name: the log
// and terminal tests read and run programs in it, and it goes away when the
// test ends.
func startTalker(t *testing.T, client kubernetes.Interface) (namespace, pod string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	namespace = fmt.Sprintf("kubelens-talker-%d", time.Now().UnixNano()%1000000)
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: namespace},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	t.Cleanup(func() {
		police := metav1.DeletePropagationForeground
		if err := client.CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{PropagationPolicy: &police}); err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})
	writer := func(name, prefix string) corev1.Container {
		return corev1.Container{
			Name:    name,
			Image:   "busybox:1.36",
			Command: []string{"sh", "-c", fmt.Sprintf(`i=0; while true; do echo "%s line $i"; i=$((i+1)); sleep 1; done`, prefix)},
			// Requests and limits, so the metrics page of this pod has the
			// lines its usage is read against: a container that names none
			// would draw a chart with nothing to compare it to.
			Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("50m"),
					corev1.ResourceMemory: resource.MustParse("32Mi"),
				},
				Limits: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("200m"),
					corev1.ResourceMemory: resource.MustParse("64Mi"),
				},
			},
		}
	}
	pod = "talker"
	if _, err := client.CoreV1().Pods(namespace).Create(ctx, &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: pod, Namespace: namespace},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers:    []corev1.Container{writer("app", "app"), writer("sidecar", "sidecar")},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create pod: %v", err)
	}
	waitPodRunning(t, client, namespace, pod, 90*time.Second)
	return namespace, pod
}

// startHTTP puts a pod in a namespace of its own that serves one file over
// HTTP, and returns the namespace and the pod's name: the port-forward test
// reads through it.
func startHTTP(t *testing.T, client kubernetes.Interface) (namespace, pod string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	namespace = fmt.Sprintf("kubelens-http-%d", time.Now().UnixNano()%1000000)
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: namespace},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	t.Cleanup(func() {
		police := metav1.DeletePropagationForeground
		if err := client.CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{PropagationPolicy: &police}); err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})
	pod = "web"
	if _, err := client.CoreV1().Pods(namespace).Create(ctx, &corev1.Pod{
		// The label and the named port are what a service of this test selects
		// and reaches: a service names the port, the pod declares it.
		ObjectMeta: metav1.ObjectMeta{Name: pod, Namespace: namespace, Labels: map[string]string{"app": "web"}},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers: []corev1.Container{{
				Name:    "web",
				Image:   "busybox:1.36",
				Command: []string{"sh", "-c", "mkdir -p /www && echo kubelens-forward > /www/hello.txt && httpd -f -p 8080 -h /www"},
				Ports:   []corev1.ContainerPort{{Name: "http", ContainerPort: 8080}},
			}},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create pod: %v", err)
	}
	waitPodRunning(t, client, namespace, pod, 90*time.Second)
	return namespace, pod
}

// startDeployment puts a deployment of one sleeping pod in a namespace of its
// own, and returns the namespace and the deployment's name: the tests that
// change and write objects use it, and it goes away with the namespace.
func startDeployment(t *testing.T, client kubernetes.Interface) (namespace, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	namespace = fmt.Sprintf("kubelens-deploy-%d", time.Now().UnixNano()%1000000)
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: namespace},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	t.Cleanup(func() {
		police := metav1.DeletePropagationForeground
		if err := client.CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{PropagationPolicy: &police}); err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})
	name = "worker"
	replicas := int32(1)
	if _, err := client.AppsV1().Deployments(namespace).Create(ctx, &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": name}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{
					Name: "worker", Image: "busybox:1.36", Command: []string{"sh", "-c", "sleep 3600"},
				}}},
			},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create deployment: %v", err)
	}
	return namespace, name
}

// waitSynced drives the state until its connection has listed what it watches
// and the table has rows to show, or fails after timeout.
func waitSynced(t *testing.T, s *State, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		switch s.phase {
		case phaseError:
			t.Fatalf("connection failed: %s", s.connErr)
		case phaseNoContext:
			t.Fatalf("the kubeconfig has no usable context")
		case phaseLive:
			if s.synced() {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("cluster did not answer within %s (phase %v, error %q)", timeout, s.phase, s.connErr)
}

// waitRows drives the state until the table holds want rows, or fails.
func waitRows(t *testing.T, s *State, want int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if s.phase == phaseError {
			t.Fatalf("connection failed: %s", s.connErr)
		}
		if len(s.shown) == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("table holds %d rows, want %d", len(s.shown), want)
}

// waitQuiet drives the state until the table has stopped changing for a moment,
// so a dump is one list rather than half of one.
func waitQuiet(t *testing.T, s *State, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	last, since := -1, time.Now()
	for time.Now().Before(deadline) {
		s.flush()
		if len(s.rows) != last {
			last, since = len(s.rows), time.Now()
		} else if time.Since(since) > 300*time.Millisecond {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("table still changing after %s", timeout)
}

// repoPath resolves a path the test was given against the repository root, so
// KUBELENS_SHOT=build/real.png means the repository's build/ and not the
// package's: go test runs in the package's own directory.
func repoPath(path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join("..", "..", path)
}

// TestRealClusterDump writes what each kind's table holds against the cluster
// the kubeconfig points at, as TSV beside a png when KUBELENS_SHOT is set, so
// the two can be compared with kubectl.
func TestRealClusterDump(t *testing.T) {
	realClusterSkip(t)

	out := repoPath(os.Getenv("KUBELENS_CLUSTER_OUT"))
	if out == "" {
		out = filepath.Join("..", "..", "build", "cluster")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	t.Logf("context %q, %d namespaces, namespace warning %q",
		s.active, len(s.nsOptions)-1, s.nsWarning)

	only := os.Getenv("KUBELENS_CLUSTER_KIND")
	shotBase := repoPath(os.Getenv("KUBELENS_SHOT"))
	for _, kind := range kube.Kinds() {
		if only != "" && !strings.EqualFold(only, kind.Name) {
			continue
		}
		s.setKind(kind.Name)
		waitSynced(t, s, 30*time.Second)
		waitQuiet(t, s, 30*time.Second)

		name := strings.ToLower(kind.Name)
		path := filepath.Join(out, name+".tsv")
		writeTSV(t, path, s, kind)
		t.Logf("%s: %d rows → %s", kind.Name, len(s.shown), path)

		if shotBase != "" {
			base := strings.TrimSuffix(shotBase, ".png") + "-" + name
			shot(t, base+".png", s)
			// A pod's panel shows a real object's overview and YAML, which no
			// fixture stands in for.
			if kind.Name == kube.KindPods && len(s.shown) > 0 {
				s.rowIdx = 0
				s.selectRow()
				s.openDetail()
				shot(t, base+"-detail.png", s)
				s.detailTab = 1
				shot(t, base+"-yaml.png", s)
				s.closeDetail()
			}
		}
	}
}

// writeTSV writes the table as it shows now: the namespace first for a namespaced
// kind, then every column of the kind, in the order the window draws them.
func writeTSV(t *testing.T, path string, s *State, kind kube.Kind) {
	t.Helper()

	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	writer.Comma = '\t'

	header := []string{}
	if !kind.ClusterScoped {
		header = append(header, "NAMESPACE")
	}
	for _, column := range columnsByKind[kind.Name] {
		header = append(header, column.Title)
	}
	if err := writer.Write(header); err != nil {
		t.Fatal(err)
	}

	for _, row := range s.shown {
		cells := make([]string, 0, len(header))
		if !kind.ClusterScoped {
			cells = append(cells, row.Namespace)
		}
		for _, column := range columnsByKind[kind.Name] {
			switch column.Key {
			case model.KeyName:
				cells = append(cells, row.Name)
			case model.KeyNamespace:
				cells = append(cells, row.Namespace)
			default:
				cells = append(cells, row.Value(column.Key))
			}
		}
		if err := writer.Write(cells); err != nil {
			t.Fatal(err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}
}

// shot renders the window to a png, the only way to look at it here: the
// desktop's own screenshots come out black.
func shot(t *testing.T, path string, s *State) {
	t.Helper()
	frame := ui.Render(s.View, 1440, 900, 1)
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

// TestRealClusterFollowsChanges creates a workload of its own, deletes it and
// watches the table follow the cluster the whole way. It needs a cluster that
// accepts a write, so it builds everything in a namespace of its own and
// removes it again.
func TestRealClusterFollowsChanges(t *testing.T) {
	realClusterSkip(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	client := realClient(t)

	namespace := fmt.Sprintf("kubelens-e2e-%d", time.Now().Unix()%1000000)
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: namespace},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	t.Cleanup(func() {
		police := metav1.DeletePropagationForeground
		err := client.CoreV1().Namespaces().Delete(context.Background(), namespace,
			metav1.DeleteOptions{PropagationPolicy: &police})
		if err != nil {
			t.Logf("remove namespace %s: %v", namespace, err)
		}
	})

	// A deployment small enough to schedule anywhere, whose pods the table then
	// counts.
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: namespace},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr(int32(2)),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{
					Name:  "web",
					Image: "nginx:1.27-alpine",
				}}},
			},
		},
	}
	if _, err := client.AppsV1().Deployments(namespace).Create(ctx, deployment, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create deployment: %v", err)
	}

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)

	// One namespace's pods is all this test cares about: the rest of the
	// cluster is somebody else's.
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 2, 60*time.Second)
	t.Logf("the table shows the two pods of %s", namespace)

	// More replicas: the watch tells the table, without anyone refreshing.
	if _, err := client.AppsV1().Deployments(namespace).Patch(ctx, "web", types.MergePatchType,
		[]byte(`{"spec":{"replicas":3}}`), metav1.PatchOptions{}); err != nil {
		t.Fatalf("scale up: %v", err)
	}
	waitRows(t, s, 3, 60*time.Second)
	t.Logf("the table followed the scale to 3")

	if err := client.AppsV1().Deployments(namespace).Delete(ctx, "web", metav1.DeleteOptions{}); err != nil {
		t.Fatalf("delete deployment: %v", err)
	}
	waitRows(t, s, 0, 60*time.Second)
	t.Logf("the table followed the delete")
}

func ptr[T any](value T) *T { return &value }
