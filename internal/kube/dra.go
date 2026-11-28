package kube

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/xushc/kubelens/internal/model"
)

// ResourceGroup is the API group of Kubernetes Dynamic Resource Allocation.
// Lens reads the stable v1 that Kubernetes serves from 1.34. Clusters that
// only have an older beta do not show the Device Resources group.
const (
	ResourceGroup   = "resource.k8s.io"
	ResourceVersion = "v1"
)

// draResources are the four views Lens puts under Device Resources, in that
// order. The key is the resource name discovery reports.
var draResources = []struct {
	resource string
	kind     string
}{
	{"resourceclaims", "ResourceClaim"},
	{"resourceclaimtemplates", "ResourceClaimTemplate"},
	{"deviceclasses", "DeviceClass"},
	{"resourceslices", "ResourceSlice"},
}

// draKindSpec is one Device Resources kind: the sidebar name Lens uses and
// the columns Lens shows.
type draKindSpec struct {
	apiKind string
	name    string
	columns []Column
}

var draKindSpecs = []draKindSpec{
	{apiKind: "ResourceClaim", name: KindResourceClaims, columns: []Column{
		{Name: "Status", Type: ColumnString, RowKey: model.KeyDeviceHealth, Width: 220},
		{Name: "State", Type: ColumnString, Width: 200},
		{Name: "Device Classes", Type: ColumnString, Width: 180},
	}},
	{apiKind: "ResourceClaimTemplate", name: KindResourceClaimTemplates, columns: []Column{
		{Name: "Device Classes", Type: ColumnString, Width: 180},
	}},
	{apiKind: "DeviceClass", name: KindDeviceClasses, columns: []Column{
		{Name: "Driver", Type: ColumnString, Width: 200},
	}},
	{apiKind: "ResourceSlice", name: KindResourceSlices, columns: []Column{
		{Name: "Driver", Type: ColumnString, Width: 200},
		{Name: "Pool", Type: ColumnString, Width: 160},
		{Name: "Node", Type: ColumnString, Width: 140},
		{Name: "Devices", Type: ColumnInteger, Width: 80},
		{Name: "Allocated", Type: ColumnInteger, Width: 96},
	}},
}

var draDriverLiteral = regexp.MustCompile(`device\.driver\s*==\s*["']([^"']+)["']`)

// isStableDRA reports whether discovery is offering one of the four
// resource.k8s.io/v1 kinds. Any other version, including v1beta1 and v1beta2,
// is the beta API Lens does not show.
func isStableDRA(gv schema.GroupVersion, resource metav1.APIResource) bool {
	if gv.Group != ResourceGroup || gv.Version != ResourceVersion {
		return false
	}
	for _, spec := range draResources {
		if resource.Name == spec.resource && resource.Kind == spec.kind {
			return true
		}
	}
	return false
}

func draSpec(apiKind string) (draKindSpec, int, bool) {
	for i, spec := range draKindSpecs {
		if spec.apiKind == apiKind {
			return spec, i, true
		}
	}
	return draKindSpec{}, 0, false
}

// draCatalogRank is the Lens order of a Device Resources kind.
func draCatalogRank(kind Kind) (int, bool) {
	if kind.Group != GroupDeviceResources {
		return 0, false
	}
	_, rank, ok := draSpec(kind.KindName)
	return rank, ok
}

// styleDRA turns a discovered resource.k8s.io/v1 kind into the Lens catalog
// entry. Kinds the catalog does not know stay out of the sidebar.
func styleDRA(kind *Kind) bool {
	if kind == nil || kind.Resource.Group != ResourceGroup || kind.Resource.Version != ResourceVersion {
		return false
	}
	spec, _, ok := draSpec(kind.KindName)
	if !ok {
		return false
	}
	kind.Name = spec.name
	kind.Group = GroupDeviceResources
	kind.Columns = append([]Column(nil), spec.columns...)
	var alloc *atomic.Pointer[sliceAllocIndex]
	if kind.KindName == "ResourceSlice" {
		alloc = &atomic.Pointer[sliceAllocIndex]{}
		kind.sliceAlloc = alloc
	}
	kind.Row = draRow(kind.Columns, alloc)
	kind.Detail = draDetail(kind.Resource, kind.Columns, alloc)
	return true
}

// sliceAllocIndex is which devices ResourceClaims currently hold, and any
// failing condition a driver reported for them. It is immutable once stored.
type sliceAllocIndex struct {
	byDevice map[string][]string
	health   map[string]string
}

