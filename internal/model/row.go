// Package model holds the plain structures the data layer and the view layer
// share: table rows and the details behind them. It depends on no UI
// framework and on no client of its own, so both sides can be tested alone.
package model

import (
	"sort"
	"time"
)

// Keys of the values a row carries, for the columns of its kind. The data
// layer fills them; the view names its columns with them.
const (
	KeyName      = "name"
	KeyNamespace = "namespace"
	KeyAge       = "age"
	KeyStatus    = "status"

	// Pods.
	KeyReady    = "ready"
	KeyRestarts = "restarts"
	KeyNode     = "node"
	KeyCPU      = "cpu"
	KeyMemory   = "memory"

	// Workloads: replicas, revisions, completions.
	KeyReadyReplicas = "readyreplicas"
	KeyUpToDate      = "uptodate"
	KeyAvailable     = "available"
	KeyDesired       = "desired"
	KeyCurrent       = "current"
	KeyCompletions   = "completions"
	KeyDuration      = "duration"
	KeyImages        = "images"

	// CronJobs.
	KeySchedule     = "schedule"
	KeySuspend      = "suspend"
	KeyActive       = "active"
	KeyLastSchedule = "lastschedule"

	// Networking.
	KeyType       = "type"
	KeyClusterIP  = "clusterip"
	KeyExternalIP = "externalip"
	KeyPorts      = "ports"
	KeyClass      = "class"
	KeyHosts      = "hosts"
	KeyAddress    = "address"

	// Nodes.
	KeyRoles      = "roles"
	KeyVersion    = "version"
	KeyInternalIP = "internalip"

	// Events.
	KeyReason   = "reason"
	KeyObject   = "object"
	KeyCount    = "count"
	KeyMessage  = "message"
	KeyLastSeen = "lastseen"

	// Helm releases: the revision it is on, the chart it was installed from and
	// the version of the application that chart carries.
	KeyRevision   = "revision"
	KeyChart      = "chart"
	KeyAppVersion = "appversion"

	// Config, Storage and Access resources.
	KeyKeys         = "keys"
	KeyTargets      = "targets"
	KeyMinMax       = "minmax"
	KeyReference    = "reference"
	KeyCapacity     = "capacity"
	KeyAccessModes  = "accessmodes"
	KeyStorageClass = "storageclass"
	KeyVolume       = "volume"
	KeyReclaim      = "reclaim"
	KeyClaim        = "claim"
	KeyProvisioner  = "provisioner"
	KeyBindingMode  = "bindingmode"
	KeySecrets      = "secrets"
	KeyRules        = "rules"
	KeyRole         = "role"
	KeySubjects     = "subjects"
	KeyEndpoints    = "endpoints"
	KeyAddressType  = "addresstype"
	KeyPodSelector  = "podselector"
	KeyMinAvailable = "minavailable"
	KeyMaxUnavail   = "maxunavailable"
	KeyAllowed      = "allowed"
	KeyScopes       = "scopes"
	KeyController   = "controller"
	KeyHandler      = "handler"
	KeyPriority     = "priority"
	KeyPreemption   = "preemption"
	KeyHolder       = "holder"
	KeyWebhooks     = "webhooks"
	KeyAttacher     = "attacher"
	KeyAttached     = "attached"

	// DRA: the warning a driver reports for a claim, beside the State pill.
	KeyDeviceHealth = "devicehealth"

	// The object an event is about, which the jump to it reads: its kind as
	// the API names it, the API version it lives in, its name and the
	// namespace it sits in.
	KeyObjectKind      = "objectkind"
	KeyObjectAPI       = "objectapi"
	KeyObjectName      = "objectname"
	KeyObjectNamespace = "objectnamespace"
)

// Schema names the cells a kind's rows carry, in the order they are laid out.
// One schema is shared by every row of its kind: a row holds its values in a
// slice, not in a map naming them, which is what keeps ten thousand rows from
// costing ten thousand maps (DESIGN §6, §10.1).
type Schema struct {
	keys  []string
	index map[string]int
}

// NewSchema names the cells of a kind's rows, first to last. KeyAge is the
// first cell of every kind's rows; the rest are the kind's own columns.
func NewSchema(keys ...string) *Schema {
	index := make(map[string]int, len(keys))
	for i, key := range keys {
		index[key] = i
	}
	return &Schema{keys: keys, index: index}
}

// Keys lists the schema's cell keys, in order.
func (s *Schema) Keys() []string {
	if s == nil {
		return nil
	}
	return s.keys
}

// Row is one object as a table shows it: display values only, so a thousand
// rows cost a thousand short strings rather than a thousand clusters' worth of
// objects (DESIGN §6). The full object stays with the informer that holds it.
type Row struct {
	// Namespace is the object's namespace, empty for cluster-scoped kinds.
	Namespace string
	// Name is the object's name.
	Name string
	// Status is the object's headline state, as a status pill shows it.
	Status string
	// Created is when the object was created, or for an event when it last
	// happened: the Age column and its sort read it.
	Created time.Time
	// Paused says a workload's controller is paused, which the menu words as
	// "resume" rather than "pause". It is not a column: the status column keeps
	// saying what the workload does, and the detail panel says the rest.
	Paused bool
	// Labels carries the object's Kubernetes labels so the filter bar can
	// match key=value expressions without retaining the full API object.
	Labels map[string]string

	// schema is the kind's cell layout, shared with every row of the kind.
	schema *Schema
	// cells holds the values the schema names, in its order.
	cells []string
}

// NewRow builds a row of the kind schema describes, given the cells of that
// schema in its order.
func NewRow(schema *Schema, namespace, name, status string, created time.Time, cells ...string) Row {
	return Row{
		Namespace: namespace,
		Name:      name,
		Status:    status,
		Created:   created,
		schema:    schema,
		cells:     cells,
	}
}

// NewRowOf builds a row from values named by key, for the rows a test builds
// and the odd row whose kind has no schema of its own. It makes a schema per
// call, so a loop over many rows uses NewRow with a shared schema instead.
func NewRowOf(namespace, name, status string, created time.Time, values map[string]string) Row {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	// A stable order, so the same values always lay out the same way.
	sort.Strings(keys)
	cells := make([]string, len(keys))
	for i, key := range keys {
		cells[i] = values[key]
	}
	return NewRow(NewSchema(keys...), namespace, name, status, created, cells...)
}

// ID names the row within a list of its kind, so a table can follow it as the
// rows around it change.
func (r Row) ID() string { return r.Namespace + "/" + r.Name }

// Value returns a cell's text, empty when the row has no such column.
func (r Row) Value(key string) string {
	// The parts every kind's row has are fields, not cells: naming them twice
	// is what a row of ten thousand used to pay for.
	switch key {
	case KeyName:
		return r.Name
	case KeyNamespace:
		return r.Namespace
	case KeyStatus:
		return r.Status
	}
	if r.schema == nil {
		return ""
	}
	i, ok := r.schema.index[key]
	if !ok || i < 0 || i >= len(r.cells) {
		return ""
	}
	return r.cells[i]
}
