package kube

import (
	"fmt"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/xushc/kubelens/internal/model"
)

// gatewayNetworkingGroup is the API group of Kubernetes Gateway API.
// Kinds in it join the Gateway API catalog heading when the cluster serves them.
const gatewayNetworkingGroup = "gateway.networking.k8s.io"

// gatewayKindSpec is one Gateway API kind Kubelens knows how to present:
// the sidebar name Lens uses, and the columns Lens shows for it.
type gatewayKindSpec struct {
	apiKind string
	name    string
	columns []Column
}

// gatewayKindSpecs is the Lens navigator order. A kind is absent from the
// catalog until the cluster serves a listable CRD for it, so experimental
// kinds simply do not appear when those CRDs are not installed.
var gatewayKindSpecs = []gatewayKindSpec{
	{apiKind: "Gateway", name: "Gateways", columns: []Column{
		{Name: "Class", Type: ColumnString},
		{Name: "Addresses", Type: ColumnString},
		{Name: "Programmed", Type: ColumnString},
		{Name: "Listeners", Type: ColumnInteger},
	}},
	{apiKind: "GatewayClass", name: "Gateway Classes", columns: []Column{
		{Name: "Controller", Type: ColumnString},
		{Name: "Accepted", Type: ColumnString},
	}},
	{apiKind: "HTTPRoute", name: "HTTP Routes", columns: gatewayHTTPColumns},
	{apiKind: "GRPCRoute", name: "gRPC Routes", columns: gatewayHTTPColumns},
	{apiKind: "TCPRoute", name: "TCP Routes", columns: gatewayL4Columns},
	{apiKind: "UDPRoute", name: "UDP Routes", columns: gatewayL4Columns},
	{apiKind: "TLSRoute", name: "TLS Routes", columns: []Column{
		{Name: "Hostnames", Type: ColumnString},
		{Name: "Parent Gateways", Type: ColumnString},
	}},
	{apiKind: "ListenerSet", name: "Listener Sets", columns: []Column{
		{Name: "Parent Gateway", Type: ColumnString},
		{Name: "Listeners", Type: ColumnInteger},
		{Name: "Attached Routes", Type: ColumnInteger},
	}},
	{apiKind: "ReferenceGrant", name: "Reference Grants", columns: []Column{
		{Name: "From", Type: ColumnString},
		{Name: "To", Type: ColumnString},
	}},
	{apiKind: "BackendTLSPolicy", name: "Backend TLS Policies", columns: []Column{
		{Name: "Target Services", Type: ColumnString},
		{Name: "Validation", Type: ColumnString},
	}},
}

var gatewayHTTPColumns = []Column{
	{Name: "Hostnames", Type: ColumnString},
	{Name: "Parent Gateways", Type: ColumnString},
	{Name: "Rules", Type: ColumnInteger},
}

var gatewayL4Columns = []Column{
	{Name: "Parent Gateways", Type: ColumnString},
}

// gatewaySpec finds the Lens presentation of an API kind.
func gatewaySpec(apiKind string) (gatewayKindSpec, int, bool) {
	for i, spec := range gatewayKindSpecs {
		if spec.apiKind == apiKind {
			return spec, i, true
		}
	}
	return gatewayKindSpec{}, 0, false
}

// gatewayCatalogRank is the Lens order of a Gateway API kind, for the sidebar.
func gatewayCatalogRank(kind Kind) (int, bool) {
	if kind.Group != GroupGatewayAPI {
		return 0, false
	}
	_, rank, ok := gatewaySpec(kind.KindName)
	return rank, ok
}

// IsGatewayRoute reports whether a kind is a Gateway API route that can target
// a Service (HTTP, gRPC, TCP, UDP, TLS).
func IsGatewayRoute(kindName string) bool {
	switch kindName {
	case "HTTPRoute", "GRPCRoute", "TCPRoute", "UDPRoute", "TLSRoute":
		return true
	default:
		return false
	}
}

// styleGatewayAPI turns a discovered gateway.networking.k8s.io kind into the
// Lens catalog entry: its own heading, Lens name, and curated columns.
// Kinds the catalog does not know stay on the generic CRD path.
func styleGatewayAPI(kind *Kind) bool {
	if kind == nil || kind.Resource.Group != gatewayNetworkingGroup {
		return false
	}
	spec, _, ok := gatewaySpec(kind.KindName)
	if !ok {
		return false
	}
	kind.Name = spec.name
	kind.Group = GroupGatewayAPI
	kind.Columns = append([]Column(nil), spec.columns...)
	kind.Row = gatewayRow(kind.Columns)
	kind.Detail = gatewayDetail(kind.Resource, kind.Columns)
	return true
}

