package kube

import (
	"context"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"

	"github.com/xushc/kubelens/internal/model"
)

var (
	pdbGVR           = policyv1.SchemeGroupVersion.WithResource("poddisruptionbudgets")
	endpointSliceGVR = discoveryv1.SchemeGroupVersion.WithResource("endpointslices")
)

func pdbObject() runtime.Object           { return &policyv1.PodDisruptionBudget{} }
func endpointSliceObject() runtime.Object { return &discoveryv1.EndpointSlice{} }

var (
	EndpointsSchema       = model.NewSchema(model.KeyAge, model.KeyEndpoints)
	EndpointSlicesSchema  = model.NewSchema(model.KeyAge, model.KeyAddressType, model.KeyPorts, model.KeyEndpoints)
	NetworkPoliciesSchema = model.NewSchema(model.KeyAge, model.KeyPodSelector)
	PDBsSchema            = model.NewSchema(model.KeyAge, model.KeyMinAvailable, model.KeyMaxUnavail, model.KeyAllowed)
	ResourceQuotasSchema  = model.NewSchema(model.KeyAge, model.KeyScopes)
	LimitRangesSchema     = model.NewSchema(model.KeyAge)
)

func watchEndpoints(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().Endpoints(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchEndpointSlices(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.DiscoveryV1().EndpointSlices(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchNetworkPolicies(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.NetworkingV1().NetworkPolicies(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchPDBs(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.PolicyV1().PodDisruptionBudgets(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchResourceQuotas(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().ResourceQuotas(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchLimitRanges(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().LimitRanges(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func endpointsRow(obj any) model.Row {
	ep, ok := obj.(*corev1.Endpoints)
	if !ok {
		return model.Row{}
	}
	text, count := formatEndpoints(ep)
	status := "Active"
	if count == 0 {
		status = "Empty"
	}
	return rowOf(EndpointsSchema, ep, status, ep.CreationTimestamp.Time, text)
}

func endpointsDetail(obj any) model.Detail {
	ep, ok := obj.(*corev1.Endpoints)
	if !ok {
		return model.Detail{}
	}
	text, count := formatEndpoints(ep)
	status := "Active"
	if count == 0 {
		status = "Empty"
	}
	detail := detailOf(ep, "Endpoints", "v1", status, []model.Label{
		{Name: "Endpoints", Value: text},
		{Name: "Ready addresses", Value: fmt.Sprint(count)},
	})
	detail.Links = append(detail.Links, model.Link{
		Label: "Service", Kind: "Service", Namespace: ep.Namespace, Name: ep.Name,
	})
	seen := map[string]bool{}
	for _, sub := range ep.Subsets {
		for _, addr := range sub.Addresses {
			if addr.TargetRef != nil && addr.TargetRef.Kind == "Pod" && addr.TargetRef.Name != "" && !seen[addr.TargetRef.Name] {
				seen[addr.TargetRef.Name] = true
				detail.Links = append(detail.Links, model.Link{
					Label: "Target pod", Kind: "Pod", Namespace: addr.TargetRef.Namespace, Name: addr.TargetRef.Name,
				})
			}
		}
	}
	return detail
}

func formatEndpoints(ep *corev1.Endpoints) (string, int) {
	var addrs []string
	ready := 0
	for _, sub := range ep.Subsets {
		ready += len(sub.Addresses)
		if len(sub.Ports) == 0 {
			for _, a := range sub.Addresses {
				addrs = append(addrs, a.IP)
			}
			continue
		}
		for _, a := range sub.Addresses {
			for _, p := range sub.Ports {
				addrs = append(addrs, fmt.Sprintf("%s:%d", a.IP, p.Port))
			}
		}
	}
	if len(addrs) == 0 {
		return "<none>", 0
	}
	if len(addrs) > 3 {
		return fmt.Sprintf("%s + %d more", strings.Join(addrs[:3], ", "), len(addrs)-3), ready
	}
	return strings.Join(addrs, ", "), ready
}

func endpointSliceRow(obj any) model.Row {
	es, ok := obj.(*discoveryv1.EndpointSlice)
	if !ok {
		return model.Row{}
	}
	ports, endpoints := formatEndpointSlice(es)
	status := "Ready"
	if endpoints == "<none>" {
		status = "Empty"
	}
	return rowOf(EndpointSlicesSchema, es, status, es.CreationTimestamp.Time,
		string(es.AddressType),
		ports,
		endpoints,
	)
}

func endpointSliceDetail(obj any) model.Detail {
	es, ok := obj.(*discoveryv1.EndpointSlice)
	if !ok {
		return model.Detail{}
	}
	ports, endpoints := formatEndpointSlice(es)
	status := "Ready"
	if endpoints == "<none>" {
		status = "Empty"
	}
	detail := detailOf(es, "EndpointSlice", "discovery.k8s.io/v1", status, []model.Label{
		{Name: "Address type", Value: string(es.AddressType)},
		{Name: "Ports", Value: ports},
		{Name: "Endpoints", Value: endpoints},
	})
	if svc := es.Labels[discoveryv1.LabelServiceName]; svc != "" {
		detail.Links = append(detail.Links, model.Link{
			Label: "Service", Kind: "Service", Namespace: es.Namespace, Name: svc,
		})
	}
	seen := map[string]bool{}
	for _, ep := range es.Endpoints {
		if ep.TargetRef != nil && ep.TargetRef.Kind == "Pod" && ep.TargetRef.Name != "" && !seen[ep.TargetRef.Name] {
			seen[ep.TargetRef.Name] = true
			detail.Links = append(detail.Links, model.Link{
				Label: "Target pod", Kind: "Pod", Namespace: ep.TargetRef.Namespace, Name: ep.TargetRef.Name,
			})
		}
	}
	return detail
}

func formatEndpointSlice(es *discoveryv1.EndpointSlice) (portsText, addrsText string) {
	var pParts []string
	for _, p := range es.Ports {
		if p.Port == nil {
			continue
		}
		proto := "TCP"
		if p.Protocol != nil {
			proto = string(*p.Protocol)
		}
		pParts = append(pParts, fmt.Sprintf("%d/%s", *p.Port, proto))
	}
	portsText = "<none>"
	if len(pParts) > 0 {
		portsText = strings.Join(pParts, ",")
	}
	var addrs []string
	for _, ep := range es.Endpoints {
		addrs = append(addrs, ep.Addresses...)
	}
	if len(addrs) == 0 {
		return portsText, "<none>"
	}
	if len(addrs) > 3 {
		return portsText, fmt.Sprintf("%s + %d more", strings.Join(addrs[:3], ","), len(addrs)-3)
	}
	return portsText, strings.Join(addrs, ",")
}

func networkPolicyRow(obj any) model.Row {
	np, ok := obj.(*networkingv1.NetworkPolicy)
	if !ok {
		return model.Row{}
	}
	sel := selectorText(np.Spec.PodSelector.MatchLabels)
	if sel == "" {
		sel = "<all pods>"
	}
	return rowOf(NetworkPoliciesSchema, np, "Active", np.CreationTimestamp.Time, sel)
}

func networkPolicyDetail(obj any) model.Detail {
	np, ok := obj.(*networkingv1.NetworkPolicy)
	if !ok {
		return model.Detail{}
	}
	sel := selectorText(np.Spec.PodSelector.MatchLabels)
	if sel == "" {
		sel = "<all pods>"
	}
	var types []string
	for _, pt := range np.Spec.PolicyTypes {
		types = append(types, string(pt))
	}
	if len(types) == 0 {
		types = []string{"Ingress"}
	}
	detail := detailOf(np, "NetworkPolicy", "networking.k8s.io/v1", "Active", []model.Label{
		{Name: "Pod selector", Value: sel},
		{Name: "Policy types", Value: strings.Join(types, ", ")},
		{Name: "Ingress rules", Value: fmt.Sprint(len(np.Spec.Ingress))},
		{Name: "Egress rules", Value: fmt.Sprint(len(np.Spec.Egress))},
	})
	if len(np.Spec.PodSelector.MatchLabels) > 0 {
		detail.Selector = np.Spec.PodSelector.MatchLabels
	}
	for _, ing := range np.Spec.Ingress {
		detail.NetworkPolicyRules = append(detail.NetworkPolicyRules, formatNetPolRule("Ingress", formatNetPolPeers("from", ing.From), ing.Ports))
	}
	for _, eg := range np.Spec.Egress {
		detail.NetworkPolicyRules = append(detail.NetworkPolicyRules, formatNetPolRule("Egress", formatNetPolPeers("to", eg.To), eg.Ports))
	}
	return detail
}

func formatNetPolRule(dir, peers string, ports []networkingv1.NetworkPolicyPort) string {
	var portParts []string
	for _, p := range ports {
		proto := "TCP"
		if p.Protocol != nil {
			proto = string(*p.Protocol)
		}
		if p.Port != nil {
			portParts = append(portParts, p.Port.String()+"/"+proto)
		} else {
			portParts = append(portParts, "any/"+proto)
		}
	}
	portText := "all ports"
	if len(portParts) > 0 {
		portText = strings.Join(portParts, ", ")
	}
	return fmt.Sprintf("%s: %s · %s", dir, peers, portText)
}

func formatNetPolPeers(verb string, peers []networkingv1.NetworkPolicyPeer) string {
	if len(peers) == 0 {
		return verb + " all"
	}
	var parts []string
	for _, peer := range peers {
		switch {
		case peer.IPBlock != nil:
			parts = append(parts, peer.IPBlock.CIDR)
		case peer.NamespaceSelector != nil || peer.PodSelector != nil:
			var segs []string
			if peer.NamespaceSelector != nil {
				sel := selectorText(peer.NamespaceSelector.MatchLabels)
				if sel == "" {
					sel = "*"
				}
				segs = append(segs, "ns:"+sel)
			}
			if peer.PodSelector != nil {
				sel := selectorText(peer.PodSelector.MatchLabels)
				if sel == "" {
					sel = "*"
				}
				segs = append(segs, "pod:"+sel)
			}
			parts = append(parts, strings.Join(segs, " "))
		}
	}
	if len(parts) == 0 {
		return verb + " all"
	}
	return verb + " " + strings.Join(parts, ", ")
}

func pdbRow(obj any) model.Row {
	pdb, ok := obj.(*policyv1.PodDisruptionBudget)
	if !ok {
		return model.Row{}
	}
	status := "Healthy"
	if pdb.Status.DisruptionsAllowed == 0 && pdb.Status.ExpectedPods > 0 {
		status = "Restricted"
	}
	return rowOf(PDBsSchema, pdb, status, pdb.CreationTimestamp.Time,
		intOrStrText(pdb.Spec.MinAvailable),
		intOrStrText(pdb.Spec.MaxUnavailable),
		fmt.Sprint(pdb.Status.DisruptionsAllowed),
	)
}

func pdbDetail(obj any) model.Detail {
	pdb, ok := obj.(*policyv1.PodDisruptionBudget)
	if !ok {
		return model.Detail{}
	}
	status := "Healthy"
	if pdb.Status.DisruptionsAllowed == 0 && pdb.Status.ExpectedPods > 0 {
		status = "Restricted"
	}
	detail := detailOf(pdb, "PodDisruptionBudget", "policy/v1", status, []model.Label{
		{Name: "Min available", Value: intOrStrText(pdb.Spec.MinAvailable)},
		{Name: "Max unavailable", Value: intOrStrText(pdb.Spec.MaxUnavailable)},
		{Name: "Allowed disruptions", Value: fmt.Sprint(pdb.Status.DisruptionsAllowed)},
		{Name: "Current / Desired", Value: fmt.Sprintf("%d / %d", pdb.Status.CurrentHealthy, pdb.Status.DesiredHealthy)},
		{Name: "Expected pods", Value: fmt.Sprint(pdb.Status.ExpectedPods)},
	})
	if pdb.Spec.Selector != nil && len(pdb.Spec.Selector.MatchLabels) > 0 {
		detail.Selector = pdb.Spec.Selector.MatchLabels
	}
	return detail
}

func intOrStrText(v *intstr.IntOrString) string {
	if v == nil {
		return "<none>"
	}
	return v.String()
}

func resourceQuotaRow(obj any) model.Row {
	rq, ok := obj.(*corev1.ResourceQuota)
	if !ok {
		return model.Row{}
	}
	var scopes []string
	for _, s := range rq.Spec.Scopes {
		scopes = append(scopes, string(s))
	}
	scopeText := "<none>"
	if len(scopes) > 0 {
		scopeText = strings.Join(scopes, ",")
	}
	return rowOf(ResourceQuotasSchema, rq, "Active", rq.CreationTimestamp.Time, scopeText)
}

func resourceQuotaDetail(obj any) model.Detail {
	rq, ok := obj.(*corev1.ResourceQuota)
	if !ok {
		return model.Detail{}
	}
	keys := make([]string, 0, len(rq.Status.Hard))
	for k := range rq.Status.Hard {
		keys = append(keys, string(k))
	}
	if len(keys) == 0 {
		for k := range rq.Spec.Hard {
			keys = append(keys, string(k))
		}
	}
	sort.Strings(keys)
	var fields []model.Label
	for _, k := range keys {
		rk := corev1.ResourceName(k)
		hard, hasHard := rq.Status.Hard[rk]
		if !hasHard {
			hard = rq.Spec.Hard[rk]
		}
		used, hasUsed := rq.Status.Used[rk]
		val := hard.String()
		if hasUsed {
			val = used.String() + " / " + hard.String()
		}
		fields = append(fields, model.Label{Name: k, Value: val})
	}
	if len(fields) == 0 {
		fields = []model.Label{{Name: "Resources", Value: "<none>"}}
	}
	return detailOf(rq, "ResourceQuota", "v1", "Active", fields)
}

func limitRangeRow(obj any) model.Row {
	lr, ok := obj.(*corev1.LimitRange)
	if !ok {
		return model.Row{}
	}
	return rowOf(LimitRangesSchema, lr, "Active", lr.CreationTimestamp.Time)
}

func limitRangeDetail(obj any) model.Detail {
	lr, ok := obj.(*corev1.LimitRange)
	if !ok {
		return model.Detail{}
	}
	var fields []model.Label
	for _, item := range lr.Spec.Limits {
		var parts []string
		for k, q := range item.Default {
			parts = append(parts, fmt.Sprintf("default %s=%s", k, q.String()))
		}
		for k, q := range item.DefaultRequest {
			parts = append(parts, fmt.Sprintf("req %s=%s", k, q.String()))
		}
		for k, q := range item.Max {
			parts = append(parts, fmt.Sprintf("max %s=%s", k, q.String()))
		}
		for k, q := range item.Min {
			parts = append(parts, fmt.Sprintf("min %s=%s", k, q.String()))
		}
		sort.Strings(parts)
		fields = append(fields, model.Label{
			Name:  string(item.Type),
			Value: orNone(strings.Join(parts, ", ")),
		})
	}
	if len(fields) == 0 {
		fields = []model.Label{{Name: "Limits", Value: "<none>"}}
	}
	return detailOf(lr, "LimitRange", "v1", "Active", fields)
}
