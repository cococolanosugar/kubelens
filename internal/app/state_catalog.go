package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/xushc/kubelens/internal/kube"
)

// discoveredKinds is what a cluster answered when asked which resource kinds of
// its own it serves.
type discoveredKinds struct {
	gen   int
	kinds []kube.Kind
	err   string
}

// kindGroup is one heading of the sidebar's catalog, with the kinds under it.
// direct marks top-level items (e.g. Overview, Nodes, Namespaces, Events) shown
// directly without a collapsible heading; dynamic marks CRD API groups grouped
// under Custom Resources at the bottom.
type kindGroup struct {
	name    string
	direct  bool
	dynamic bool
	kinds   []kube.Kind
	idx     int // the chosen kind of the group, -1 for none
	last    int // the choice last acted on
	list    ui.ListState
}

// stateCatalog is the resource-catalog partition of State: shipped and
// discovered kinds, folded headings, and the sidebar search. It is embedded,
// so the fields stay promoted (s.kinds, s.groups, s.expanded, and the rest).
type stateCatalog struct {
	kinds  []kube.Kind
	groups []kindGroup

	// expanded is the catalog headings a person opened, by name. A heading
	// left out starts folded, so the sidebar is a list of groups rather than
	// of every kind the cluster has (settings.go keeps them).
	expanded map[string]bool

	// Sidebar catalog search box state.
	catalogSearchOpen bool
	catalogQuery      string

	// focusCatalog asks the next frame to put the keyboard in the catalog,
	// which Ctrl+T sets. catalogWalk opens every catalog heading while the
	// keyboard walks it, without touching what a person folded.
	focusCatalog bool
	catalogWalk  bool

	// discovered carries kinds a cluster reported apart from the dial result.
	// Kinds learned while dialing are installed in applyDial; this channel is
	// drained by flushCatalog.
	discovered chan discoveredKinds
}

// initKinds builds the sidebar's catalog and shows the first kind, pods. The Helm
// releases close the catalog: they are the cluster's too, and reach their rows
// through helm rather than through a watch.
func (s *State) initKinds() {
	s.kinds = shippedKinds()
	s.groups = kindGroups(s.kinds)
	s.kind = ""
	s.setKind(kube.KindPods)
}

// shippedKinds is the catalog Kubelens itself knows, in Lens 2024 sidebar order,
// before dynamic CRD kinds are discovered from the cluster.
func shippedKinds() []kube.Kind {
	all := kube.Kinds()
	out := make([]kube.Kind, 0, len(all)+7)
	out = append(out, clusterOverviewKind(), applicationsKind(), clusterMetricsKind())
	insertedWorkloads := false
	insertedHelm := false
	insertedPortForwards := false
	for _, k := range all {
		if !insertedWorkloads && k.Group == kube.GroupWorkloads {
			out = append(out, workloadsOverviewKind())
			insertedWorkloads = true
		}
		if !insertedPortForwards && k.Group == kube.GroupStorage {
			out = append(out, portForwardsKind())
			insertedPortForwards = true
		}
		if !insertedHelm && k.Group == kube.GroupAccess {
			out = append(out, helmChartsKind(), helmKind())
			insertedHelm = true
		}
		out = append(out, k)
	}
	if !insertedPortForwards {
		out = append(out, portForwardsKind())
	}
	if !insertedHelm {
		out = append(out, helmChartsKind(), helmKind())
	}
	return out
}

func isNonWatchKind(name string) bool {
	switch name {
	case kindHelm, kindHelmCharts, kindClusterOverview, kindWorkloadsOverview, kindClusterMetrics, kindPortForwards, kindApplications:
		return true
	default:
		return false
	}
}

