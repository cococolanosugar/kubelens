package kube

import (
	"context"
	"errors"
	"fmt"
	"sort"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// ServiceRoute is one Gateway API route that targets a Service.
type ServiceRoute struct {
	Kind       string
	APIVersion string
	Namespace  string
	Name       string
	Hostnames  string
	Parents    string
	Age        string
}

// RoutesForService lists Gateway API routes whose backend refs name this
// Service, across every route kind the cluster serves. Kinds that are not
// installed are skipped. A kind the API will not list is reported with the
// routes that did list.
func (c *Connection) RoutesForService(ctx context.Context, namespace, name string) ([]ServiceRoute, error) {
	if c == nil || c.dyn == nil || namespace == "" || name == "" {
		return nil, nil
	}
	var (
		routes []ServiceRoute
		errs   []error
	)
	for _, kind := range c.kinds {
		if kind.Resource.Group != gatewayNetworkingGroup || !IsGatewayRoute(kind.KindName) {
			continue
		}
		list, err := c.dyn.Resource(kind.Resource).List(ctx, metav1.ListOptions{})
		if err != nil {
			errs = append(errs, fmt.Errorf("list %s: %w", kind.KindName, err))
			continue
		}
		for i := range list.Items {
			item := &list.Items[i]
			if !routeTargetsService(item, namespace, name) {
				continue
			}
			routes = append(routes, serviceRouteFrom(item))
		}
	}
	sort.Slice(routes, func(i, j int) bool {
		ri, rj := routeRank(routes[i].Kind), routeRank(routes[j].Kind)
		if ri != rj {
			return ri < rj
		}
		if routes[i].Namespace != routes[j].Namespace {
			return routes[i].Namespace < routes[j].Namespace
		}
		return routes[i].Name < routes[j].Name
	})
	return routes, errors.Join(errs...)
}

func routeRank(kindName string) int {
	_, rank, ok := gatewaySpec(kindName)
	if !ok {
		return len(gatewayKindSpecs)
	}
	return rank
}

func serviceRouteFrom(object *unstructured.Unstructured) ServiceRoute {
	return ServiceRoute{
		Kind:       object.GetKind(),
		APIVersion: object.GetAPIVersion(),
		Namespace:  object.GetNamespace(),
		Name:       object.GetName(),
		Hostnames:  gatewayCell(object, Column{Name: "Hostnames"}),
		Parents:    gatewayCell(object, Column{Name: "Parent Gateways"}),
		Age:        ageOf(object.GetCreationTimestamp().Time),
	}
}

// routeTargetsService reports whether any backend ref of the route names the
// Service. An empty kind or group means Service in the core group, and an
// empty backend namespace means the route's own namespace.
func routeTargetsService(object *unstructured.Unstructured, serviceNamespace, serviceName string) bool {
	routeNamespace := object.GetNamespace()
	for _, rule := range nestedSlice(object, "spec", "rules") {
		fields, ok := rule.(map[string]any)
		if !ok {
			continue
		}
		refs, _, _ := unstructured.NestedSlice(fields, "backendRefs")
		for _, ref := range refs {
			backend, ok := ref.(map[string]any)
			if !ok {
				continue
			}
			if backendNamesService(backend, routeNamespace, serviceNamespace, serviceName) {
				return true
			}
		}
	}
	return false
}

func backendNamesService(ref map[string]any, routeNamespace, serviceNamespace, serviceName string) bool {
	name, _ := ref["name"].(string)
	if name != serviceName || !isServiceRef(ref) {
		return false
	}
	namespace, _ := ref["namespace"].(string)
	if namespace == "" {
		namespace = routeNamespace
	}
	return namespace == serviceNamespace
}
