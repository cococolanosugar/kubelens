package kube

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
)

// A change that arrives while an object is being edited is reconciled the way
// a three-way merge reconciles one: the base the edit began from, ours, and
// what the cluster holds now. A field only one side changed is that side's; a
// field both changed the same way is shared; a field both changed differently
// is a conflict, named by its path, and left to the person before anything is
// written.
//
// A kind the cluster ships carries a schema that says which of its lists merge
// per element and by which key (containers by name, ports by containerPort), so
// changing one container keeps another tool's change to the same list. A kind
// the cluster defines has no schema here: only maps merge per key, and a list
// both sides changed is one conflict named by the field.

// MergeStep is one step of the path a conflict sits at, which is how resolving
// it writes to that field again.
type MergeStep struct {
	// Field is the map key the step enters.
	Field string
	// MergeKey and Key select one item of the list Field holds: the item whose
	// MergeKey is Key. Both empty for a plain field.
	MergeKey string
	Key      string
}

// MergeConflict is a field both sides changed differently. Neither side is
// taken on its own: the page asks, and the merge runs again with the answer.
type MergeConflict struct {
	// Path names the field as a person reads it:
	// spec.template.spec.containers[name=web].image
	Path string
	// Steps reach that field again, to resolve it.
	Steps []MergeStep
	// Ours is what the edit sets, nil when the edit removes the field.
	Ours any
	// Theirs is what the cluster holds now, nil when it removed the field.
	Theirs any
}

// MergeThreeWay merges our edit of an object with the cluster's newer version,
// both against the version the edit began from. The merged object carries the
// cluster version's resourceVersion, because it is that version's change plus
// ours; the edit's status is kept as it was, since the cluster writes it.
func MergeThreeWay(kindName string, base, ours, theirs map[string]any) (map[string]any, []MergeConflict, error) {
	return mergeObjects(kindName, base, ours, theirs)
}

// ResolveThreeWay merges again after the person decided about the conflicts. A
// path answered "theirs" takes the cluster's value instead of the edit's; every
// answered path stops being a conflict; the conflicts left are the ones still
// undecided.
func ResolveThreeWay(kindName string, base, ours, theirs map[string]any, choices map[string]string) (map[string]any, []MergeConflict, error) {
	_, conflicts, err := mergeObjects(kindName, base, ours, theirs)
	if err != nil {
		return nil, nil, err
	}
	resolved := deepCopyMap(ours)
	for _, conflict := range conflicts {
		if choices[conflict.Path] != "theirs" {
			continue
		}
		setAtSteps(resolved, conflict.Steps, deepCopyValue(conflict.Theirs))
	}
	merged, remaining, err := mergeObjects(kindName, base, resolved, theirs)
	if err != nil {
		return nil, nil, err
	}
	left := make([]MergeConflict, 0, len(remaining))
	for _, conflict := range remaining {
		if choices[conflict.Path] == "" {
			left = append(left, conflict)
		}
	}
	return merged, left, nil
}

// SameObject reports whether two versions of one object say the same thing to
// an edit. The status, the managed fields and the resourceVersion are the
// cluster's bookkeeping: they change without the object changing, and an edit
// neither writes nor reads them.
func SameObject(a, b map[string]any) bool {
	return reflect.DeepEqual(comparable(a), comparable(b))
}

// ChangedFields names the fields a newer version of an object changed, for the
// page that says what arrived while the edit was open.
func ChangedFields(kindName string, base, newer map[string]any) []string {
	var fields []string
	walkChanged("", comparable(base), comparable(newer), navOf(kindName), &fields)
	sort.Strings(fields)
	return fields
}

// ResourceVersionOf reads an object's resourceVersion, or "".
func ResourceVersionOf(o map[string]any) string {
	meta, _ := o["metadata"].(map[string]any)
	version, _ := meta["resourceVersion"].(string)
	return version
}

// ── The merge ────────────────────────────────────────────────────────────

// held is one version's value of a field: the value, and whether that version
// has the field at all. A field a version lacks and one it holds as null are
// different merges.
type held struct {
	value   any
	present bool
}

