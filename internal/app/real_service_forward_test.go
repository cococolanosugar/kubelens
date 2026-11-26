package app

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterServiceForward reaches a port of a service through the pod its
// selector matches: the service names the port, the pod declares it, and both
// loopbacks of the forward reach the file the pod serves. It also checks what
// the dock says when nothing behind a service will do.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterServiceForward -v

func TestRealClusterServiceForward(t *testing.T) {
	realClusterSkip(t)

	client := realClient(t)
	namespace, pod := startHTTP(t, client)
	service := startService(t, client, namespace, "web-svc", map[string]string{"app": "web"}, corev1.ServicePort{
		Name:       "http",
		Port:       80,
		TargetPort: intstr.FromString("http"),
	})
	// A service whose selector matches nothing: reaching it has no answer, and
	// that answer must be a sentence rather than a forward that never opens.
	nobody := startService(t, client, namespace, "nobody", map[string]string{"app": "nope"}, corev1.ServicePort{
		Port: 80,
	})

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	s.nsValue = namespace
	s.flush()
	waitRows(t, s, 1, 60*time.Second)

	tab := s.openForward()
	tab.pod = "svc/" + namespace + "/" + service
	tab.remote = "http"
	s.startForwardFromForm(tab)
	session := waitForwardSession(t, s, tab, 60*time.Second)
	t.Logf("forwarding service %s/%s through pod %s on %d", namespace, service, session.pod, session.local)

	if session.pod != pod {
		t.Errorf("the service forward went through pod %q, want %q", session.pod, pod)
	}
	if got := session.target(); got != "svc "+namespace+"/"+service+":http" {
		t.Errorf("the session reaches %q, want the service", got)
	}
	if got := session.route(); !strings.Contains(got, pod) {
		t.Errorf("the session's route is %q, want it to name the pod", got)
	}
	for _, address := range []string{"127.0.0.1", "::1"} {
		body := getThrough(t, fmt.Sprintf("http://%s/hello.txt", net.JoinHostPort(address, fmt.Sprint(session.local))))
		if !strings.Contains(body, "kubelens-forward") {
			t.Errorf("%s got %q through the service, want the file the pod serves", address, body)
		}
	}
	if base := repoPath(os.Getenv("KUBELENS_SHOT")); base != "" {
		shot(t, strings.TrimSuffix(base, ".png")+"-service-forward.png", s)
	}

	// Stopping ends the listener of the service forward as it does a pod's.
	if err := session.forward.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	select {
	case <-session.forward.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the service forward outlived its stop")
	}
	if _, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(session.local)), time.Second); err == nil {
		t.Error("the local port still answers after the service forward stopped")
	}

	// A service nothing selects says so, instead of opening a forward.
	tab.pod = "svc/" + namespace + "/" + nobody
	tab.remote = "80"
	s.startForwardFromForm(tab)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) && len(tab.sessions) < 2 {
		s.flush()
		time.Sleep(20 * time.Millisecond)
	}
	if len(tab.sessions) < 2 {
		t.Fatal("the second forward was never tried")
	}
	failed := tab.sessions[1]
	for time.Now().Before(deadline) && !failed.ended {
		s.flush()
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(failed.err, "no pod matches its selector") {
		t.Errorf("a service with no pods said %q, want it plainly", failed.err)
	}
}

// startService puts a service in a namespace that selects pods by its labels.
func startService(t *testing.T, client kubernetes.Interface, namespace, name string, selector map[string]string, port corev1.ServicePort) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := client.CoreV1().Services(namespace).Create(ctx, &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       corev1.ServiceSpec{Selector: selector, Ports: []corev1.ServicePort{port}},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create service %s: %v", name, err)
	}
	return name
}

// waitForwardSession waits for the dock's forward to open, and says what went
// wrong when it does not.
func waitForwardSession(t *testing.T, s *State, tab *forwardTab, timeout time.Duration) *forwardSession {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.flush()
		if tab.err != "" {
			t.Fatalf("the forward failed: %s", tab.err)
		}
		if len(tab.sessions) > 0 && tab.sessions[len(tab.sessions)-1].forward != nil {
			return tab.sessions[len(tab.sessions)-1]
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the forward never opened")
	return nil
}

// the kind of a service forward's source, which a live connection is.
var _ ServiceForwardSource = (*kube.Connection)(nil)
