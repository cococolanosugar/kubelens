// Package model holds the plain structures the data layer and the view layer
// share: table rows and the details behind them. It depends on no UI
// framework and on no client of its own, so both sides can be tested alone.
package model

import "time"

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

	// The object an event is about, which the jump to it reads: its kind as
	// the API names it, the API version it lives in, its name and the
	// namespace it sits in.
	KeyObjectKind      = "objectkind"
	KeyObjectAPI       = "objectapi"
	KeyObjectName      = "objectname"
	KeyObjectNamespace = "objectnamespace"
)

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
	// Values holds the cell text by column key.
	Values map[string]string
	// Created is when the object was created, or for an event when it last
	// happened: the Age column and its sort read it.
	Created time.Time
}

// ID names the row within a list of its kind, so a table can follow it as the
// rows around it change.
func (r Row) ID() string { return r.Namespace + "/" + r.Name }

// Value returns a cell's text, empty when the row has no such column.
func (r Row) Value(key string) string { return r.Values[key] }
