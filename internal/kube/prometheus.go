package kube

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DiscoverPrometheus searches the cluster for a known or labelled Prometheus
// Service and returns an API-server service proxy base URL plus the
// connection's authenticated RoundTripper.
func (c *Connection) DiscoverPrometheus(ctx context.Context) (baseURL string, rt http.RoundTripper, label string, found bool) {
	if c == nil || c.client == nil || c.rest == nil || c.transport == nil {
		return "", nil, "", false
	}
	listCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	svcs, err := c.client.CoreV1().Services("").List(listCtx, metav1.ListOptions{})
	if err != nil || svcs == nil {
		return "", nil, "", false
	}
	svc, portStr, ok := matchPrometheusService(svcs.Items)
	if !ok {
		return "", nil, "", false
	}
	host := strings.TrimSuffix(c.rest.Host, "/")
	if host == "" {
		return "", nil, "", false
	}
	baseURL = fmt.Sprintf("%s/api/v1/namespaces/%s/services/%s:%s/proxy", host, svc.Namespace, svc.Name, portStr)
	label = fmt.Sprintf("%s/%s:%s (cluster proxy)", svc.Namespace, svc.Name, portStr)
	return baseURL, c.transport, label, true
}

type promCandidate struct {
	svc   corev1.Service
	port  string
	score int
}

// matchPrometheusService picks the best matching Prometheus service from items.
func matchPrometheusService(items []corev1.Service) (corev1.Service, string, bool) {
	var best *promCandidate
	for _, svc := range items {
		port, portScore := pickPrometheusPort(svc.Spec.Ports)
		if port == "" {
			continue
		}
		score := scorePrometheusService(&svc) + portScore
		if score <= portScore {
			continue
		}
		if best == nil || score > best.score {
			copySvc := svc
			best = &promCandidate{svc: copySvc, port: port, score: score}
		}
	}
	if best == nil {
		return corev1.Service{}, "", false
	}
	return best.svc, best.port, true
}

func scorePrometheusService(svc *corev1.Service) int {
	key := svc.Namespace + "/" + svc.Name
	switch key {
	case "monitoring/kube-prometheus-stack-prometheus",
		"monitoring/prometheus-k8s",
		"monitoring/prometheus-operated",
		"prometheus/prometheus-server",
		"lens-metrics/prometheus",
		"kube-system/prometheus":
		return 100
	}
	name := strings.ToLower(svc.Name)
	app := strings.ToLower(svc.Labels["app"])
	appName := strings.ToLower(svc.Labels["app.kubernetes.io/name"])
	if strings.Contains(name, "alertmanager") || strings.Contains(name, "node-exporter") ||
		strings.Contains(name, "kube-state-metrics") || strings.Contains(name, "pushgateway") ||
		strings.Contains(name, "operator") {
		return 0
	}
	score := 0
	if appName == "prometheus" || app == "prometheus" || app == "kube-prometheus-stack-prometheus" {
		score += 60
	}
	if strings.Contains(name, "prometheus") {
		score += 40
	}
	if svc.Namespace == "monitoring" || svc.Namespace == "prometheus" || svc.Namespace == "lens-metrics" {
		score += 10
	}
	return score
}

func pickPrometheusPort(ports []corev1.ServicePort) (string, int) {
	if len(ports) == 0 {
		return "", 0
	}
	for _, p := range ports {
		if p.Port == 9090 {
			if p.Name != "" {
				return p.Name, 5
			}
			return "9090", 5
		}
	}
	for _, p := range ports {
		lower := strings.ToLower(p.Name)
		if lower == "web" || lower == "http" || lower == "http-web" || lower == "prometheus" {
			return p.Name, 3
		}
	}
	if ports[0].Name != "" {
		return ports[0].Name, 1
	}
	if ports[0].Port > 0 {
		return strconv.FormatInt(int64(ports[0].Port), 10), 1
	}
	return "", 0
}