// preferKindName keeps name for the kind being added. When another discovered
// kind already took it, that other kind is renamed to "name (group)" so the
// Gateway API entry can keep the Lens name.
func preferKindName(name string, found []Kind, taken map[string]bool) string {
	if !taken[name] {
		return name
	}
	for i := range found {
		if found[i].Name != name {
			continue
		}
		alt := uniqueKindName(name, found[i].Group, taken)
		delete(taken, name)
		found[i].Name = alt
		taken[alt] = true
		return name
	}
	return uniqueKindName(name, GroupGatewayAPI, taken)
}

// gatewayRow reads a Gateway API table row from the curated columns.
func gatewayRow(columns []Column) func(any) model.Row {
	keys := dynamicCellKeys(columns)
	schema := model.NewSchema(keys...)
	return func(obj any) model.Row {
		object, ok := obj.(*unstructured.Unstructured)
		if !ok {
			return model.Row{}
		}
		created := object.GetCreationTimestamp().Time
		status := ""
		cells := make([]string, 0, len(keys))
		cells = append(cells, ageOf(created))
		for _, column := range columns {
			value := gatewayCell(object, column)
			switch column.Key() {
			case model.KeyName, model.KeyNamespace, model.KeyAge:
			case model.KeyStatus:
				if status == "" {
					status = value
				}
			default:
				if status == "" && (column.Name == "Programmed" || column.Name == "Accepted") {
					status = value
				}
				cells = append(cells, value)
			}
		}
		row := model.NewRow(schema, object.GetNamespace(), object.GetName(), status, created, cells...)
		if labels := object.GetLabels(); len(labels) > 0 {
			row.Labels = labels
		}
		return row
	}
}

// gatewayDetail reads the panel of a Gateway API object: the curated columns,
// plus the object as YAML.
func gatewayDetail(resource schema.GroupVersionResource, columns []Column) func(any) model.Detail {
	return func(obj any) model.Detail {
		object, ok := obj.(*unstructured.Unstructured)
		if !ok {
			return model.Detail{}
		}
		fields := make([]model.Label, 0, len(columns)+2)
		fields = append(fields,
			model.Label{Name: "API version", Value: orNone(object.GetAPIVersion())},
			model.Label{Name: "Resource", Value: gvrName(resource)},
		)
		status := ""
		for _, column := range columns {
			value := gatewayCell(object, column)
			fields = append(fields, model.Label{Name: column.Name, Value: value})
			if status == "" && (column.Name == "Programmed" || column.Name == "Accepted") {
				status = value
			}
		}
		created := object.GetCreationTimestamp().Time
		return model.Detail{
			Kind:      object.GetKind(),
			Namespace: object.GetNamespace(),
			Name:      object.GetName(),
			Status:    status,
			Age:       ageOf(created),
			Created:   created,
			Fields:    fields,
			Labels:    sortedLabels(object.GetLabels()),
			YAML:      yamlOf(object, object.GetAPIVersion(), object.GetKind()),
		}
	}
}

// gatewayCell reads one curated Gateway API column.
func gatewayCell(object *unstructured.Unstructured, column Column) string {
	if object == nil {
		return "<none>"
	}
	switch column.Name {
	case "Class":
		return orNone(nestedString(object, "spec", "gatewayClassName"))
	case "Controller":
		return orNone(nestedString(object, "spec", "controllerName"))
	case "Addresses":
		return joinOrNone(addressValues(object))
	case "Programmed":
		return conditionStatus(object, "Programmed")
	case "Accepted":
		return conditionStatus(object, "Accepted")
	case "Listeners":
		return countAt(object, "spec", "listeners")
	case "Hostnames":
		return joinOrNone(nestedStrings(object, "spec", "hostnames"))
	case "Parent Gateways":
		return joinOrNone(parentGateways(object))
	case "Parent Gateway":
		return orNone(formatRef(nestedMap(object, "spec", "parentRef"), true))
	case "Rules":
		return countAt(object, "spec", "rules")
	case "Attached Routes":
		return attachedRoutes(object)
	case "Target Services":
		return joinOrNone(targetServices(object))
	case "Validation":
		return validationMode(object)
	case "From":
		return joinOrNone(grantPeers(object, "from"))
	case "To":
		return joinOrNone(grantPeers(object, "to"))
	default:
		return "<none>"
	}
}

func nestedString(object *unstructured.Unstructured, fields ...string) string {
	value, _, _ := unstructured.NestedString(object.Object, fields...)
	return value
}

func nestedStrings(object *unstructured.Unstructured, fields ...string) []string {
	values, _, _ := unstructured.NestedStringSlice(object.Object, fields...)
	return values
}

