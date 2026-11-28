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
