package kube

import (
	"context"
	"net/http"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

func TestMatchPrometheusServicePrefersKnownStackServices(t *testing.T) {
	services := []corev1.Service{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "alertmanager-operated", Namespace: "monitoring"},
			Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "web", Port: 9093}}},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "custom-prom",
				Namespace: "observability",
				Labels:    map[string]string{"app": "prometheus"},
			},
			Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 9090}}},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "kube-prometheus-stack-prometheus", Namespace: "monitoring"},
			Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "http-web", Port: 9090}}},
		},
	}

	svc, port, ok := matchPrometheusService(services)
	if !ok {
		t.Fatal("expected a matched prometheus service")
	}
	if svc.Namespace != "monitoring" || svc.Name != "kube-prometheus-stack-prometheus" || port != "http-web" {
		t.Fatalf("matched %s/%s port=%q, want monitoring/kube-prometheus-stack-prometheus http-web", svc.Namespace, svc.Name, port)
	}
}

func TestConnectionDiscoverPrometheusBuildsProxyURL(t *testing.T) {
	client := fake.NewClientset(&corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "prometheus-server",
			Namespace: "prometheus",
		},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{{Name: "http", Port: 80}},
		},
	})
	conn := &Connection{
		client:    client,
		rest:      &rest.Config{Host: "https://k8s.example:6443/"},
		transport: http.DefaultTransport,
	}

	baseURL, rt, label, ok := conn.DiscoverPrometheus(context.Background())
	if !ok {
		t.Fatal("DiscoverPrometheus returned false")
	}
	if rt != http.DefaultTransport {
		t.Fatal("expected connection RoundTripper returned")
	}
	wantURL := "https://k8s.example:6443/api/v1/namespaces/prometheus/services/prometheus-server:http/proxy"
	if baseURL != wantURL {
		t.Fatalf("baseURL=%q, want %q", baseURL, wantURL)
	}
	if label != "prometheus/prometheus-server:http (cluster proxy)" {
		t.Fatalf("label=%q", label)
	}
}
