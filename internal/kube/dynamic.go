package kube

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"

	"github.com/xushc/kubelens/internal/model"
)

// discoverTimeout bounds the discovery a cluster answers: a slow API server
// must not leave the catalog half-filled forever.
const discoverTimeout = 10 * time.Second

// CRDResource is where a cluster keeps the definitions of its own kinds.
var CRDResource = schema.GroupVersionResource{
	Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions",
}

// Column is one column of a kind the cluster defines: an
// additionalPrinterColumns entry of a CRD, which says where its value lives and
// how kubectl lines it up.
type Column struct {
	// Name is the heading kubectl prints.
	Name string
	// Type is string, integer, number, boolean or date: numbers line up to
	// the right and date values read as times.
	Type string
	// JSONPath is where the value lives in the object.
	JSONPath string
	// Priority above zero marks a column kubectl shows only in -o wide.
	Priority int32
	// Description is the column's own documentation.
	Description string
	// RowKey is the cell key when the heading would otherwise be read as the
	// status pill. Empty keeps Key's default, so a column named State still
	// becomes that pill. DRA uses it: the table has both a State pill and a
	// separate Status warning.
	RowKey string
	// Width is the table width in DIPs. Zero estimates one from the type.
	Width float32
}

// The column types a printer column may declare.
const (
	ColumnString  = "string"
	ColumnInteger = "integer"
	ColumnNumber  = "number"
	ColumnBoolean = "boolean"
	ColumnDate    = "date"
)

// Key is the row key of the column: the name column reads the row's own name,
// the age column its creation, a column named like a status takes the status
// pill, and everything else is its own key.
func (c Column) Key() string {
	if c.RowKey != "" {
		return c.RowKey
	}
	switch strings.ToLower(strings.TrimSpace(c.Name)) {
	case "name":
		return model.KeyName
	case "age":
		return model.KeyAge
	case "status", "phase", "state":
		return model.KeyStatus
	}
	return "col:" + strings.ToLower(strings.TrimSpace(c.Name))
}

// resourceLister lists the resources a cluster serves. discovery's own client
// implements it, and so does the fake a test hands in.
type resourceLister interface {
	ServerPreferredResources() ([]*metav1.APIResourceList, error)
}

// Discover lists the resource kinds the cluster serves that Kubelens has no
// typed kind for, CRDs above all: one installed tomorrow is browsable without a
// new build. Each carries the columns its definition declares, and falls back
// to name and age when it declares none (DESIGN §7.5).
func Discover(ctx context.Context, disco resourceLister, dyn dynamic.Interface) ([]Kind, error) {
	lists, err := disco.ServerPreferredResources()
	if err != nil && !discovery.IsGroupDiscoveryFailedError(err) {
		return nil, fmt.Errorf("list the resources of this cluster: %w", err)
	}
	declared := crdIndexOf(ctx, dyn)
	builtin := map[string]bool{}
	taken := map[string]bool{}
	for _, kind := range Kinds() {
		taken[kind.Name] = true
		builtin[kind.Resource.Group+"|"+kind.Resource.Resource] = true
	}
	found := make([]Kind, 0, 32)
	for _, list := range lists {
		gv, err := schema.ParseGroupVersion(list.GroupVersion)
		if err != nil {
			continue
		}
		for _, resource := range list.APIResources {
			if !browsable(resource) || builtin[gv.Group+"|"+resource.Name] {
				continue
			}
			key := gv.Group + "|" + gv.Version + "|" + resource.Name
			// CRDs, plus stable DRA. resource.k8s.io/v1 is a built-in group,
			// not a CRD. Beta revisions of that group are not the API Lens reads.
			dra := isStableDRA(gv, resource)
			if !declared.resources[key] && !dra {
				continue
			}
			kind := dynamicKind(gv, resource, declared.columns[key])
			switch {
			case dra:
				if !styleDRA(&kind) || !draListable(ctx, dyn, kind.Resource) {
					continue
				}
				kind.Name = uniqueKindName(kind.Name, kind.Group, taken)
			case styleGatewayAPI(&kind):
				// Lens names this group itself. A same-spelled kind from another
				// API group (gateway.solo.io's Gateway) keeps a qualified name
				// so the standard kind can keep "Gateways".
				kind.Name = preferKindName(kind.Name, found, taken)
			default:
				kind.Name = uniqueKindName(kind.Name, kind.Group, taken)
			}
			taken[kind.Name] = true
			found = append(found, kind)
		}
	}
	// Sidebar order: one heading per API group, the kinds under it by name.
	// Gateway API keeps the Lens navigator order instead of sorting by name.
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].Group != found[j].Group {
			return found[i].Group < found[j].Group
		}
		if ri, ok := discoveredRank(found[i]); ok {
			if rj, ok := discoveredRank(found[j]); ok && ri != rj {
				return ri < rj
			}
		}
		return found[i].Name < found[j].Name
	})
	return found, nil
}

