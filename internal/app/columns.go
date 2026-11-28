package app

import (
	"sort"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// ── The columns ──────────────────────────────────────────────────────────

// columnDef is a column a kind's table can show.
//
// Priority orders the columns a narrow pane drops: 0 is a column the table
// never hides (the name), 1 is the state a person scans for (status, ready),
// and the larger numbers are the detail that can wait. A pane too narrow for
// every column keeps the low numbers and drops the high ones, rather than
// squeezing all of them until the headers read "R…".
type columnDef struct {
	Key      string
	Title    string
	Width    float32
	MinWidth float32
	Align    ui.Align
	Required bool
	Priority int
}

// nameColumn is the first column every kind has: the object's name, which takes
// the room the fixed columns leave and gives way to them when the detail panel
// takes part of the window.
var nameColumn = columnDef{Key: model.KeyName, Title: "Name", MinWidth: 120, Required: true}

// ageColumn is the age column most kinds end with: what a person reads last
// when a pane is narrow.
var ageColumn = columnDef{Key: model.KeyAge, Title: "Age", Width: 64, Align: ui.End, Priority: 3}

// columnOptionalPriority is where a column a kind the cluster defines calls
// optional goes: behind every one of its own, so a narrow pane drops it first.
const columnOptionalPriority = 100

// columnsByKind lists every column each kind's table can show, in order, with
// the priority a narrow pane drops it by (see columnDef).
var columnsByKind = map[string][]columnDef{
	kube.KindPods: {
		nameColumn,
		{Key: model.KeyReady, Title: "Ready", Width: 64, Priority: 1},
		{Key: model.KeyStatus, Title: "Status", Width: 150, Priority: 1},
		{Key: model.KeyRestarts, Title: "Restarts", Width: 76, Align: ui.End, Priority: 2},
		ageColumn,
		{Key: model.KeyNode, Title: "Node", Width: 160, Priority: 4},
	},
	kube.KindDeployments: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 140, Priority: 1},
		{Key: model.KeyReadyReplicas, Title: "Ready", Width: 70, Priority: 1},
		{Key: model.KeyUpToDate, Title: "Up-to-date", Width: 104, Align: ui.End, Priority: 2},
		{Key: model.KeyAvailable, Title: "Available", Width: 84, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindStatefulSets: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 120, Priority: 1},
		{Key: model.KeyReadyReplicas, Title: "Ready", Width: 70, Priority: 1},
		{Key: model.KeyCurrent, Title: "Current", Width: 80, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindDaemonSets: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 120, Priority: 1},
		{Key: model.KeyDesired, Title: "Desired", Width: 76, Align: ui.End, Priority: 1},
		{Key: model.KeyCurrent, Title: "Current", Width: 76, Align: ui.End, Priority: 2},
		{Key: model.KeyReadyReplicas, Title: "Ready", Width: 70, Priority: 1},
		{Key: model.KeyUpToDate, Title: "Up-to-date", Width: 104, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindReplicaSets: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 120, Priority: 1},
		{Key: model.KeyDesired, Title: "Desired", Width: 76, Align: ui.End, Priority: 1},
		{Key: model.KeyCurrent, Title: "Current", Width: 76, Align: ui.End, Priority: 2},
		{Key: model.KeyReadyReplicas, Title: "Ready", Width: 70, Priority: 1},
		ageColumn,
	},
	kube.KindConfigMaps: {
		nameColumn,
		{Key: model.KeyKeys, Title: "Keys", Width: 76, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindSecrets: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Type", Width: 210, Priority: 1},
		{Key: model.KeyKeys, Title: "Keys", Width: 76, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindHPAs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 100, Priority: 1},
		{Key: model.KeyReference, Title: "Reference", Width: 180, Priority: 1},
		{Key: model.KeyTargets, Title: "Targets", Width: 140, Priority: 2},
		{Key: model.KeyMinMax, Title: "Min/Max", Width: 86, Align: ui.End, Priority: 2},
		{Key: model.KeyReadyReplicas, Title: "Replicas", Width: 86, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindPDBs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: model.KeyMinAvailable, Title: "Min avail", Width: 90, Align: ui.End, Priority: 1},
		{Key: model.KeyMaxUnavail, Title: "Max unavail", Width: 100, Align: ui.End, Priority: 2},
		{Key: model.KeyAllowed, Title: "Allowed", Width: 80, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindPriorityClasses: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 96, Priority: 1},
		{Key: model.KeyPriority, Title: "Value", Width: 90, Align: ui.End, Priority: 1},
		{Key: model.KeyPreemption, Title: "Preemption", Width: 170, Priority: 2},
		ageColumn,
	},
	kube.KindRuntimeClasses: {
		nameColumn,
		{Key: model.KeyHandler, Title: "Handler", Width: 160, Priority: 1},
		ageColumn,
	},
	kube.KindLeases: {
		nameColumn,
		{Key: model.KeyHolder, Title: "Holder", Width: 240, Priority: 1},
		ageColumn,
	},
	kube.KindMutatingWebhooks: {
		nameColumn,
		{Key: model.KeyWebhooks, Title: "Webhooks", Width: 90, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindValidatingWebhooks: {
		nameColumn,
		{Key: model.KeyWebhooks, Title: "Webhooks", Width: 90, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindResourceQuotas: {
		nameColumn,
		{Key: model.KeyScopes, Title: "Scopes", Width: 220, Priority: 2},
		ageColumn,
	},
	kube.KindLimitRanges: {
		nameColumn,
		ageColumn,
	},
	kube.KindPVCs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 100, Priority: 1},
		{Key: model.KeyVolume, Title: "Volume", Width: 180, Priority: 2},
		{Key: model.KeyCapacity, Title: "Capacity", Width: 88, Align: ui.End, Priority: 1},
		{Key: model.KeyAccessModes, Title: "Access", Width: 84, Priority: 2},
		{Key: model.KeyStorageClass, Title: "StorageClass", Width: 140, Priority: 3},
		ageColumn,
	},
	kube.KindPVs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 100, Priority: 1},
		{Key: model.KeyCapacity, Title: "Capacity", Width: 88, Align: ui.End, Priority: 1},
		{Key: model.KeyAccessModes, Title: "Access", Width: 84, Priority: 2},
		{Key: model.KeyReclaim, Title: "Reclaim", Width: 88, Priority: 3},
		{Key: model.KeyClaim, Title: "Claim", Width: 180, Priority: 2},
		{Key: model.KeyStorageClass, Title: "StorageClass", Width: 130, Priority: 3},
		ageColumn,
	},
	kube.KindStorageClasses: {
		nameColumn,
		{Key: model.KeyProvisioner, Title: "Provisioner", Width: 220, Priority: 1},
		{Key: model.KeyReclaim, Title: "Reclaim", Width: 88, Priority: 2},
		{Key: model.KeyBindingMode, Title: "Binding", Width: 160, Priority: 2},
		ageColumn,
	},
	kube.KindVolumeAttachments: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 100, Priority: 1},
		{Key: model.KeyAttacher, Title: "Attacher", Width: 200, Priority: 1},
		{Key: model.KeyAttached, Title: "Attached", Width: 90, Priority: 2},
		ageColumn,
	},
	kube.KindServiceAccounts: {
		nameColumn,
		{Key: model.KeySecrets, Title: "Secrets", Width: 76, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindRoles: {
		nameColumn,
		{Key: model.KeyRules, Title: "Rules", Width: 76, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindRoleBindings: {
		nameColumn,
		{Key: model.KeyRole, Title: "Role", Width: 180, Priority: 1},
		{Key: model.KeySubjects, Title: "Subjects", Width: 220, Priority: 2},
		ageColumn,
	},
	kube.KindClusterRoles: {
		nameColumn,
		{Key: model.KeyRules, Title: "Rules", Width: 76, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindClusterRoleBindings: {
		nameColumn,
		{Key: model.KeyRole, Title: "Role", Width: 180, Priority: 1},
		{Key: model.KeySubjects, Title: "Subjects", Width: 220, Priority: 2},
		ageColumn,
	},
	kube.KindNamespaces: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		ageColumn,
	},
	kube.KindJobs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: model.KeyCompletions, Title: "Completions", Width: 100, Priority: 2},
		{Key: model.KeyDuration, Title: "Duration", Width: 90, Align: ui.End, Priority: 3},
		ageColumn,
	},
	kube.KindCronJobs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: model.KeySchedule, Title: "Schedule", Width: 120, Priority: 2},
		{Key: model.KeySuspend, Title: "Suspend", Width: 80, Priority: 3},
		{Key: model.KeyActive, Title: "Active", Width: 70, Align: ui.End, Priority: 2},
		{Key: model.KeyLastSchedule, Title: "Last schedule", Width: 100, Align: ui.End, Priority: 3},
		ageColumn,
	},
	kube.KindServices: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Type", Width: 110, Priority: 1},
		{Key: model.KeyClusterIP, Title: "Cluster-IP", Width: 130, Priority: 2},
		{Key: model.KeyExternalIP, Title: "External-IP", Width: 130, Priority: 3},
		{Key: model.KeyPorts, Title: "Ports", Width: 190, Priority: 2},
		ageColumn,
	},
	kube.KindIngresses: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Class", Width: 100, Priority: 1},
		{Key: model.KeyHosts, Title: "Hosts", Width: 220, Priority: 2},
		{Key: model.KeyAddress, Title: "Address", Width: 140, Priority: 3},
		ageColumn,
	},
	kube.KindIngressClasses: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 96, Priority: 1},
		{Key: model.KeyController, Title: "Controller", Width: 260, Priority: 1},
		ageColumn,
	},
	kube.KindEndpoints: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 96, Priority: 1},
		{Key: model.KeyEndpoints, Title: "Endpoints", Width: 300, Priority: 1},
		ageColumn,
	},
	kube.KindEndpointSlices: {
		nameColumn,
		{Key: model.KeyAddressType, Title: "AddressType", Width: 110, Priority: 2},
		{Key: model.KeyPorts, Title: "Ports", Width: 110, Priority: 2},
		{Key: model.KeyEndpoints, Title: "Endpoints", Width: 260, Priority: 1},
		ageColumn,
	},
	kube.KindNetworkPolicies: {
		nameColumn,
		{Key: model.KeyPodSelector, Title: "Pod selector", Width: 240, Priority: 1},
		ageColumn,
	},
	kube.KindNodes: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 180, Priority: 1},
		{Key: model.KeyRoles, Title: "Roles", Width: 110, Priority: 2},
		{Key: model.KeyVersion, Title: "Version", Width: 100, Priority: 3},
		{Key: model.KeyInternalIP, Title: "Internal-IP", Width: 120, Priority: 2},
		ageColumn,
	},
	kube.KindEvents: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Type", Width: 84, Priority: 1},
		{Key: model.KeyReason, Title: "Reason", Width: 120, Priority: 2},
		{Key: model.KeyObject, Title: "Object", Width: 170, Priority: 1},
		{Key: model.KeyCount, Title: "Count", Width: 64, Align: ui.End, Priority: 3},
		{Key: model.KeyMessage, Title: "Message", Width: 320, Priority: 2},
		ageColumn,
	},
	// The Helm releases read as `helm list` prints them, with the age column
	// named for what it is there: when the release was last changed.
	kindApplications: {
		{Key: model.KeyName, Title: "Instance", MinWidth: 140, Required: true},
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: appKeyManaged, Title: "Managed by", Width: 120, Priority: 1},
		{Key: model.KeyAppVersion, Title: "Version", Width: 110, Priority: 2},
		{Key: appKeyHealth, Title: "Health", Width: 190, Priority: 1},
		ageColumn,
	},
	kindHelm: {
		nameColumn,
		{Key: model.KeyRevision, Title: "Revision", Width: 76, Align: ui.End, Priority: 1},
		{Key: model.KeyAge, Title: "Updated", Width: 90, Align: ui.End, Priority: 3},
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: model.KeyChart, Title: "Chart", Width: 200, Priority: 2},
		{Key: model.KeyAppVersion, Title: "App version", Width: 110, Priority: 2},
	},
}