func valueOf(m map[string]any, key string) held {
	value, ok := m[key]
	return held{value: value, present: ok}
}

// asMap reads a version's value as a map. A side that does not have the field
// reads as an empty map: both sides adding keys to a field the base never had
// is not a conflict between them.
func asMap(h held) (map[string]any, bool) {
	if !h.present || h.value == nil {
		return map[string]any{}, true
	}
	fields, ok := h.value.(map[string]any)
	return fields, ok
}

// asMapValue is asMap for a value that may be absent without saying so.
func asMapValue(value any) (map[string]any, bool) {
	if value == nil {
		return map[string]any{}, true
	}
	fields, ok := value.(map[string]any)
	return fields, ok
}

func same(a, b held) bool {
	if a.present != b.present {
		return false
	}
	return !a.present || reflect.DeepEqual(a.value, b.value)
}

// mergeObjects does the merge itself and keeps the bookkeeping the edit must
// not write.
func mergeObjects(kindName string, base, ours, theirs map[string]any) (map[string]any, []MergeConflict, error) {
	b, o, t := comparable(base), comparable(ours), comparable(theirs)
	var conflicts []MergeConflict
	merged, _ := mergeValue("", nil, held{b, b != nil}, held{o, o != nil}, held{t, t != nil},
		navOf(kindName), &conflicts).value.(map[string]any)
	if merged == nil {
		merged = map[string]any{}
	}
	// The status stays the edit's: it is the cluster's to write, and the merged
	// object must not claim a newer one than the person saw.
	if status, ok := ours["status"]; ok {
		merged["status"] = deepCopyValue(status)
	}
	// The merged object is built on the cluster's version, so the write it
	// leads to is based on that version.
	if meta, ok := merged["metadata"].(map[string]any); ok {
		if version := ResourceVersionOf(theirs); version != "" {
			meta["resourceVersion"] = version
		}
	}
	sort.Slice(conflicts, func(i, j int) bool { return conflicts[i].Path < conflicts[j].Path })
	return merged, conflicts, nil
}

// mergeValue merges one field of the three versions. The maps and the lists a
// schema merges per key are walked into, so a conflict sits at the smallest
// field that differs; every other value is one three-way choice.
func mergeValue(path string, steps []MergeStep, base, ours, theirs held, nav mergeNav, conflicts *[]MergeConflict) held {
	if same(ours, theirs) {
		return ours
	}
	if same(base, ours) {
		return theirs
	}
	if same(base, theirs) {
		return ours
	}
	bm, okB := asMap(base)
	om, okO := asMap(ours)
	tm, okT := asMap(theirs)
	if okB && okO && okT {
		merged := map[string]any{}
		for _, key := range unionKeys(bm, om, tm) {
			fieldSteps := withStep(steps, MergeStep{Field: key})
			if itemNav, mergeKey := nav.list(key); mergeKey != "" {
				if list, ok := mergeKeyedList(childPath(path, key), steps, key,
					valueOf(bm, key), valueOf(om, key), valueOf(tm, key), itemNav, mergeKey, conflicts); ok {
					if list.present {
						merged[key] = list.value
					}
					continue
				}
			}
			field := mergeValue(childPath(path, key), fieldSteps,
				valueOf(bm, key), valueOf(om, key), valueOf(tm, key), nav.field(key), conflicts)
			if field.present {
				merged[key] = field.value
			}
		}
		return held{value: merged, present: true}
	}
	// Both sides changed this value differently: it is the person's call. The
	// edit's side stands in for the answer until they make it.
	*conflicts = append(*conflicts, MergeConflict{
		Path: rootPath(path), Steps: steps, Ours: ours.value, Theirs: theirs.value,
	})
	return ours
}

