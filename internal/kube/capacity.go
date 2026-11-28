package kube

import (
	corev1 "k8s.io/api/core/v1"

	"github.com/xushc/kubelens/internal/model"
)

// Capacity aggregates CPU/memory requests and limits from active pods against
// node allocatable capacity using the warmed Nodes and Pods informer caches.
func (c *Connection) Capacity() (model.ClusterCapacity, bool) {
	nw, nok := c.watches[watchKey{kind: KindNodes, namespace: ""}]
	pw, pok := c.watches[watchKey{kind: KindPods, namespace: ""}]
	if !nok || !pok || nw.informer == nil || pw.informer == nil {
		return model.ClusterCapacity{}, false
	}
	if !nw.informer.HasSynced() || !pw.informer.HasSynced() {
		return model.ClusterCapacity{}, false
	}
	rawNodes := nw.informer.GetStore().List()
	rawPods := pw.informer.GetStore().List()
	nodes := make([]*corev1.Node, 0, len(rawNodes))
	for _, item := range rawNodes {
		if n, ok := item.(*corev1.Node); ok {
			nodes = append(nodes, n)
		}
	}
	pods := make([]*corev1.Pod, 0, len(rawPods))
	for _, item := range rawPods {
		if p, ok := item.(*corev1.Pod); ok {
			pods = append(pods, p)
		}
	}
	return ComputeClusterCapacity(nodes, pods), true
}

// NodeCapacity aggregates CPU/memory requests and limits from active pods
// scheduled onto nodeName against that node's allocatable capacity.
func (c *Connection) NodeCapacity(nodeName string) (model.ClusterCapacity, bool) {
	nw, nok := c.watches[watchKey{kind: KindNodes, namespace: ""}]
	pw, pok := c.watches[watchKey{kind: KindPods, namespace: ""}]
	if !nok || !pok || nw.informer == nil || pw.informer == nil {
		return model.ClusterCapacity{}, false
	}
	if !nw.informer.HasSynced() || !pw.informer.HasSynced() {
		return model.ClusterCapacity{}, false
	}
	var targetNode []*corev1.Node
	for _, item := range nw.informer.GetStore().List() {
		if n, ok := item.(*corev1.Node); ok && n.Name == nodeName {
			targetNode = []*corev1.Node{n}
			break
		}
	}
	if len(targetNode) == 0 {
		return model.ClusterCapacity{}, false
	}
	var nodePods []*corev1.Pod
	for _, item := range pw.informer.GetStore().List() {
		if p, ok := item.(*corev1.Pod); ok && p.Spec.NodeName == nodeName {
			nodePods = append(nodePods, p)
		}
	}
	return ComputeClusterCapacity(targetNode, nodePods), true
}

// ComputeClusterCapacity computes cluster-wide CPU, memory and pod capacity
// totals from Node statuses and active Pod specifications.
func ComputeClusterCapacity(nodes []*corev1.Node, pods []*corev1.Pod) model.ClusterCapacity {
	var out model.ClusterCapacity
	for _, n := range nodes {
		if n == nil {
			continue
		}
		out.CPUCapacityMillis += n.Status.Capacity.Cpu().MilliValue()
		out.CPUAllocatableMillis += n.Status.Allocatable.Cpu().MilliValue()
		out.MemCapacityBytes += n.Status.Capacity.Memory().Value()
		out.MemAllocatableBytes += n.Status.Allocatable.Memory().Value()
		out.PodCapacity += n.Status.Allocatable.Pods().Value()
	}
	for _, p := range pods {
		if p == nil || p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
			continue
		}
		out.PodCount++
		cpuReq, cpuLim, memReq, memLim := podResources(p)
		out.CPURequestMillis += cpuReq
		out.CPULimitMillis += cpuLim
		out.MemRequestBytes += memReq
		out.MemLimitBytes += memLim
	}
	return out
}

func podResources(p *corev1.Pod) (cpuReq, cpuLim, memReq, memLim int64) {
	for _, c := range p.Spec.Containers {
		cpuReq += c.Resources.Requests.Cpu().MilliValue()
		cpuLim += c.Resources.Limits.Cpu().MilliValue()
		memReq += c.Resources.Requests.Memory().Value()
		memLim += c.Resources.Limits.Memory().Value()
	}
	for _, c := range p.Spec.InitContainers {
		if v := c.Resources.Requests.Cpu().MilliValue(); v > cpuReq {
			cpuReq = v
		}
		if v := c.Resources.Limits.Cpu().MilliValue(); v > cpuLim {
			cpuLim = v
		}
		if v := c.Resources.Requests.Memory().Value(); v > memReq {
			memReq = v
		}
		if v := c.Resources.Limits.Memory().Value(); v > memLim {
			memLim = v
		}
	}
	if len(p.Spec.Overhead) > 0 {
		cpuReq += p.Spec.Overhead.Cpu().MilliValue()
		memReq += p.Spec.Overhead.Memory().Value()
	}
	return cpuReq, cpuLim, memReq, memLim
}