// columnDefs lists the columns of the kind shown: the ones Kubelens names for
// its own kinds, or the ones the cluster declares for its kinds.
func (s *State) columnDefs() []columnDef {
	if defs, ok := columnsByKind[s.kind]; ok {
		if s.liveMetrics.Available && (s.kind == kube.KindPods || s.kind == kube.KindNodes) {
			out := make([]columnDef, 0, len(defs)+2)
			for _, d := range defs {
				if d.Key == model.KeyAge {
					out = append(out,
						columnDef{Key: model.KeyCPU, Title: "CPU", Width: 76, Align: ui.End, Priority: 2},
						columnDef{Key: model.KeyMemory, Title: "Memory", Width: 84, Align: ui.End, Priority: 2},
					)
				}
				out = append(out, d)
			}
			return out
		}
		return defs
	}
	return s.dynamicColumns()
}

// dynamicColumns is the table of a kind the cluster defines: its name, what it
// declares, and the age every kind ends with.
func (s *State) dynamicColumns() []columnDef {
	kind, ok := s.kindInfo(s.kind)
	if !ok {
		return []columnDef{nameColumn, ageColumn}
	}
	defs := make([]columnDef, 0, len(kind.Columns)+2)
	defs = append(defs, nameColumn)
	for _, column := range kind.Columns {
		switch column.Key() {
		case model.KeyName, model.KeyAge:
			continue
		}
		// A kind the cluster defines says nothing about which of its columns
		// matter most: the ones it declares first are the ones it prints first,
		// so a narrow pane drops them from the end. A column the kind itself
		// calls optional (priority > 0, which kubectl prints only with -o wide)
		// waits behind every column of its own when a pane is narrow.
		priority := 1 + len(defs)/2
		if column.Priority > 0 {
			priority = columnOptionalPriority
		}
		defs = append(defs, columnDef{
			Key:      column.Key(),
			Title:    column.Name,
			Width:    dynamicWidth(column),
			Align:    dynamicAlign(column),
			Priority: priority,
		})
	}
	return append(defs, ageColumn)
}