// mergeKeyedList merges three versions of a list that has a merge key. The
// order is the cluster's, with the edit's additions after it; an item both
// sides changed merges field by field, so the conflict it may hold is on one
// field of one item.
func mergeKeyedList(path string, steps []MergeStep, field string, base, ours, theirs held,
	itemNav mergeNav, mergeKey string, conflicts *[]MergeConflict) (held, bool) {
	b, bOrder, ok := indexByKey(base.value, mergeKey)
	if !ok {
		return held{}, false
	}
	o, oOrder, ok := indexByKey(ours.value, mergeKey)
	if !ok {
		return held{}, false
	}
	t, tOrder, ok := indexByKey(theirs.value, mergeKey)
	if !ok {
		return held{}, false
	}
	seen := map[string]bool{}
	order := make([]string, 0, len(b)+len(o)+len(t))
	for _, keys := range [][]string{tOrder, oOrder, bOrder} {
		for _, key := range keys {
			if seen[key] {
				continue
			}
			seen[key] = true
			order = append(order, key)
		}
	}
	items := make([]any, 0, len(order))
	for _, key := range order {
		itemSteps := withStep(steps, MergeStep{Field: field, MergeKey: mergeKey, Key: key})
		item := mergeValue(path+"["+mergeKey+"="+key+"]", itemSteps,
			valueOf(b, key), valueOf(o, key), valueOf(t, key), itemNav, conflicts)
		if item.present {
			items = append(items, item.value)
		}
	}
	return held{value: items, present: true}, true
}

// ── Changed fields ───────────────────────────────────────────────────────

// walkChanged names the fields one version changed into another.
func walkChanged(path string, base, newer any, nav mergeNav, out *[]string) {
	if reflect.DeepEqual(base, newer) {
		return
	}
	if bm, ok := base.(map[string]any); ok {
		if nm, ok := newer.(map[string]any); ok {
			for _, key := range unionKeys(bm, nm) {
				childWalk(path, key, bm[key], nm[key], nav, out)
			}
			return
		}
	}
	*out = append(*out, rootPath(path))
}

// childWalk walks one field of a map, per merge key when the field is a list
// the schema merges that way.
func childWalk(path, key string, base, newer any, nav mergeNav, out *[]string) {
	if reflect.DeepEqual(base, newer) {
		return
	}
	if itemNav, mergeKey := nav.list(key); mergeKey != "" {
		b, _, okB := indexByKey(base, mergeKey)
		n, _, okN := indexByKey(newer, mergeKey)
		if okB && okN {
			for _, item := range unionKeys(b, n) {
				itemPath := childPath(path, key) + "[" + mergeKey + "=" + item + "]"
				walkChanged(itemPath, b[item], n[item], itemNav, out)
			}
			return
		}
	}
	walkChanged(childPath(path, key), base, newer, nav.field(key), out)
}

// ── Resolution ───────────────────────────────────────────────────────────

// setAtSteps writes the cluster's value at the steps of a conflict into the
// edit, or removes the field when the cluster removed it.
func setAtSteps(obj map[string]any, steps []MergeStep, value any) {
	if len(steps) == 0 || obj == nil {
		return
	}
	var current any = obj
	for i, step := range steps {
		last := i == len(steps)-1
		if step.Key != "" {
			fields, ok := current.(map[string]any)
			if !ok {
				return
			}
			list, ok := fields[step.Field].([]any)
			if !ok {
				return
			}
			index := -1
			for j, item := range list {
				fields, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if keyString(fields[step.MergeKey]) == step.Key {
					index = j
					break
				}
			}
			if index < 0 {
				return
			}
			if last {
				// A conflict sits on a field of an item, not on the item.
				return
			}
			current = list[index]
			continue
		}
		fields, ok := current.(map[string]any)
		if !ok {
			return
		}
		if last {
			if value == nil {
				delete(fields, step.Field)
				return
			}
			fields[step.Field] = value
			return
		}
		current = fields[step.Field]
	}
}

// indexByKey reads a merge-keyed list as its items by key, keeping the order
// the list holds them in.
func indexByKey(value any, mergeKey string) (map[string]any, []string, bool) {
	if value == nil {
		return map[string]any{}, nil, true
	}
	list, ok := value.([]any)
	if !ok {
		return nil, nil, false
	}
	items := make(map[string]any, len(list))
	order := make([]string, 0, len(list))
	for _, item := range list {
		fields, ok := item.(map[string]any)
		if !ok {
			return nil, nil, false
		}
		key, ok := fields[mergeKey]
		if !ok {
			return nil, nil, false
		}
		name := keyString(key)
		if _, seen := items[name]; seen {
			return nil, nil, false
		}
		items[name] = item
		order = append(order, name)
	}
	return items, order, true
}

