package app

import (
	"github.com/egoist/mygo/ui/editor"

	"github.com/xushc/kubelens/internal/kube"
)

// stateEdit is the create / YAML-edit / merge / apply partition of State.
// Embedded so s.yamlEdit, s.creating, s.applies, and the merge dialog fields
// stay promoted.
//
// Checks and writes land on applies and are drained by flushApplies (yaml.go).
type stateEdit struct {
	creating    bool
	createKind  string
	createName  string
	createNS    string
	createEdit  editor.State
	createDirty bool
	createErr   string

	yamlEdit       editor.State
	editing        bool
	yamlErr        string
	previewing     bool
	pending        kube.ApplyOptions
	pendingVerb    string
	pendingWho     string
	diff           editor.DiffState
	diffOld        string
	diffNew        string
	diffOpen       bool
	diffErr        string
	commit         bool
	conflict       bool
	applyBusy      bool
	applies        chan applyOutcome
	editBase       map[string]any
	checkLive      map[string]any
	changedOpen    bool
	changedLive    map[string]any
	changedFields  []string
	mergeOpen      bool
	mergeConflicts []kube.MergeConflict
	mergeChoice    map[string]string
	mergeErr       string
}