// dynamicWidth estimates the room a declared column's values take.
func dynamicWidth(column kube.Column) float32 {
	if column.Width > 0 {
		return column.Width
	}
	switch column.Type {
	case kube.ColumnInteger, kube.ColumnNumber:
		return 90
	case kube.ColumnBoolean:
		return 80
	case kube.ColumnDate:
		return 96
	}
	if len(column.Name) > 10 {
		return 170
	}
	return 130
}

// dynamicAlign lines a declared column's values up as its type says.
func dynamicAlign(column kube.Column) ui.Align {
	switch column.Type {
	case kube.ColumnInteger, kube.ColumnNumber:
		return ui.End
	}
	return ui.Start
}

// hiddenFor lists the columns the column menu hid for a kind.
func (s *State) hiddenFor(kind string) map[string]bool {
	if s.hidden == nil {
		s.hidden = map[string]map[string]bool{}
	}
	hidden := s.hidden[kind]
	if hidden == nil {
		hidden = map[string]bool{}
		s.hidden[kind] = hidden
	}
	return hidden
}

// columns are the columns the table shows now: the kind's own, less the ones
// hidden, with the namespace while the watch covers every namespace of a kind
// that has one. A split pane shows only the columns that fit it (fitColumns).
//
// The view asks for them every frame, so the slice is built only when what it
// depends on changes: rebuilding it per frame would make every frame allocate
// a table's worth of columns.
func (s *State) columns() []ui.TableColumn {
	kind, ns, showNS := s.kind, s.ns, s.showNamespaceColumn()
	budget := s.columnBudget()
	if s.tableColumns != nil && s.colCacheKind == kind && s.colCacheNS == ns &&
		s.colCacheShowNS == showNS && s.colCacheGen == s.hiddenGen &&
		s.colCacheBudget == budget {
		return s.tableColumns
	}
	columns := fitColumns(s.columnDefs(), s.hiddenFor(s.kind), showNS, budget)
	s.tableColumns, s.colCacheKind, s.colCacheNS = columns, kind, ns
	s.colCacheShowNS, s.colCacheGen = showNS, s.hiddenGen
	s.colCacheBudget = budget
	return columns
}