func deviceKey(driver, pool, device string) string {
	return driver + "\x00" + pool + "\x00" + device
}

func (idx *sliceAllocIndex) claims(driver, pool, device string) []string {
	if idx == nil {
		return nil
	}
	return idx.byDevice[deviceKey(driver, pool, device)]
}

func (idx *sliceAllocIndex) deviceHealth(driver, pool, device string) string {
	if idx == nil {
		return ""
	}
	return idx.health[deviceKey(driver, pool, device)]
}

func (idx *sliceAllocIndex) count(object *unstructured.Unstructured) int {
	if idx == nil || object == nil {
		return 0
	}
	driver := nestedString(object, "spec", "driver")
	pool := nestedString(object, "spec", "pool", "name")
	n := 0
	for _, item := range nestedSlice(object, "spec", "devices") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := fields["name"].(string)
		if name == "" {
			continue
		}
		if len(idx.claims(driver, pool, name)) > 0 {
			n++
		}
	}
	return n
}

func indexClaims(claims []unstructured.Unstructured) *sliceAllocIndex {
	idx := &sliceAllocIndex{
		byDevice: map[string][]string{},
		health:   map[string]string{},
	}
	for i := range claims {
		object := &claims[i]
		ref := object.GetName()
		if ns := object.GetNamespace(); ns != "" {
			ref = ns + "/" + object.GetName()
		}
		for _, item := range nestedSlice(object, "status", "allocation", "devices", "results") {
			fields, ok := item.(map[string]any)
			if !ok {
				continue
			}
			driver, _ := fields["driver"].(string)
			pool, _ := fields["pool"].(string)
			device, _ := fields["device"].(string)
			if device == "" {
				continue
			}
			key := deviceKey(driver, pool, device)
			idx.byDevice[key] = appendUnique(idx.byDevice[key], ref)
		}
		for _, line := range deviceHealthLines(object) {
			if idx.health[line.key] != "" {
				idx.health[line.key] += "; " + line.text
				continue
			}
			idx.health[line.key] = line.text
		}
	}
	for key := range idx.byDevice {
		sort.Strings(idx.byDevice[key])
	}
	return idx
}

func appendUnique(list []string, item string) []string {
	if item == "" {
		return list
	}
	for _, have := range list {
		if have == item {
			return list
		}
	}
	return append(list, item)
}

