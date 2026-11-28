package kube

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/xushc/kubelens/internal/model"
)

var (
	nodeMetricsGVR = schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: "nodes"}
	podMetricsGVR  = schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: "pods"}
)

// LiveMetrics reads current CPU and memory usage from Kubernetes Metrics Server
// (metrics.k8s.io/v1beta1). If the metrics API is not installed on the cluster,
// it returns Available=false without error.
func (c *Connection) LiveMetrics(ctx context.Context) (model.ClusterMetricsSnapshot, error) {
	if c.dyn == nil {
		return model.ClusterMetricsSnapshot{}, nil
	}
	out := model.ClusterMetricsSnapshot{
		Nodes: make(map[string]model.ResourceUsage),
		Pods:  make(map[string]model.ResourceUsage),
	}
	nodeList, err := c.dyn.Resource(nodeMetricsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		if isMetricsUnavailableErr(err) {
			return model.ClusterMetricsSnapshot{}, nil
		}
		return model.ClusterMetricsSnapshot{}, fmt.Errorf("read node metrics: %w", err)
	}
	out.Available = true
	for i := range nodeList.Items {
		item := &nodeList.Items[i]
		usage, found, _ := unstructured.NestedMap(item.Object, "usage")
		if !found {
			continue
		}
		out.Nodes[item.GetName()] = parseAnyUsage(usage)
	}

	podList, err := c.dyn.Resource(podMetricsGVR).Namespace("").List(ctx, metav1.ListOptions{})
	if err != nil {
		if isMetricsUnavailableErr(err) {
			return out, nil
		}
		return out, fmt.Errorf("read pod metrics: %w", err)
	}
	for i := range podList.Items {
		item := &podList.Items[i]
		containers, found, _ := unstructured.NestedSlice(item.Object, "containers")
		if !found {
			continue
		}
		var total model.ResourceUsage
		for _, raw := range containers {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			usage, ok := m["usage"].(map[string]any)
			if !ok {
				continue
			}
			u := parseAnyUsage(usage)
			total.CPUMillis += u.CPUMillis
			total.MemBytes += u.MemBytes
		}
		key := item.GetName()
		if ns := item.GetNamespace(); ns != "" {
			key = ns + "/" + key
		}
		out.Pods[key] = total
	}
	return out, nil
}

func isMetricsUnavailableErr(err error) bool {
	return apierrors.IsNotFound(err) || meta.IsNoMatchError(err) || apierrors.IsServiceUnavailable(err)
}

func parseResourceUsage(usage map[string]string) model.ResourceUsage {
	var out model.ResourceUsage
	if rawCPU := usage["cpu"]; rawCPU != "" {
		if q, err := resource.ParseQuantity(rawCPU); err == nil {
			out.CPUMillis = q.MilliValue()
		}
	}
	if rawMem := usage["memory"]; rawMem != "" {
		if q, err := resource.ParseQuantity(rawMem); err == nil {
			out.MemBytes = q.Value()
		}
	}
	return out
}

func parseAnyUsage(usage map[string]any) model.ResourceUsage {
	strMap := make(map[string]string, 2)
	if v, ok := usage["cpu"].(string); ok {
		strMap["cpu"] = v
	}
	if v, ok := usage["memory"].(string); ok {
		strMap["memory"] = v
	}
	return parseResourceUsage(strMap)
}