// columnBudget is the room the table has for its columns, in DIPs, or 0 before
// the table has been drawn and measured. A split pane, and a window dragged
// narrow, keep the columns that fit rather than every column squeezed until its
// header reads "R…" and its values run past the edge.
func (s *State) columnBudget() int {
	if s.tableWidth <= 0 {
		return 0
	}
	room := s.tableWidth - tableColumnChrome - tableEdgeInset
	if room <= 0 {
		return columnBudgetStep
	}
	// Rounded, so that dragging the divider rebuilds the columns when it
	// matters rather than on every pixel of the drag.
	return int(room/columnBudgetStep) * columnBudgetStep
}

const (
	// columnBudgetStep is how far the divider must move before the columns are
	// chosen again: a few DIPs of drag are not worth rebuilding a table.
	columnBudgetStep = 8
	// tableColumnChrome is what the table takes past its columns: the box that
	// clips the rows and the column of the scroll bar.
	tableColumnChrome = 12
	// tableEdgeInset is the strip the table leaves before the window's edge, so
	// the last column ends inside the window rather than against it: a value
	// flush with the edge reads as a cut one.
	tableEdgeInset = 10
)

// fitColumns chooses the columns a table shows in the room it has. With no
// budget every column of the kind shows, as it did before the window learned to
// split. In a narrow pane the columns that matter most fit first and the rest
// wait, rather than every column shrinking until its header reads "R…" and its
// values run past the pane.
//
// The name is never dropped, whatever else gives way: a table without it says
// nothing about what its rows are.
func fitColumns(defs []columnDef, hidden map[string]bool, showNS bool, budget int) []ui.TableColumn {
	// The namespace column is the table's own, not one of the kind's.
	type candidate struct {
		def      columnDef
		priority int
		order    int
	}
	cands := make([]candidate, 0, len(defs)+1)
	if showNS {
		cands = append(cands, candidate{
			def:      columnDef{Key: model.KeyNamespace, Title: "Namespace", Width: 130},
			priority: 1,
		})
	}
	for _, def := range defs {
		if hidden[def.Key] {
			continue
		}
		cands = append(cands, candidate{def: def, priority: def.Priority, order: len(cands)})
	}
	keep := make([]bool, len(cands))
	used := float32(0)
	if budget <= 0 {
		for i := range keep {
			keep[i] = true
		}
	} else {
		upcoming := make([]int, 0, len(cands))
		for i, cand := range cands {
			if cand.def.Required {
				keep[i] = true
				used += cand.def.MinWidth
				continue
			}
			upcoming = append(upcoming, i)
		}
		sort.SliceStable(upcoming, func(a, b int) bool {
			left, right := cands[upcoming[a]], cands[upcoming[b]]
			if left.priority != right.priority {
				return left.priority < right.priority
			}
			return left.order < right.order
		})
		for _, i := range upcoming {
			width := cands[i].def.Width
			if width <= 0 {
				width = cands[i].def.MinWidth
			}
			if used+width > float32(budget) {
				continue
			}
			keep[i] = true
			used += width
		}
	}
	columns := make([]ui.TableColumn, 0, len(cands))
	for i, cand := range cands {
		if !keep[i] {
			continue
		}
		columns = append(columns, ui.TableColumn{
			Title:    cand.def.Title,
			ID:       cand.def.Key,
			Width:    cand.def.Width,
			MinWidth: cand.def.MinWidth,
			Align:    cand.def.Align,
			Sortable: true,
		})
	}
	if budget > 0 {
		spreadColumns(columns, budget)
	}
	return columns
}

