package app

import "github.com/xushc/kubelens/internal/kube"

// kindCapabilities declares static catalog / table / detail behavior for a
// sidebar kind name. Unknown kinds get defaultCaps (normal watched API objects).
//
// Keep this to metadata and capability flags — do not register async tick
// hooks here (Gateway routes / DRA stay as explicit domain ticks).
type kindCapabilities struct {
	NonWatch     bool // no informer; page fills rows itself (Helm, Overview, …)
	CanCreate    bool // Create… template dialog
	CanDelete    bool // single-object and batch delete
	DetailEvents bool // Events section on the detail drawer
	AppAggregate bool // Applications aggregate page
	HelmRelease  bool // Helm releases page
	EventList    bool // Events kind list (no batch delete of "events" as objects)
}

func defaultCaps() kindCapabilities {
	return kindCapabilities{
		CanCreate:    true,
		CanDelete:    true,
		DetailEvents: true,
	}
}

// nonWatchPage is a sidebar page with no informer that still offers Create
// like a normal table (Charts, Overviews, …).
func nonWatchPage() kindCapabilities {
	c := defaultCaps()
	c.NonWatch = true
	return c
}

// kindCapabilityByName is the registry for special catalog kinds. Built-ins
// that behave like normal API objects are omitted and use defaultCaps.
var kindCapabilityByName = map[string]kindCapabilities{
	// CanCreate / CanDelete / DetailEvents match the pre-registry guards:
	// only Applications and Helm Releases suppressed Create; Events joined
	// them for batch delete and the detail Events section.
	kindApplications: {
		NonWatch: true, CanCreate: false, CanDelete: false, DetailEvents: false, AppAggregate: true,
	},
	kindHelm: {
		NonWatch: true, CanCreate: false, CanDelete: false, DetailEvents: false, HelmRelease: true,
	},
	kindHelmCharts:        nonWatchPage(),
	kindClusterOverview:   nonWatchPage(),
	kindWorkloadsOverview: nonWatchPage(),
	kindClusterMetrics:    nonWatchPage(),
	kindPortForwards:      nonWatchPage(),
	kube.KindEvents: {
		CanCreate: true, CanDelete: false, DetailEvents: false, EventList: true,
	},
}

// capsOf returns capabilities for a sidebar kind name.
func capsOf(kind string) kindCapabilities {
	if c, ok := kindCapabilityByName[kind]; ok {
		return c
	}
	return defaultCaps()
}

func isNonWatchKind(name string) bool {
	return capsOf(name).NonWatch
}

// catalogGroupRule places a dynamic API group as its own catalog heading.
type catalogGroupRule struct {
	Name  string
	After string // insert immediately after this group name when both exist
}

// catalogGroupRules is the GroupOrder registry. Gateway API sits beside
// Network; Device Resources beside Storage. Own headings are implied: these
// groups are never folded under Custom Resources (see catalogDynamic).
var catalogGroupRules = []catalogGroupRule{
	{Name: kube.GroupGatewayAPI, After: kube.GroupNetwork},
	{Name: kube.GroupDeviceResources, After: kube.GroupStorage},
}

func catalogGroupOwnsHeading(group string) bool {
	for _, rule := range catalogGroupRules {
		if rule.Name == group {
			return true
		}
	}
	return false
}

// catalogDynamic reports whether a kind is filed under Custom Resources.
func catalogDynamic(kind kube.Kind) bool {
	return kind.Dynamic && !catalogGroupOwnsHeading(kind.Group)
}

// applyCatalogGroupOrder moves registered groups to sit after their anchors.
func applyCatalogGroupOrder(groups []kindGroup) []kindGroup {
	for _, rule := range catalogGroupRules {
		groups = placeGroupAfter(groups, rule.Name, rule.After)
	}
	return groups
}