func draRow(columns []Column, alloc *atomic.Pointer[sliceAllocIndex]) func(any) model.Row {
	keys := dynamicCellKeys(columns)
	schema := model.NewSchema(keys...)
	return func(obj any) model.Row {
		object, ok := obj.(*unstructured.Unstructured)
		if !ok {
			return model.Row{}
		}
		var idx *sliceAllocIndex
		if alloc != nil {
			idx = alloc.Load()
		}
		created := object.GetCreationTimestamp().Time
		status := ""
		cells := make([]string, 0, len(keys))
		cells = append(cells, ageOf(created))
		for _, column := range columns {
			value := draCell(object, column, idx)
			switch column.Key() {
			case model.KeyName, model.KeyNamespace, model.KeyAge:
			case model.KeyStatus:
				if status == "" {
					status = value
				}
			default:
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

func draDetail(resource schema.GroupVersionResource, columns []Column, alloc *atomic.Pointer[sliceAllocIndex]) func(any) model.Detail {
	return func(obj any) model.Detail {
		object, ok := obj.(*unstructured.Unstructured)
		if !ok {
			return model.Detail{}
		}
		var idx *sliceAllocIndex
		if alloc != nil {
			idx = alloc.Load()
		}
		fields := make([]model.Label, 0, len(columns)+6)
		fields = append(fields,
			model.Label{Name: "API version", Value: orNone(object.GetAPIVersion())},
			model.Label{Name: "Resource", Value: gvrName(resource)},
		)
		status := ""
		for _, column := range columns {
			value := draCell(object, column, idx)
			if column.Name == "Status" && value == "" {
				continue
			}
			fields = append(fields, model.Label{Name: column.Name, Value: orBlank(value)})
			if column.Key() == model.KeyStatus && status == "" {
				status = value
			}
		}
		switch object.GetKind() {
		case "ResourceClaim":
			fields = append(fields, model.Label{Name: "Reserved for", Value: reservedFor(object)})
			if health := claimHealth(object); health != "" {
				fields = append(fields, model.Label{Name: "Device health", Value: health})
			}
		case "DeviceClass":
			fields = append(fields,
				model.Label{Name: "Selectors", Value: draSelectorText(object)},
				model.Label{Name: "Config", Value: joinOrNone(classDrivers(object))},
				model.Label{Name: "Extended resource", Value: orNone(nestedString(object, "spec", "extendedResourceName"))},
			)
		}
		created := object.GetCreationTimestamp().Time
		detail := model.Detail{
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
		switch object.GetKind() {
		case "ResourceClaim":
			detail.DRADevices = claimDevices(object)
		case "ResourceSlice":
			detail.DRADevices = sliceDevices(object, idx)
		}
		return detail
	}
}

// orBlank prints <none> for an empty cell in the detail panel. The table
// leaves a healthy claim's Status blank, which is not the same as a missing
// value on the panel.
func orBlank(value string) string {
	if value == "" {
		return "<none>"
	}
	return value
}

func draCell(object *unstructured.Unstructured, column Column, idx *sliceAllocIndex) string {
	if object == nil {
		return ""
	}
	switch column.Name {
	case "Status":
		return claimHealth(object)
	case "State":
		return claimState(object)
	case "Device Classes":
		return joinOrNone(claimDeviceClasses(object))
	case "Driver":
		if object.GetKind() == "DeviceClass" {
			return joinOrNone(classDrivers(object))
		}
		return orNone(nestedString(object, "spec", "driver"))
	case "Pool":
		return orNone(nestedString(object, "spec", "pool", "name"))
	case "Node":
		return sliceNode(object)
	case "Devices":
		return countAt(object, "spec", "devices")
	case "Allocated":
		if idx == nil {
			return "0"
		}
		return fmt.Sprint(idx.count(object))
	default:
		return ""
	}
}

// claimState is the Lens State column: Pending until the scheduler allocates,
// then Allocated, and Allocated (reserved: N) while pods hold a reservation.
func claimState(object *unstructured.Unstructured) string {
	if _, found, _ := unstructured.NestedMap(object.Object, "status", "allocation"); !found {
		return "Pending"
	}
	n := len(nestedSlice(object, "status", "reservedFor"))
	if n == 0 {
		return "Allocated"
	}
	return fmt.Sprintf("Allocated (reserved: %d)", n)
}

type healthLine struct {
	key  string
	text string
}

func deviceHealthLines(object *unstructured.Unstructured) []healthLine {
	var lines []healthLine
	for _, item := range nestedSlice(object, "status", "devices") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		device, _ := fields["device"].(string)
		driver, _ := fields["driver"].(string)
		pool, _ := fields["pool"].(string)
		conds, _ := fields["conditions"].([]any)
		for _, cond := range conds {
			cf, ok := cond.(map[string]any)
			if !ok {
				continue
			}
			status, _ := cf["status"].(string)
			if status == "" || strings.EqualFold(status, "True") {
				continue
			}
			typ, _ := cf["type"].(string)
			if typ == "" {
				typ = "Ready"
			}
			text := fmt.Sprintf("Device %s (%s) reports %s=%s", orUnknown(device), orUnknown(driver), typ, status)
			if msg, _ := cf["message"].(string); msg != "" {
				text += ": " + msg
			}
			lines = append(lines, healthLine{key: deviceKey(driver, pool, device), text: text})
		}
	}
	return lines
}

func claimHealth(object *unstructured.Unstructured) string {
	lines := deviceHealthLines(object)
	if len(lines) == 0 {
		return ""
	}
	parts := make([]string, len(lines))
	for i, line := range lines {
		parts[i] = line.text
	}
	return strings.Join(parts, "; ")
}

func orUnknown(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

func claimDeviceClasses(object *unstructured.Unstructured) []string {
	path := []string{"spec", "devices", "requests"}
	if object.GetKind() == "ResourceClaimTemplate" {
		path = []string{"spec", "spec", "devices", "requests"}
	}
	var names []string
	for _, item := range nestedSlice(object, path...) {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if exactly, ok := fields["exactly"].(map[string]any); ok {
			if name, _ := exactly["deviceClassName"].(string); name != "" {
				names = append(names, name)
			}
		}
		subs, _ := fields["firstAvailable"].([]any)
		for _, sub := range subs {
			sf, ok := sub.(map[string]any)
			if !ok {
				continue
			}
			if name, _ := sf["deviceClassName"].(string); name != "" {
				names = append(names, name)
			}
		}
	}
	return compact(names)
}

func classDrivers(object *unstructured.Unstructured) []string {
	var drivers []string
	for _, item := range nestedSlice(object, "spec", "config") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		opaque, _ := fields["opaque"].(map[string]any)
		if opaque == nil {
			continue
		}
		if driver, _ := opaque["driver"].(string); driver != "" {
			drivers = append(drivers, driver)
		}
	}
	for _, item := range nestedSlice(object, "spec", "selectors") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		cel, _ := fields["cel"].(map[string]any)
		if cel == nil {
			continue
		}
		expr, _ := cel["expression"].(string)
		for _, match := range draDriverLiteral.FindAllStringSubmatch(expr, -1) {
			if len(match) > 1 {
				drivers = append(drivers, match[1])
			}
		}
	}
	return compact(drivers)
}

func draSelectorText(object *unstructured.Unstructured) string {
	var exprs []string
	for _, item := range nestedSlice(object, "spec", "selectors") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		cel, _ := fields["cel"].(map[string]any)
		if cel == nil {
			continue
		}
		if expr, _ := cel["expression"].(string); expr != "" {
			exprs = append(exprs, expr)
		}
	}
	return joinOrNone(exprs)
}

func sliceNode(object *unstructured.Unstructured) string {
	if name := nestedString(object, "spec", "nodeName"); name != "" {
		return name
	}
	if nestedBool(object, "spec", "allNodes") {
		return "All nodes"
	}
	if nestedBool(object, "spec", "perDeviceNodeSelection") {
		return "Per device"
	}
	if sel := nestedMap(object, "spec", "nodeSelector"); len(sel) > 0 {
		return "Selector"
	}
	return "<none>"
}

func nestedBool(object *unstructured.Unstructured, fields ...string) bool {
	value, ok, err := unstructured.NestedBool(object.Object, fields...)
	return err == nil && ok && value
}

func reservedFor(object *unstructured.Unstructured) string {
	var names []string
	for _, item := range nestedSlice(object, "status", "reservedFor") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := fields["name"].(string)
		if name == "" {
			continue
		}
		resource, _ := fields["resource"].(string)
		if resource != "" && resource != "pods" {
			name = resource + "/" + name
		}
		names = append(names, name)
	}
	return joinOrNone(names)
}

func claimDevices(object *unstructured.Unstructured) []model.DRADevice {
	health := map[string]string{}
	for _, line := range deviceHealthLines(object) {
		if health[line.key] != "" {
			health[line.key] += "; " + line.text
			continue
		}
		health[line.key] = line.text
	}
	var devices []model.DRADevice
	seen := map[string]bool{}
	for _, item := range nestedSlice(object, "status", "allocation", "devices", "results") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		device, _ := fields["device"].(string)
		driver, _ := fields["driver"].(string)
		pool, _ := fields["pool"].(string)
		if device == "" {
			continue
		}
		key := deviceKey(driver, pool, device)
		if seen[key] {
			continue
		}
		seen[key] = true
		devices = append(devices, model.DRADevice{
			Name: device, Driver: driver, Pool: pool,
			Health: health[key],
		})
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })
	return devices
}