// nameGrowth is how much wider the name column grows before the other columns
// take the rest of the room: a wide window should not leave a name of twenty
// characters floating in a column of six hundred.
const nameGrowth = 200

// spreadColumns gives a table every column of the room it has.
//
// A column without a width makes the table lay its cells out by flex, which lets
// the name take more than the room and pushes the last column past the window's
// edge, so every column is given one here. The name takes the first half of what
// the fixed columns leave, up to nameGrowth; the others share what remains, each
// up to half again its own width. What is still left goes back to the name, which
// is where a table of two columns wants it.
func spreadColumns(columns []ui.TableColumn, budget int) {
	widths := make([]float32, len(columns))
	name := -1
	var total float32
	for i := range columns {
		width := columns[i].Width
		if width <= 0 {
			width = max(columns[i].MinWidth, 16)
		}
		if columns[i].ID == model.KeyName {
			name = i
		}
		widths[i] = width
		total += width
	}
	left := float32(budget) - total
	if left > 0 && name >= 0 {
		grow := min(left*0.5, nameGrowth)
		widths[name] += grow
		left -= grow
	}
	if left > 0 {
		others := len(widths)
		if name >= 0 {
			others--
		}
		if others <= 0 {
			if name >= 0 {
				widths[name] += left
			}
		} else {
			share := left / float32(others)
			var given float32
			for i := range widths {
				if i == name {
					continue
				}
				grow := min(share, widths[i]*0.5)
				widths[i] += grow
				given += grow
			}
			if name >= 0 && left-given > 0 {
				widths[name] += left - given
			}
		}
	}
	for i := range columns {
		columns[i].Width = widths[i]
	}
}

// showNamespaceColumn reports whether the table shows namespaces: a namespaced
// kind seen across every namespace, unless the column menu hid it.
func (s *State) showNamespaceColumn() bool {
	if s.clusterScoped() || s.ns != "" {
		return false
	}
	return !s.hiddenFor(s.kind)[model.KeyNamespace]
}

// toggleColumn shows or hides a column of the kind shown. Hiding the column the
// table is sorted by hands the sort back to the name, so the order stays
// visible.
func (s *State) toggleColumn(key string) {
	hidden := s.hiddenFor(s.kind)
	hidden[key] = !hidden[key]
	s.hiddenGen++
	if hidden[key] && s.sortOrder.Column == key {
		s.sortOrder = s.defaultSort()
	}
	s.persist()
}
