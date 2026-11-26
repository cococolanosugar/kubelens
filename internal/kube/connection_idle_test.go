package kube

// A window that visits ten contexts must not keep ten clusters' sockets. This
// file holds that down with a server that counts the connections it has open:
// Connect pools one, Close gives it back (DESIGN §7.7).

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// countingServer is an API server that answers a namespace list, over TLS as a
// real API server does, and counts the connections open to it.
func countingServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	open := &atomic.Int32{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"kind":"NamespaceList","apiVersion":"v1",`+
			`"metadata":{"resourceVersion":"1"},"items":[]}`)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed, http.StateHijacked:
			open.Add(-1)
		}
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server, open
}

// writeContexts points KUBECONFIG at a file holding one context per server, the
// first one current, as a kubeconfig with several clusters does.
func writeContexts(t *testing.T, servers ...string) {
	t.Helper()
	config := "apiVersion: v1\nkind: Config\ncurrent-context: ctx-0\nclusters:\n"
	for i, server := range servers {
		config += fmt.Sprintf("- name: cluster-%d\n  cluster: {server: %s, insecure-skip-tls-verify: true}\n", i, server)
	}
	config += "contexts:\n"
	for i := range servers {
		config += fmt.Sprintf("- name: ctx-%d\n  context: {cluster: cluster-%d, user: user}\n", i, i)
	}
	config += "users:\n- name: user\n  user: {}\n"
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
}

// waitConnections drives the count to want, or fails: a connection closes when
// the server sees it close, which is a moment after the client asks.
func waitConnections(t *testing.T, open *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if open.Load() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%d connections open, want %d", open.Load(), want)
}

// TestConnectionGivesItsSocketBackWhenClosed is the leak this milestone was
// asked about: the namespace list leaves one connection pooled, and Close must
// close it rather than leave it for the process to keep.
func TestConnectionGivesItsSocketBackWhenClosed(t *testing.T) {
	server, open := countingServer(t)
	writeContexts(t, server.URL)

	conn, err := Connect(context.Background(), "ctx-0")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	waitConnections(t, open, 1)

	if err := conn.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	waitConnections(t, open, 0)
}

// TestConnectionsOfTwoContextsAreBothGivenBack is the ten-context case in
// miniature: two connections to the same server pool two sockets, and closing
// each gives its own back.
func TestConnectionsOfTwoContextsAreBothGivenBack(t *testing.T) {
	server, open := countingServer(t)
	writeContexts(t, server.URL, server.URL)

	first, err := Connect(context.Background(), "ctx-0")
	if err != nil {
		t.Fatalf("connect to the first context: %v", err)
	}
	second, err := Connect(context.Background(), "ctx-1")
	if err != nil {
		t.Fatalf("connect to the second context: %v", err)
	}
	waitConnections(t, open, 2)

	if err := first.Close(); err != nil {
		t.Fatalf("close the first: %v", err)
	}
	waitConnections(t, open, 1)

	if err := second.Close(); err != nil {
		t.Fatalf("close the second: %v", err)
	}
	waitConnections(t, open, 0)
}

// TestConnectionGivesUpItsWatch is the case a context switch really is: a
// connection with a watch open on it, closed while the watch is streaming. The
// watch holds the one connection busy, so closing the idle ones alone would
// keep the socket: the watch must end first (DESIGN §7.7).
func TestConnectionGivesUpItsWatch(t *testing.T) {
	open := &atomic.Int32{}
	streaming := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Query().Get("watch") == "true":
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case streaming <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		case r.URL.Path == "/api/v1/namespaces":
			io.WriteString(w, `{"kind":"NamespaceList","apiVersion":"v1","metadata":{"resourceVersion":"1"},"items":[]}`)
		default:
			kind := "PodList"
			if strings.HasPrefix(r.URL.Path, "/api/v1/pods") {
				io.WriteString(w, `{"kind":"`+kind+`","apiVersion":"v1","metadata":{"resourceVersion":"1"},"items":[]}`)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed, http.StateHijacked:
			open.Add(-1)
		}
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	writeContexts(t, server.URL)

	conn, err := Connect(context.Background(), "ctx-0")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	conn.SetKind(KindPods)
	select {
	case <-streaming:
	case <-time.After(10 * time.Second):
		t.Fatal("the watch never reached the server")
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	waitConnections(t, open, 0)
}