func sliceDevices(object *unstructured.Unstructured, idx *sliceAllocIndex) []model.DRADevice {
	driver := nestedString(object, "spec", "driver")
	pool := nestedString(object, "spec", "pool", "name")
	var devices []model.DRADevice
	for _, item := range nestedSlice(object, "spec", "devices") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := fields["name"].(string)
		if name == "" {
			continue
		}
		dev := model.DRADevice{
			Name:       name,
			Driver:     driver,
			Pool:       pool,
			Attributes: formatAttributes(fields["attributes"]),
			Capacity:   formatCapacity(fields["capacity"]),
			Taints:     formatTaints(fields["taints"]),
		}
		if refs := idx.claims(driver, pool, name); len(refs) > 0 {
			dev.Claim = strings.Join(refs, ", ")
			if len(refs) == 1 {
				if ns, claim, ok := strings.Cut(refs[0], "/"); ok {
					dev.ClaimNS, dev.Claim = ns, claim
				}
			}
		}
		if health := idx.deviceHealth(driver, pool, name); health != "" {
			dev.Health = health
		}
		devices = append(devices, dev)
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })
	return devices
}

func formatAttributes(value any) string {
	fields, ok := value.(map[string]any)
	if !ok || len(fields) == 0 {
		return ""
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		text := attributeText(fields[key])
		if text == "" {
			continue
		}
		parts = append(parts, key+"="+text)
	}
	return strings.Join(parts, ", ")
}