func nestedMap(object *unstructured.Unstructured, fields ...string) map[string]any {
	value, _, _ := unstructured.NestedMap(object.Object, fields...)
	return value
}

func nestedSlice(object *unstructured.Unstructured, fields ...string) []any {
	value, _, _ := unstructured.NestedSlice(object.Object, fields...)
	return value
}

func countAt(object *unstructured.Unstructured, fields ...string) string {
	return strconv.Itoa(len(nestedSlice(object, fields...)))
}

func joinOrNone(parts []string) string {
	parts = compact(parts)
	if len(parts) == 0 {
		return "<none>"
	}
	return strings.Join(parts, ", ")
}

func compact(parts []string) []string {
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return out
}

func addressValues(object *unstructured.Unstructured) []string {
	var values []string
	for _, item := range nestedSlice(object, "status", "addresses") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if value, _ := fields["value"].(string); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func conditionStatus(object *unstructured.Unstructured, typ string) string {
	for _, item := range nestedSlice(object, "status", "conditions") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if fmt.Sprint(fields["type"]) != typ {
			continue
		}
		status, _ := fields["status"].(string)
		return orNone(status)
	}
	return "<none>"
}

// parentGateways lists the Gateways a route attaches to. Status parents are
// what the controller accepted; spec.parentRefs is the fallback before status
// exists.
func parentGateways(object *unstructured.Unstructured) []string {
	if names := gatewayNames(parentRefs(object, "status", "parents")); len(names) > 0 {
		return names
	}
	return gatewayNames(asRefs(nestedSlice(object, "spec", "parentRefs")))
}

func parentRefs(object *unstructured.Unstructured, fields ...string) []map[string]any {
	var refs []map[string]any
	for _, item := range nestedSlice(object, fields...) {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		ref, _, _ := unstructured.NestedMap(entry, "parentRef")
		if ref == nil {
			continue
		}
		refs = append(refs, ref)
	}
	return refs
}

func asRefs(list []any) []map[string]any {
	refs := make([]map[string]any, 0, len(list))
	for _, item := range list {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		refs = append(refs, fields)
	}
	return refs
}

func gatewayNames(refs []map[string]any) []string {
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, formatRef(ref, true))
	}
	return names
}

// formatRef writes namespace/name. onlyGateway drops refs whose kind is set
// to something other than Gateway.
func formatRef(ref map[string]any, onlyGateway bool) string {
	if ref == nil {
		return ""
	}
	kind, _ := ref["kind"].(string)
	if onlyGateway && kind != "" && !strings.EqualFold(kind, "Gateway") {
		return ""
	}
	name, _ := ref["name"].(string)
	if name == "" {
		return ""
	}
	namespace, _ := ref["namespace"].(string)
	if namespace == "" {
		return name
	}
	return namespace + "/" + name
}

func attachedRoutes(object *unstructured.Unstructured) string {
	total := 0
	for _, item := range nestedSlice(object, "status", "listeners") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		n, ok := asInt(fields["attachedRoutes"])
		if !ok {
			continue
		}
		total += n
	}
	return strconv.Itoa(total)
}

func asInt(value any) (int, bool) {
	switch n := value.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func targetServices(object *unstructured.Unstructured) []string {
	var names []string
	for _, item := range nestedSlice(object, "spec", "targetRefs") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if !isServiceRef(fields) {
			continue
		}
		names = append(names, formatRef(fields, false))
	}
	return names
}

func isServiceRef(ref map[string]any) bool {
	kind, _ := ref["kind"].(string)
	if kind != "" && !strings.EqualFold(kind, "Service") {
		return false
	}
	group, _ := ref["group"].(string)
	return group == "" || group == "core"
}

func validationMode(object *unstructured.Unstructured) string {
	if mode := nestedString(object, "spec", "validation", "wellKnownCACertificates"); mode != "" {
		return mode
	}
	if len(nestedSlice(object, "spec", "validation", "caCertificateRefs")) > 0 {
		return "CA refs"
	}
	if host := nestedString(object, "spec", "validation", "hostname"); host != "" {
		return host
	}
	return "<none>"
}

func grantPeers(object *unstructured.Unstructured, field string) []string {
	var peers []string
	for _, item := range nestedSlice(object, "spec", field) {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := fields["kind"].(string)
		if kind == "" {
			continue
		}
		namespace, _ := fields["namespace"].(string)
		name, _ := fields["name"].(string)
		text := kind
		if name != "" {
			text = kind + "/" + name
		}
		if namespace != "" {
			text = namespace + "/" + text
		}
		peers = append(peers, text)
	}
	return peers
}
