package kube

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// The logs of a pod are the one thing the window reads outside the watch, and
// what it asks the cluster for decides what the tab shows: the chosen container,
// the tail before following, and the stamps the tab can show or hide.

// logsTestPod is the pod the tests read: an init container, then two
// containers, one of them crash looping.
func logsTestPod() corev1.Pod {
	return corev1.Pod{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{Name: "api-7d9f", Namespace: "default"},
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{
				{Name: "wait-for-db", Image: "ghcr.io/example/busybox:1"},
			},
			Containers: []corev1.Container{
				{Name: "app", Image: "ghcr.io/example/app:1.4.2"},
				{Name: "sidecar", Image: "ghcr.io/example/sidecar:0.9"},
			},
		},
		Status: corev1.PodStatus{
			InitContainerStatuses: []corev1.ContainerStatus{
				{Name: "wait-for-db", Ready: true},
			},
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", Ready: false, RestartCount: 7},
				{Name: "sidecar", Ready: true},
			},
		},
	}
}

// logsTestConnection serves mux as the cluster and returns a connection over it.
func logsTestConnection(t *testing.T, mux *http.ServeMux) *Connection {
	t.Helper()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return &Connection{client: client}
}

// logsTestJSON writes obj as the JSON a cluster answers with.
func logsTestJSON(t *testing.T, w http.ResponseWriter, status int, obj any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(obj); err != nil {
		t.Logf("write: %v", err)
	}
}

func TestPodContainersReadsThePodsContainers(t *testing.T) {
	pod := logsTestPod()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/pods/api-7d9f", func(w http.ResponseWriter, r *http.Request) {
		logsTestJSON(t, w, http.StatusOK, pod)
	})
	conn := logsTestConnection(t, mux)

	containers, err := conn.PodContainers(context.Background(), "default", "api-7d9f")
	if err != nil {
		t.Fatalf("PodContainers: %v", err)
	}
	if len(containers) != 3 {
		t.Fatalf("%d containers, want 3: %+v", len(containers), containers)
	}
	// The init container comes first, so a crash loop in it is read without
	// looking for it among the containers that never started.
	if init := containers[0]; init.Name != "wait-for-db" || !init.Init || !init.Ready {
		t.Errorf("init container %+v, want wait-for-db, marked init, ready", init)
	}
	app := containers[1]
	if app.Name != "app" || app.Image != "ghcr.io/example/app:1.4.2" || app.Ready || app.Restarts != 7 {
		t.Errorf("app container %+v, want app, the image, not ready, 7 restarts", app)
	}
	if app.Init {
		t.Error("a container of the pod is marked an init container")
	}
	if sidecar := containers[2]; sidecar.Name != "sidecar" || !sidecar.Ready {
		t.Errorf("sidecar container %+v, want sidecar ready", sidecar)
	}
}

func TestOpenLogsAsksForTheChosenContainerAndStreamsIt(t *testing.T) {
	query := make(chan map[string]string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/pods/api-7d9f/log", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		query <- map[string]string{
			"container":  q.Get("container"),
			"follow":     q.Get("follow"),
			"timestamps": q.Get("timestamps"),
			"tailLines":  q.Get("tailLines"),
			"previous":   q.Get("previous"),
		}
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "2026-11-26T00:31:02.123456789Z starting\n")
		io.WriteString(w, "2026-11-26T00:31:03.000000001Z listening on :8080\n")
	})
	conn := logsTestConnection(t, mux)

	stream, err := conn.OpenLogs(context.Background(), LogOptions{
		Namespace: "default", Pod: "api-7d9f", Container: "app", TailLines: 300,
	})
	if err != nil {
		t.Fatalf("OpenLogs: %v", err)
	}
	defer stream.Close()
	text, err := io.ReadAll(stream)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got, want := string(text), "2026-11-26T00:31:02.123456789Z starting\n2026-11-26T00:31:03.000000001Z listening on :8080\n"; got != want {
		t.Errorf("stream %q, want %q", got, want)
	}

	got := <-query
	want := map[string]string{
		"container": "app", "follow": "true", "timestamps": "true", "tailLines": "300", "previous": "",
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s = %q, want %q", key, got[key], value)
		}
	}
}

func TestOpenLogsOfThePreviousRunAsksForIt(t *testing.T) {
	query := make(chan map[string]string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/pods/api-7d9f/log", func(w http.ResponseWriter, r *http.Request) {
		query <- map[string]string{"previous": r.URL.Query().Get("previous")}
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "2026-11-26T00:30:00Z panic: boom\n")
	})
	conn := logsTestConnection(t, mux)

	stream, err := conn.OpenLogs(context.Background(), LogOptions{
		Namespace: "default", Pod: "api-7d9f", Container: "app", Previous: true,
	})
	if err != nil {
		t.Fatalf("OpenLogs: %v", err)
	}
	defer stream.Close()
	if _, err := io.ReadAll(stream); err != nil {
		t.Fatalf("read: %v", err)
	}
	if got := <-query; got["previous"] != "true" {
		t.Errorf("previous = %q, want true", got["previous"])
	}
}

func TestOpenLogsSaysWhyTheClusterRefuses(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/pods/pending/log", func(w http.ResponseWriter, r *http.Request) {
		logsTestJSON(t, w, http.StatusBadRequest, &metav1.Status{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"},
			Status:   metav1.StatusFailure,
			Message:  `container "app" in pod "pending" is waiting to start: ContainerCreating`,
			Reason:   metav1.StatusReasonBadRequest,
			Code:     http.StatusBadRequest,
		})
	})
	conn := logsTestConnection(t, mux)

	_, err := conn.OpenLogs(context.Background(), LogOptions{Namespace: "default", Pod: "pending", Container: "app"})
	if err == nil {
		t.Fatal("OpenLogs of a pod that has not started succeeded, want the cluster's refusal")
	}
	message := err.Error()
	if !strings.Contains(message, "default/pending [app]") {
		t.Errorf("error %q does not name the pod and container", message)
	}
	if !strings.Contains(message, "is waiting to start") {
		t.Errorf("error %q does not keep the cluster's reason", message)
	}
}

func TestPodContainersSaysWhenThePodIsGone(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/pods/gone", func(w http.ResponseWriter, r *http.Request) {
		logsTestJSON(t, w, http.StatusNotFound, &metav1.Status{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"},
			Status:   metav1.StatusFailure,
			Message:  `pods "gone" not found`,
			Reason:   metav1.StatusReasonNotFound,
			Code:     http.StatusNotFound,
		})
	})
	conn := logsTestConnection(t, mux)

	_, err := conn.PodContainers(context.Background(), "default", "gone")
	if err == nil {
		t.Fatal("PodContainers of a pod that is gone succeeded")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("error %q does not say the pod is gone", err)
	}
}