// keyString is a merge key as the path writes it: 80, not 80.000000.
func keyString(value any) string {
	if number, ok := value.(float64); ok && number == math.Trunc(number) {
		return strconv.FormatInt(int64(number), 10)
	}
	return fmt.Sprint(value)
}

// ── The schema ───────────────────────────────────────────────────────────

// mergeNav walks a kind's schema: it knows which lists merge per element and by
// which key. It is empty for a kind without a schema, where lists are values.
type mergeNav struct {
	meta strategicpatch.LookupPatchMeta
}

// navOf reads the schema the merge keys of a kind come from.
func navOf(kindName string) mergeNav {
	obj := schemaObject(kindName)
	if obj == nil {
		return mergeNav{}
	}
	meta, err := strategicpatch.NewPatchMetaFromStruct(obj)
	if err != nil {
		return mergeNav{}
	}
	return mergeNav{meta: meta}
}

// schemaObject is the kind's zero object when this build ships the kind, for
// the schema its merge keys come from; nil for a kind the cluster defines.
func schemaObject(kindName string) runtime.Object {
	kind, ok := kindNamed(kindName)
	if !ok || kind.Dynamic || kind.Object == nil {
		return nil
	}
	return kind.Object
}

// field is the schema of one struct field.
func (n mergeNav) field(key string) mergeNav {
	if n.meta == nil {
		return mergeNav{}
	}
	sub, _, err := n.meta.LookupPatchMetadataForStruct(key)
	if err != nil {
		return mergeNav{}
	}
	return mergeNav{meta: sub}
}

// list is how a list field merges: the schema of one item and its merge key, or
// an empty schema when the list does not merge per element.
func (n mergeNav) list(key string) (mergeNav, string) {
	if n.meta == nil {
		return mergeNav{}, ""
	}
	sub, patchMeta, err := n.meta.LookupPatchMetadataForSlice(key)
	if err != nil {
		return mergeNav{}, ""
	}
	mergeKey := patchMeta.GetPatchMergeKey()
	if mergeKey == "" || !hasStrategy(patchMeta.GetPatchStrategies(), "merge") {
		return mergeNav{}, ""
	}
	return mergeNav{meta: sub}, mergeKey
}

func hasStrategy(strategies []string, want string) bool {
	for _, strategy := range strategies {
		if strategy == want {
			return true
		}
	}
	return false
}

// ── Paths and copies ─────────────────────────────────────────────────────

// comparable is the object as an edit sees it: the cluster's bookkeeping —
// the status, the managed fields, the resourceVersion — is not the edit's.
func comparable(o map[string]any) map[string]any {
	out := deepCopyMap(o)
	if out == nil {
		return nil
	}
	delete(out, "status")
	if meta, ok := out["metadata"].(map[string]any); ok {
		delete(meta, "managedFields")
		delete(meta, "resourceVersion")
	}
	return out
}

func childPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func rootPath(path string) string {
	if path == "" {
		return "(the object)"
	}
	return path
}

func withStep(steps []MergeStep, step MergeStep) []MergeStep {
	out := make([]MergeStep, len(steps)+1)
	copy(out, steps)
	out[len(steps)] = step
	return out
}

// unionKeys lists the keys of any of the maps, in order.
func unionKeys[V any](maps ...map[string]V) []string {
	seen := map[string]bool{}
	var keys []string
	for _, m := range maps {
		for key := range m {
			if seen[key] {
				continue
			}
			seen[key] = true
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// deepCopyMap copies an object, so the merge never writes into what it read.
func deepCopyMap(o map[string]any) map[string]any {
	if o == nil {
		return nil
	}
	copied, ok := deepCopyValue(o).(map[string]any)
	if !ok {
		return nil
	}
	return copied
}

// deepCopyValue copies a JSON value through the same path it came in by: maps,
// lists and scalars of an object read from JSON.
func deepCopyValue(value any) any {
	if value == nil {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var copied any
	if err := json.Unmarshal(data, &copied); err != nil {
		return value
	}
	return copied
}