// discoveredRank is the Lens order of a kind that has one: Gateway API and
// Device Resources keep that order instead of sorting by name.
func discoveredRank(kind Kind) (int, bool) {
	if rank, ok := gatewayCatalogRank(kind); ok {
		return rank, true
	}
	return draCatalogRank(kind)
}

// draListable reports whether this client may list one DRA resource. Discovery
// advertises the verbs the kind supports, not the caller's RBAC. A forbidden
// list hides that kind; any other error leaves it in the catalog and the table
// says why the list failed.
func draListable(ctx context.Context, dyn dynamic.Interface, gvr schema.GroupVersionResource) bool {
	if dyn == nil || gvr.Resource == "" {
		return true
	}
	_, err := dyn.Resource(gvr).List(ctx, metav1.ListOptions{Limit: 1})
	if err == nil || (!apierrors.IsForbidden(err) && !apierrors.IsUnauthorized(err)) {
		return true
	}
	return false
}

// crdIndex is what a cluster's CustomResourceDefinitions say: which resources
// they back, and the columns each declares. A resource they back but declare no
// columns for browses with a name and an age, as kubectl shows it.
type crdIndex struct {
	resources map[string]bool
	columns   map[string][]Column
}

// crdIndexOf reads every CRD's group, served versions and printer columns. A
// cluster that will not show its CRDs still browses the kinds Kubelens ships.
func crdIndexOf(ctx context.Context, dyn dynamic.Interface) crdIndex {
	index := crdIndex{resources: map[string]bool{}, columns: map[string][]Column{}}
	if dyn == nil {
		return index
	}
	list, err := dyn.Resource(CRDResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return index
	}
	for _, item := range list.Items {
		spec, ok, err := unstructured.NestedMap(item.Object, "spec")
		if err != nil || !ok {
			continue
		}
		group, _ := spec["group"].(string)
		plural, _, _ := unstructured.NestedString(spec, "names", "plural")
		versions, _, _ := unstructured.NestedSlice(spec, "versions")
		for _, entry := range versions {
			version, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			name, _ := version["name"].(string)
			if served, ok := version["served"].(bool); ok && !served {
				continue
			}
			key := group + "|" + name + "|" + plural
			index.resources[key] = true
			if columns := printerColumns(version["additionalPrinterColumns"]); len(columns) > 0 {
				index.columns[key] = columns
			}
		}
	}
	return index
}

// printerColumns reads one version's additionalPrinterColumns.
func printerColumns(list any) []Column {
	entries, ok := list.([]any)
	if !ok {
		return nil
	}
	columns := make([]Column, 0, len(entries))
	for _, entry := range entries {
		fields, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		name, _ := fields["name"].(string)
		if name == "" {
			continue
		}
		column := Column{Name: name}
		column.Type, _ = fields["type"].(string)
		column.JSONPath, _ = fields["jsonPath"].(string)
		column.Description, _ = fields["description"].(string)
		if priority, ok := fields["priority"].(int64); ok {
			column.Priority = int32(priority)
		}
		columns = append(columns, column)
	}
	return columns
}

// dynamicKind describes one resource the cluster serves.
func dynamicKind(gv schema.GroupVersion, resource metav1.APIResource, declared []Column) Kind {
	columns := dynamicColumns(declared)
	gvr := gv.WithResource(resource.Name)
	return Kind{
		Name:          pluralOf(resource.Name, resource.Kind),
		KindName:      resource.Kind,
		Group:         groupHeading(gv.Group),
		ClusterScoped: !resource.Namespaced,
		Dynamic:       true,
		Object:        &unstructured.Unstructured{},
		Resource:      gvr,
		Columns:       columns,
		Row:           dynamicRow(columns),
		Detail:        dynamicDetail(gvr, columns),
	}
}