// kindGroups lists the catalog in Lens 2024 sidebar order: contiguous
// top-level direct cluster items (Overview/Nodes at the top, Namespaces/Events
// below Storage) appear without collapsible headings, while collapsible headings
// merge by group name so each heading appears once.
func kindGroups(kinds []kube.Kind) []kindGroup {
	groups := make([]kindGroup, 0, 10)
	at := make(map[string]int, 8)
	for _, kind := range kinds {
		if kind.Group == kube.GroupCluster {
			if n := len(groups); n > 0 && groups[n-1].direct {
				groups[n-1].kinds = append(groups[n-1].kinds, kind)
				continue
			}
			groups = append(groups, kindGroup{name: kind.Group, direct: true, idx: -1, last: -1, kinds: []kube.Kind{kind}})
			continue
		}
		if i, ok := at[kind.Group]; ok {
			groups[i].kinds = append(groups[i].kinds, kind)
			if catalogDynamic(kind) {
				groups[i].dynamic = true
			}
			continue
		}
		at[kind.Group] = len(groups)
		groups = append(groups, kindGroup{name: kind.Group, dynamic: catalogDynamic(kind), idx: -1, last: -1, kinds: []kube.Kind{kind}})
	}
	// Gateway API sits beside Network, and Device Resources beside Storage.
	// The pointer into each group's selection is taken after the move, so it
	// addresses the group where the sidebar actually draws it.
	groups = placeGroupAfter(groups, kube.GroupGatewayAPI, kube.GroupNetwork)
	groups = placeGroupAfter(groups, kube.GroupDeviceResources, kube.GroupStorage)
	for i := range groups {
		groups[i].list.Selected = &groups[i].idx
	}
	return groups
}

// catalogDynamic reports whether a kind is filed under Custom Resources.
// Gateway API and Device Resources are dynamic objects, but Lens gives each
// its own heading.
func catalogDynamic(kind kube.Kind) bool {
	return kind.Dynamic && kind.Group != kube.GroupGatewayAPI && kind.Group != kube.GroupDeviceResources
}

// placeGroupAfter moves the group named name to sit immediately after the
// group named after. A missing group leaves the catalog as it is.
func placeGroupAfter(groups []kindGroup, name, after string) []kindGroup {
	idx := -1
	for i, group := range groups {
		if group.name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return groups
	}
	moved := groups[idx]
	groups = append(groups[:idx], groups[idx+1:]...)
	at := len(groups)
	for i, group := range groups {
		if group.name == after {
			at = i + 1
			break
		}
	}
	groups = append(groups, kindGroup{})
	copy(groups[at+1:], groups[at:])
	groups[at] = moved
	return groups
}

// markKindChosen leaves one kind of the catalog chosen, the one shown.
func (s *State) markKindChosen(name string) {
	for i := range s.groups {
		group := &s.groups[i]
		group.idx = -1
		for j, kind := range group.kinds {
			if kind.Name == name {
				group.idx = j
			}
		}
		group.last = group.idx
	}
}

// kindInfo finds a kind by name.
func (s *State) kindInfo(name string) (kube.Kind, bool) {
	for _, kind := range s.kinds {
		if kind.Name == name {
			return kind, true
		}
	}
	return kube.Kind{}, false
}

// resourceOf is where the API serves a kind of the catalog: the connection
// knows the kinds its cluster defines, and the shipped ones are in the package
// table a test can read without a cluster.
func (s *State) resourceOf(name string) (schema.GroupVersionResource, bool) {
	if src, ok := s.src.(interface {
		Resource(string) (schema.GroupVersionResource, bool)
	}); ok {
		if resource, found := src.Resource(name); found {
			return resource, true
		}
	}
	return kube.KindResource(name)
}

// kindShown is the kind the table shows now.
func (s *State) kindShown() kube.Kind {
	kind, _ := s.kindInfo(s.kind)
	return kind
}

func (s *State) addKinds(kinds []kube.Kind) {
	added := 0
	for _, kind := range kinds {
		if _, ok := s.kindInfo(kind.Name); ok {
			continue
		}
		s.kinds = append(s.kinds, kind)
		added++
		hidden := s.hiddenFor(kind.Name)
		for _, column := range kind.Columns {
			if column.Priority > 0 {
				hidden[column.Key()] = true
			}
		}
		s.hiddenGen++
	}
	if added == 0 {
		return
	}
	s.groups = kindGroups(s.kinds)
	s.markKindChosen(s.kind)
	s.status = fmt.Sprintf("found %d more resource kinds", added)
}

// flushCatalog drains discovery answers that arrived apart from the dial.
// Kinds learned while dialing are installed in applyDial, in the same place
// they were before this split; this drain is the catalog's own channel so that
// work is not inlined in State.flush.
func (s *State) flushCatalog() {
	if s.discovered == nil {
		return
	}
	for drained := false; !drained; {
		select {
		case found := <-s.discovered:
			s.applyDiscovered(found)
		default:
			drained = true
		}
	}
}

// applyDiscovered installs kinds from a discovery answer for the connection
// the window is still on. A stale generation is the cluster the user already
// left, same as a stale dial.
func (s *State) applyDiscovered(found discoveredKinds) {
	if found.gen != s.gen {
		return
	}
	s.addKinds(found.kinds)
}
