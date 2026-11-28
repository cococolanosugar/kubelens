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

// catalogIconID names a sidebar group glyph in icons.go (not a file path).
const (
	catalogIconNetwork = "network"
	catalogIconDevices = "devices"
)

// catalogGroupRule places a dynamic API group as its own catalog heading and
// declares static UI contributions for that group. Async work (Service route
// listings, DRA claim/slice ticks) stays in gateway.go / dra.go — register
// only metadata and capability flags here.
type catalogGroupRule struct {
	Name  string
	After string // insert immediately after this group name when both exist
	Icon  string // catalogIcon* key; empty keeps the icons.go default switch

	// ServiceRoutes: Service detail may offer a Routes tab when the catalog
	// includes a Gateway API route kind from this group.
	ServiceRoutes bool
	// DRA: Device Resources kinds (ResourceClaim, ResourceSlice, …) live here;
	// presence checks for ticks and detail sections use this flag.
	DRA bool
}

// catalogGroupRules is the GroupOrder + static domain registry. Gateway API
// sits beside Network; Device Resources beside Storage. Own headings are
// implied: these groups are never folded under Custom Resources.
var catalogGroupRules = []catalogGroupRule{
	{
		Name: kube.GroupGatewayAPI, After: kube.GroupNetwork,
		Icon: catalogIconNetwork, ServiceRoutes: true,
	},
	{
		Name: kube.GroupDeviceResources, After: kube.GroupStorage,
		Icon: catalogIconDevices, DRA: true,
	},
}

func catalogGroupRuleOf(group string) (catalogGroupRule, bool) {
	for _, rule := range catalogGroupRules {
		if rule.Name == group {
			return rule, true
		}
	}
	return catalogGroupRule{}, false
}

func catalogGroupOwnsHeading(group string) bool {
	_, ok := catalogGroupRuleOf(group)
	return ok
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

// catalogOffersServiceRoutes reports whether any catalog kind is a Gateway API
// route that can target a Service (drives the Service detail Routes tab).
func catalogOffersServiceRoutes(kinds []kube.Kind) bool {
	for _, kind := range kinds {
		rule, ok := catalogGroupRuleOf(kind.Group)
		if ok && rule.ServiceRoutes && kube.IsGatewayRoute(kind.KindName) {
			return true
		}
	}
	return false
}

// catalogHasDRAKind reports whether the catalog includes a Device Resources
// kind with the given API kind name (e.g. ResourceClaim).
func catalogHasDRAKind(kinds []kube.Kind, apiKind string) bool {
	for _, kind := range kinds {
		rule, ok := catalogGroupRuleOf(kind.Group)
		if ok && rule.DRA && kind.KindName == apiKind {
			return true
		}
	}
	return false
}

// detailAPIKind declares static detail-panel sections for an API KindName
// (the object's Kind field, not the sidebar plural). Tick hooks stay out.
type detailAPIKind struct {
	DRADevicesSection string // Overview heading when Detail.DRADevices is drawn
}

var detailAPIKindByName = map[string]detailAPIKind{
	"ResourceClaim": {DRADevicesSection: "ALLOCATION"},
	"ResourceSlice": {DRADevicesSection: "DEVICES"},
}

func detailAPIOf(apiKind string) detailAPIKind {
	return detailAPIKindByName[apiKind]
}