func attributeText(value any) string {
	fields, ok := value.(map[string]any)
	if !ok {
		return strings.TrimSpace(fmt.Sprint(value))
	}
	for _, key := range []string{"string", "version", "int", "bool"} {
		if v, ok := fields[key]; ok && v != nil {
			return fmt.Sprint(v)
		}
	}
	return ""
}

func formatCapacity(value any) string {
	fields, ok := value.(map[string]any)
	if !ok || len(fields) == 0 {
		return ""
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		entry, _ := fields[key].(map[string]any)
		if entry == nil {
			continue
		}
		if v, _ := entry["value"].(string); v != "" {
			parts = append(parts, key+"="+v)
		}
	}
	return strings.Join(parts, ", ")
}

func formatTaints(value any) string {
	list, ok := value.([]any)
	if !ok || len(list) == 0 {
		return ""
	}
	var parts []string
	for _, item := range list {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		key, _ := fields["key"].(string)
		if key == "" {
			continue
		}
		effect, _ := fields["effect"].(string)
		taint := key
		if v, _ := fields["value"].(string); v != "" {
			taint += "=" + v
		}
		if effect != "" {
			taint += ":" + effect
		}
		parts = append(parts, taint)
	}
	return strings.Join(parts, ", ")
}

// ── Pods and nodes ───────────────────────────────────────────────────────

// podResourceClaims reads the claims a pod references. State stays empty: it
// lives on the ResourceClaim, which the window fills in after this.
func podResourceClaims(pod *corev1.Pod) []model.PodClaim {
	if pod == nil || len(pod.Spec.ResourceClaims) == 0 {
		return nil
	}
	generated := map[string]string{}
	for _, status := range pod.Status.ResourceClaimStatuses {
		if status.ResourceClaimName != nil && *status.ResourceClaimName != "" {
			generated[status.Name] = *status.ResourceClaimName
		}
	}
	out := make([]model.PodClaim, 0, len(pod.Spec.ResourceClaims))
	for _, claim := range pod.Spec.ResourceClaims {
		item := model.PodClaim{
			Name:       claim.Name,
			Containers: strings.Join(containersUsingClaim(pod, claim.Name), ", "),
		}
		switch {
		case claim.ResourceClaimName != nil && *claim.ResourceClaimName != "":
			item.Source = "claim"
			item.Ref = *claim.ResourceClaimName
			item.Claim = item.Ref
		case claim.ResourceClaimTemplateName != nil && *claim.ResourceClaimTemplateName != "":
			item.Source = "template"
			item.Ref = *claim.ResourceClaimTemplateName
			item.Claim = generated[claim.Name]
		}
		out = append(out, item)
	}
	return out
}

func containersUsingClaim(pod *corev1.Pod, name string) []string {
	if name == "" {
		return nil
	}
	var names []string
	take := func(container string, claims []corev1.ResourceClaim) {
		for _, claim := range claims {
			if claim.Name == name {
				names = append(names, container)
				return
			}
		}
	}
	for _, container := range pod.Spec.InitContainers {
		take(container.Name, container.Resources.Claims)
	}
	for _, container := range pod.Spec.Containers {
		take(container.Name, container.Resources.Claims)
	}
	for _, container := range pod.Spec.EphemeralContainers {
		take(container.Name, container.Resources.Claims)
	}
	return names
}

// DevicesForNode lists the devices ResourceSlices publish for one node.
// A pool keeps only its newest generation. labels are the node's own; the
// hostname label is filled from the node name when the node does not carry it.
func DevicesForNode(node string, labels map[string]string, slices, claims []unstructured.Unstructured) []model.DRADevice {
	if node == "" {
		return nil
	}
	labels = labelsWithHostname(node, labels)
	idx := indexClaims(claims)
	kept := currentSlices(slices)
	var devices []model.DRADevice
	for i := range kept {
		object := &kept[i]
		whole, perDevice := sliceTargetsNode(object, node, labels)
		if !whole && !perDevice {
			continue
		}
		for _, dev := range sliceDevices(object, idx) {
			if perDevice && !deviceTargetsNode(deviceFields(object, dev.Name), node, labels) {
				continue
			}
			devices = append(devices, dev)
		}
	}
	sort.Slice(devices, func(i, j int) bool {
		if devices[i].Driver != devices[j].Driver {
			return devices[i].Driver < devices[j].Driver
		}
		if devices[i].Pool != devices[j].Pool {
			return devices[i].Pool < devices[j].Pool
		}
		return devices[i].Name < devices[j].Name
	})
	return devices
}