// dynamicColumns is the table of a cluster-defined kind: its name, then what
// the cluster declares, without the name and age columns it repeats.
func dynamicColumns(declared []Column) []Column {
	columns := make([]Column, 0, len(declared)+1)
	columns = append(columns, Column{
		Name: "Name", Type: ColumnString, JSONPath: ".metadata.name",
		Description: "The object's name",
	})
	seen := map[string]bool{model.KeyName: true, model.KeyAge: true}
	for _, column := range declared {
		key := column.Key()
		if seen[key] {
			continue
		}
		seen[key] = true
		columns = append(columns, column)
	}
	return columns
}

// browsable reports whether a resource is one a table can show: it lists,
// it watches, and it is not a subresource.
func browsable(resource metav1.APIResource) bool {
	if resource.Name == "" || strings.Contains(resource.Name, "/") {
		return false
	}
	if skipResource(resource.Name) {
		return false
	}
	return hasVerb(resource.Verbs, "list") && hasVerb(resource.Verbs, "watch")
}

// skipResource leaves out what the window shows another way or must not show
// this way.
func skipResource(name string) bool {
	switch name {
	case "secrets":
		// A generic table and YAML panel would pour a secret's values onto
		// the screen; secrets get a view that hides them until asked.
		return true
	case "events":
		// The typed Events kind already shows them, with a better row.
		return false
	}
	return false
}

// hasVerb reports whether a resource answers a verb.
func hasVerb(verbs []string, want string) bool {
	for _, verb := range verbs {
		if verb == want {
			return true
		}
	}
	return false
}

// groupHeading is the sidebar heading of an API group: the core group has no
// name, and needs one.
func groupHeading(group string) string {
	if group == "" {
		return "Core"
	}
	return group
}

// pluralOf is the sidebar name of a kind: its Kind, plural, as kubectl's
// headings do ("Gateway" -> "Gateways").
func pluralOf(resource, kind string) string {
	if kind == "" {
		return upperFirst(resource)
	}
	lower := strings.ToLower(kind)
	if strings.HasSuffix(lower, "s") || strings.HasSuffix(lower, "x") ||
		strings.HasSuffix(lower, "ch") || strings.HasSuffix(lower, "sh") {
		return kind + "es"
	}
	if strings.HasSuffix(lower, "y") && len(lower) > 1 && !strings.ContainsRune("aeiou", rune(lower[len(lower)-2])) {
		return kind[:len(kind)-1] + "ies"
	}
	return kind + "s"
}

// upperFirst capitalises a resource name for a sidebar entry.
func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// uniqueKindName keeps two API groups that spell a kind the same apart in the
// catalog, which names a kind by itself.
func uniqueKindName(name, group string, taken map[string]bool) string {
	if !taken[name] {
		return name
	}
	unique := name + " (" + group + ")"
	for i := 2; taken[unique]; i++ {
		unique = fmt.Sprintf("%s (%s) #%d", name, group, i)
	}
	return unique
}

// ── Rows ─────────────────────────────────────────────────────────────────

