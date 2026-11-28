package app

import (
	"testing"

	"github.com/xushc/kubelens/internal/kube"
)

func TestCapsOfDefaultsForWatchedKinds(t *testing.T) {
	c := capsOf(kube.KindPods)
	if c.NonWatch || !c.CanCreate || !c.CanDelete || !c.DetailEvents {
		t.Fatalf("pods caps = %+v, want watched defaults", c)
	}
}

func TestCapsOfApplications(t *testing.T) {
	c := capsOf(kindApplications)
	if !c.NonWatch || c.CanCreate || c.CanDelete || c.DetailEvents || !c.AppAggregate {
		t.Fatalf("applications caps = %+v", c)
	}
}

func TestCapsOfHelmRelease(t *testing.T) {
	c := capsOf(kindHelm)
	if !c.NonWatch || c.CanCreate || c.CanDelete || c.DetailEvents || !c.HelmRelease {
		t.Fatalf("helm release caps = %+v", c)
	}
}

func TestCapsOfNonWatchPagesKeepCreate(t *testing.T) {
	for _, name := range []string{kindHelmCharts, kindClusterOverview, kindWorkloadsOverview, kindClusterMetrics, kindPortForwards} {
		c := capsOf(name)
		if !c.NonWatch || !c.CanCreate || !c.CanDelete || !c.DetailEvents {
			t.Fatalf("%s caps = %+v, want NonWatch with create/delete/events", name, c)
		}
	}
}

func TestCapsOfEvents(t *testing.T) {
	c := capsOf(kube.KindEvents)
	if c.NonWatch || !c.CanCreate || c.CanDelete || c.DetailEvents || !c.EventList {
		t.Fatalf("events caps = %+v", c)
	}
}

func TestCatalogGroupOwnsHeading(t *testing.T) {
	if !catalogGroupOwnsHeading(kube.GroupGatewayAPI) || !catalogGroupOwnsHeading(kube.GroupDeviceResources) {
		t.Fatal("Gateway API and Device Resources should own headings")
	}
	if catalogGroupOwnsHeading("something.else") {
		t.Fatal("unknown group must not own a heading")
	}
}

func TestCatalogGroupRulesGatewayAndDRA(t *testing.T) {
	gw, ok := catalogGroupRuleOf(kube.GroupGatewayAPI)
	if !ok || !gw.ServiceRoutes || gw.DRA || gw.Icon != catalogIconNetwork || gw.After != kube.GroupNetwork {
		t.Fatalf("Gateway API rule = %+v", gw)
	}
	dra, ok := catalogGroupRuleOf(kube.GroupDeviceResources)
	if !ok || dra.ServiceRoutes || !dra.DRA || dra.Icon != catalogIconDevices || dra.After != kube.GroupStorage {
		t.Fatalf("Device Resources rule = %+v", dra)
	}
}

func TestCatalogOffersServiceRoutes(t *testing.T) {
	if catalogOffersServiceRoutes(nil) {
		t.Fatal("empty catalog must not offer routes")
	}
	kinds := []kube.Kind{
		{Name: "Services", KindName: "Service", Group: kube.GroupNetwork},
		{Name: "HTTP Routes", KindName: "HTTPRoute", Group: kube.GroupGatewayAPI},
	}
	if !catalogOffersServiceRoutes(kinds) {
		t.Fatal("HTTPRoute under Gateway API should offer Service routes")
	}
	kinds[1].Group = "other.io"
	if catalogOffersServiceRoutes(kinds) {
		t.Fatal("route kind outside a ServiceRoutes group must not count")
	}
}

func TestCatalogHasDRAKind(t *testing.T) {
	kinds := []kube.Kind{
		{Name: kube.KindResourceClaims, KindName: "ResourceClaim", Group: kube.GroupDeviceResources},
		{Name: "Widgets", KindName: "ResourceClaim", Group: "example.com"},
	}
	if !catalogHasDRAKind(kinds, "ResourceClaim") {
		t.Fatal("ResourceClaim in Device Resources should be present")
	}
	if catalogHasDRAKind(kinds, "ResourceSlice") {
		t.Fatal("missing ResourceSlice must be absent")
	}
	kinds[0].Group = "example.com"
	if catalogHasDRAKind(kinds, "ResourceClaim") {
		t.Fatal("ResourceClaim outside DRA group must not count")
	}
}

func TestDetailAPIOfDRADevices(t *testing.T) {
	if got := detailAPIOf("ResourceClaim").DRADevicesSection; got != "ALLOCATION" {
		t.Fatalf("ResourceClaim section = %q", got)
	}
	if got := detailAPIOf("ResourceSlice").DRADevicesSection; got != "DEVICES" {
		t.Fatalf("ResourceSlice section = %q", got)
	}
	if got := detailAPIOf("Pod").DRADevicesSection; got != "" {
		t.Fatalf("Pod must not register a DRA devices section, got %q", got)
	}
}

func TestOffersCreateMatchesRegistry(t *testing.T) {
	cases := []struct {
		kind string
		want bool
	}{
		{kindApplications, false},
		{kindHelm, false},
		{kube.KindPods, true},
		{kindClusterOverview, true},
		{kube.KindEvents, true},
	}
	for _, tc := range cases {
		if got := capsOf(tc.kind).CanCreate; got != tc.want {
			t.Fatalf("%s CanCreate = %v, want %v", tc.kind, got, tc.want)
		}
	}
}