func labelsWithHostname(node string, labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels)+1)
	for key, value := range labels {
		out[key] = value
	}
	if node != "" && out[corev1.LabelHostname] == "" {
		out[corev1.LabelHostname] = node
	}
	return out
}

func currentSlices(items []unstructured.Unstructured) []unstructured.Unstructured {
	type key struct{ driver, pool string }
	maxGen := map[key]int{}
	keys := make([]key, len(items))
	gens := make([]int, len(items))
	for i := range items {
		object := &items[i]
		k := key{nestedString(object, "spec", "driver"), nestedString(object, "spec", "pool", "name")}
		g, _ := asInt(nestedField(object, "spec", "pool", "generation"))
		keys[i], gens[i] = k, g
		if g > maxGen[k] {
			maxGen[k] = g
		}
	}
	out := make([]unstructured.Unstructured, 0, len(items))
	for i := range items {
		if gens[i] == maxGen[keys[i]] {
			out = append(out, items[i])
		}
	}
	return out
}

func nestedField(object *unstructured.Unstructured, fields ...string) any {
	value, found, err := unstructured.NestedFieldCopy(object.Object, fields...)
	if err != nil || !found {
		return nil
	}
	return value
}

func sliceTargetsNode(object *unstructured.Unstructured, node string, labels map[string]string) (whole, perDevice bool) {
	if nestedString(object, "spec", "nodeName") == node {
		return true, false
	}
	if nestedBool(object, "spec", "allNodes") {
		return true, false
	}
	if sel := nestedMap(object, "spec", "nodeSelector"); len(sel) > 0 && nodeSelectorMatches(sel, labels) {
		return true, false
	}
	if nestedBool(object, "spec", "perDeviceNodeSelection") {
		return false, true
	}
	return false, false
}

func deviceFields(object *unstructured.Unstructured, name string) map[string]any {
	for _, item := range nestedSlice(object, "spec", "devices") {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if got, _ := fields["name"].(string); got == name {
			return fields
		}
	}
	return nil
}

func deviceTargetsNode(fields map[string]any, node string, labels map[string]string) bool {
	if fields == nil {
		return false
	}
	if name, _ := fields["nodeName"].(string); name == node {
		return true
	}
	if all, _ := fields["allNodes"].(bool); all {
		return true
	}
	if sel, ok := fields["nodeSelector"].(map[string]any); ok && nodeSelectorMatches(sel, labels) {
		return true
	}
	return false
}

func nodeSelectorMatches(selector map[string]any, labels map[string]string) bool {
	terms, _, _ := unstructured.NestedSlice(selector, "nodeSelectorTerms")
	if len(terms) == 0 {
		return false
	}
	for _, term := range terms {
		fields, ok := term.(map[string]any)
		if !ok {
			continue
		}
		if termMatches(fields, labels) {
			return true
		}
	}
	return false
}

func termMatches(term map[string]any, labels map[string]string) bool {
	if match, found, _ := unstructured.NestedStringMap(term, "matchLabels"); found {
		for key, value := range match {
			if labels[key] != value {
				return false
			}
		}
	}
	exprs, _, _ := unstructured.NestedSlice(term, "matchExpressions")
	for _, expr := range exprs {
		fields, ok := expr.(map[string]any)
		if !ok || !exprMatches(fields, labels) {
			return false
		}
	}
	return true
}

func exprMatches(fields map[string]any, labels map[string]string) bool {
	key, _ := fields["key"].(string)
	op, _ := fields["operator"].(string)
	got, exists := labels[key]
	var values []string
	if raw, ok := fields["values"].([]any); ok {
		for _, value := range raw {
			if text, ok := value.(string); ok {
				values = append(values, text)
			}
		}
	}
	switch op {
	case "In":
		return exists && stringIn(values, got)
	case "NotIn":
		return !exists || !stringIn(values, got)
	case "Exists":
		return exists
	case "DoesNotExist":
		return !exists
	default:
		return false
	}
}