// dynamicRow reads a table row of a cluster-defined kind: the values its
// printer columns point at, and the parts every row shares.
func dynamicRow(columns []Column) func(any) model.Row {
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
			key := column.Key()
			value := cellOf(object, column)
			switch key {
			case model.KeyName, model.KeyNamespace, model.KeyAge:
				// The row's own fields answer these.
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

// dynamicCellKeys is the cell layout of a cluster-defined kind: its age, then
// the columns of its definition, minus the ones every row answers itself.
func dynamicCellKeys(columns []Column) []string {
	keys := make([]string, 0, len(columns)+1)
	keys = append(keys, model.KeyAge)
	for _, column := range columns {
		switch key := column.Key(); key {
		case model.KeyName, model.KeyNamespace, model.KeyAge, model.KeyStatus:
			continue
		default:
			keys = append(keys, key)
		}
	}
	return keys
}

// dynamicDetail reads the panel of a cluster-defined kind: what its columns say
// about the object, and the object as YAML.
func dynamicDetail(resource schema.GroupVersionResource, columns []Column) func(any) model.Detail {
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
			key := column.Key()
			if key == model.KeyName || key == model.KeyAge {
				continue
			}
			value := cellOf(object, column)
			fields = append(fields, model.Label{Name: column.Name, Value: value})
			if key == model.KeyStatus && status == "" {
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

// gvrName writes a resource the way kubectl names it: pods, or
// gateways.gateway.solo.io.
func gvrName(resource schema.GroupVersionResource) string {
	if resource.Group == "" {
		return resource.Resource
	}
	return resource.Resource + "." + resource.Group
}

// cellOf reads one cell of a cluster-defined kind: the value its JSON path
// points at, or <none> where kubectl would print that.
func cellOf(object *unstructured.Unstructured, column Column) string {
	switch column.Key() {
	case model.KeyName:
		return object.GetName()
	case model.KeyAge:
		return ageOf(object.GetCreationTimestamp().Time)
	}
	value, ok := lookupPath(object.Object, column.JSONPath)
	if !ok || value == nil {
		return "<none>"
	}
	switch value := value.(type) {
	case string:
		if value == "" {
			return "<none>"
		}
		return value
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	}
	return fmt.Sprint(value)
}

// ── The JSON path a printer column declares ──────────────────────────────
//
// A printer column carries a simple JSON path: dotted fields, list indexes, and
// one equality filter for a condition such as
// .status.conditions[?(@.type=="Ready")].status. That is all kubectl reads of
// one, so it is all this reads.

// lookupPath reads path out of an unstructured object.
func lookupPath(object map[string]any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")
	if path == "" {
		return nil, false
	}
	var value any = object
	for _, segment := range splitPath(path) {
		name, steps := splitSteps(segment)
		fields, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = fields[name]
		if !ok {
			return nil, false
		}
		for _, step := range steps {
			if value, ok = applyStep(value, step); !ok {
				return nil, false
			}
		}
	}
	return value, true
}

// splitPath splits a JSON path on its dots, leaving brackets alone.
func splitPath(path string) []string {
	segments := make([]string, 0, 4)
	var segment strings.Builder
	depth := 0
	for _, r := range path {
		switch r {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case '.':
			if depth == 0 {
				segments = append(segments, segment.String())
				segment.Reset()
				continue
			}
		}
		segment.WriteRune(r)
	}
	if segment.Len() > 0 {
		segments = append(segments, segment.String())
	}
	return segments
}

// splitSteps reads one segment as a field name and the brackets after it.
func splitSteps(segment string) (string, []string) {
	open := strings.IndexByte(segment, '[')
	if open < 0 {
		return segment, nil
	}
	name := segment[:open]
	rest := segment[open:]
	var steps []string
	for len(rest) > 0 && rest[0] == '[' {
		end := matchingBracket(rest)
		if end < 0 {
			break
		}
		steps = append(steps, rest[1:end])
		rest = rest[end+1:]
	}
	return name, steps
}

// matchingBracket finds the bracket that closes the one rest starts with.
func matchingBracket(rest string) int {
	depth := 0
	for i, r := range rest {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// applyStep walks one bracket: an index into a list, or a filter that picks the
// first entry whose field has the value asked for.
func applyStep(value any, step string) (any, bool) {
	if strings.HasPrefix(step, "?") {
		field, want, ok := parseFilter(step)
		if !ok {
			return nil, false
		}
		list, ok := value.([]any)
		if !ok {
			return nil, false
		}
		for _, entry := range list {
			fields, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			got, ok := lookupPath(fields, field)
			if ok && fmt.Sprint(got) == want {
				return entry, true
			}
		}
		return nil, false
	}
	index, err := strconv.Atoi(strings.TrimSpace(step))
	if err != nil {
		return nil, false
	}
	list, ok := value.([]any)
	if !ok || index < 0 || index >= len(list) {
		return nil, false
	}
	return list[index], true
}

// parseFilter reads ?(@.field=="value") as its field and value.
func parseFilter(step string) (string, string, bool) {
	open := strings.IndexByte(step, '(')
	end := strings.LastIndexByte(step, ')')
	if open < 0 || end <= open {
		return "", "", false
	}
	left, right, ok := strings.Cut(step[open+1:end], "==")
	if !ok {
		return "", "", false
	}
	field := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(left), "@"))
	want := strings.Trim(strings.TrimSpace(right), `"'`)
	return field, want, true
}

// ── Watch ────────────────────────────────────────────────────────────────

// listerWatcher builds the watch of a kind: the typed client's for the kinds
// Kubelens ships, the dynamic client's for the ones the cluster defines.
func (k Kind) listerWatcher(ctx context.Context, client kubernetes.Interface, dyn dynamic.Interface, namespace string) cache.ListerWatcher {
	if !k.Dynamic {
		return k.Watch(ctx, client, namespace)
	}
	var resource dynamic.ResourceInterface = dyn.Resource(k.Resource)
	if namespace != "" {
		resource = dyn.Resource(k.Resource).Namespace(namespace)
	}
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return resource.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return resource.Watch(ctx, o) },
	)
}