func stringIn(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// ── Connection listings ──────────────────────────────────────────────────
//
// These read the dynamic client and the kind table. Discover has finished
// before a window calls them, including from a background goroutine. They do
// not touch watches. RebuildSliceRows is the main thread's follow-up.

func (c *Connection) gvrFor(kindName string) (schema.GroupVersionResource, bool) {
	if c == nil {
		return schema.GroupVersionResource{}, false
	}
	for _, kind := range c.kinds {
		if kind.KindName == kindName && kind.Resource.Group == ResourceGroup && kind.Resource.Version == ResourceVersion {
			return kind.Resource, true
		}
	}
	return schema.GroupVersionResource{}, false
}

func (c *Connection) listUnstructured(ctx context.Context, gvr schema.GroupVersionResource, namespace string) ([]unstructured.Unstructured, error) {
	if c == nil || c.dyn == nil || gvr.Resource == "" {
		return nil, nil
	}
	var resource dynamic.ResourceInterface = c.dyn.Resource(gvr)
	if namespace != "" {
		resource = c.dyn.Resource(gvr).Namespace(namespace)
	}
	list, err := resource.List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	if list == nil {
		return nil, nil
	}
	return list.Items, nil
}

// LoadSliceAllocations reads ResourceClaims and stores which devices they
// hold, so Resource Slice rows can show Allocated. The caller rebuilds those
// rows on the main thread.
func (c *Connection) LoadSliceAllocations(ctx context.Context) error {
	gvr, ok := c.gvrFor("ResourceClaim")
	if !ok {
		return nil
	}
	items, err := c.listUnstructured(ctx, gvr, "")
	if err != nil {
		return fmt.Errorf("list ResourceClaims: %w", err)
	}
	c.storeSliceAlloc(indexClaims(items))
	return nil
}

func (c *Connection) storeSliceAlloc(idx *sliceAllocIndex) {
	if c == nil || idx == nil {
		return
	}
	for i := range c.kinds {
		if c.kinds[i].sliceAlloc != nil {
			c.kinds[i].sliceAlloc.Store(idx)
		}
	}
}

// RebuildSliceRows asks the Resource Slice watch to build its rows again.
// It runs on the main thread: the allocation index was stored already.
func (c *Connection) RebuildSliceRows() {
	if c == nil {
		return
	}
	for _, watch := range c.watches {
		if watch == nil || watch.src == nil || watch.kind.KindName != "ResourceSlice" {
			continue
		}
		watch.src.touch()
		c.signal(watch)
	}
}

// ResourceClaimStates reads the Lens state of the named claims in one namespace.
func (c *Connection) ResourceClaimStates(ctx context.Context, namespace string, names []string) (map[string]string, error) {
	gvr, ok := c.gvrFor("ResourceClaim")
	if !ok || namespace == "" || len(names) == 0 {
		return nil, nil
	}
	items, err := c.listUnstructured(ctx, gvr, namespace)
	if err != nil {
		return nil, fmt.Errorf("list ResourceClaims in %s: %w", namespace, err)
	}
	want := map[string]bool{}
	for _, name := range names {
		if name != "" {
			want[name] = true
		}
	}
	states := map[string]string{}
	for i := range items {
		name := items[i].GetName()
		if !want[name] {
			continue
		}
		states[name] = claimState(&items[i])
	}
	return states, nil
}

// NodeDevices lists devices published for one node. A failure to list claims
// still returns the devices; the error says the holders could not be read.
func (c *Connection) NodeDevices(ctx context.Context, node string, labels map[string]string) ([]model.DRADevice, error) {
	gvr, ok := c.gvrFor("ResourceSlice")
	if !ok || node == "" {
		return nil, nil
	}
	slices, err := c.listUnstructured(ctx, gvr, "")
	if err != nil {
		return nil, fmt.Errorf("list ResourceSlices: %w", err)
	}
	var claims []unstructured.Unstructured
	var claimErr error
	if claimGVR, ok := c.gvrFor("ResourceClaim"); ok {
		claims, claimErr = c.listUnstructured(ctx, claimGVR, "")
		if claimErr != nil {
			claims = nil
			claimErr = fmt.Errorf("list ResourceClaims: %w", claimErr)
		}
	}
	return DevicesForNode(node, labels, slices, claims), claimErr
}
