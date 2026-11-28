package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

func appRow(ns, name, status string, created time.Time, labels map[string]string) model.Row {
	row := model.NewRowOf(ns, name, status, created, map[string]string{model.KeyAge: "1h"})
	row.Labels = labels
	row.Created = created
	return row
}

func TestDiscoverApplicationsGroupsByInstance(t *testing.T) {
	now := time.Now()
	helmLabels := map[string]string{
		labelAppName:     "wordpress",
		labelAppInstance: "wordpress",
		labelAppVersion:  "6.4.2",
		labelManagedBy:   "Helm",
	}
	labelOnly := map[string]string{
		labelAppName:    "billing",
		labelAppVersion: "1.2.0",
	}
	byKind := map[string][]model.Row{
		kube.KindDeployments: {
			appRow("shop", "web", "Available", now.Add(-2*time.Hour), helmLabels),
			appRow("shop", "billing", "Available", now.Add(-time.Hour), labelOnly),
		},
		kube.KindPods: {
			appRow("shop", "web-a", "Running", now.Add(-time.Hour), helmLabels),
			appRow("shop", "web-b", "CrashLoopBackOff", now.Add(-time.Minute), helmLabels),
			appRow("shop", "billing-0", "Running", now.Add(-time.Hour), labelOnly),
			appRow("shop", "bare", "Running", now.Add(-time.Hour), map[string]string{"app": "bare"}),
		},
		kube.KindServices: {
			appRow("shop", "web", "ClusterIP", now.Add(-2*time.Hour), helmLabels),
		},
	}
	got := discoverApplications(byKind, "", nil)
	if len(got) != 2 {
		t.Fatalf("applications = %d, want 2 (private app= is not an instance): %+v", len(got), got)
	}
	wp, bill := got[0], got[1]
	if wp.Instance != "billing" || wp.Namespace != "shop" {
		// Sorted by instance name: billing then wordpress.
		t.Fatalf("first instance = %s/%s, want shop/billing", wp.Namespace, wp.Instance)
	}
	if bill.Instance != "wordpress" || bill.ManagedBy != "Helm" || bill.Version != "6.4.2" {
		t.Fatalf("wordpress = %+v", bill)
	}
	if bill.Status != "Failed" || bill.Health != "1/2 pods · 1/1 workloads" {
		t.Fatalf("wordpress health = %s %q", bill.Status, bill.Health)
	}
	if wp.ManagedBy != "Labels" || wp.Status != "Running" || wp.AppName != "billing" {
		t.Fatalf("billing = %+v", wp)
	}
	var kinds []string
	for _, member := range bill.Members {
		kinds = append(kinds, member.APIKind+"/"+member.Name)
	}
	want := []string{"Deployment/web", "Pod/web-a", "Pod/web-b", "Service/web"}
	if len(kinds) != len(want) {
		t.Fatalf("members %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("members %v, want %v", kinds, want)
		}
	}
	onlyShop := discoverApplications(byKind, "other", nil)
	if len(onlyShop) != 0 {
		t.Fatalf("namespace filter kept %d", len(onlyShop))
	}
}

func TestHelmReleaseWithoutLabelsIsAnApplication(t *testing.T) {
	got := discoverApplications(nil, "", []helm.Release{{
		Name:       "redis",
		Namespace:  "data",
		Status:     "deployed",
		AppVersion: "7.2.0",
		Updated:    time.Now().Add(-time.Hour),
	}})
	if len(got) != 1 {
		t.Fatalf("got %d apps, want the helm release", len(got))
	}
	if got[0].Instance != "redis" || got[0].ManagedBy != "Helm" || got[0].Status != "Running" || got[0].Version != "7.2.0" {
		t.Fatalf("release app = %+v", got[0])
	}
	if got[0].Health != "no workloads in cache" {
		t.Fatalf("health %q", got[0].Health)
	}
}

func TestApplicationsCatalogEntryAndEmptyState(t *testing.T) {
	s, _ := testState(t)
	if len(s.groups) == 0 || !s.groups[0].direct {
		t.Fatal("catalog has no direct cluster items")
	}
	names := make([]string, 0, len(s.groups[0].kinds))
	for _, kind := range s.groups[0].kinds {
		names = append(names, kind.Name)
	}
	if len(names) < 2 || names[0] != kindClusterOverview || names[1] != kindApplications {
		t.Fatalf("top of the navigator = %v, want Overview then Applications", names)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("Applications") {
		t.Fatalf("catalog does not show Applications; texts %q", tt.Texts())
	}
	if err := tt.Click("Applications"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.kind != kindApplications {
		t.Fatalf("click opened %q, want Applications", s.kind)
	}
	if !tt.HasText("No applications here") || !tt.HasText("app.kubernetes.io/instance") {
		t.Fatalf("empty applications page missing the explanation; texts %q", tt.Texts())
	}
	// The dock tray always offers "+ Create" for raw YAML. The page itself
	// does not: an application is a group, not a template kind.
	if s.offersCreate() || tt.HasText("Make a new object from a template") {
		t.Errorf("applications offers a resource template; texts %q", tt.Texts())
	}
}

func TestApplicationsPageListsInstancesAndDrillsIn(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	labels := map[string]string{
		labelAppName:     "shop",
		labelAppInstance: "shop",
		labelAppVersion:  "2.0.0",
		labelManagedBy:   "Helm",
	}
	src := d.last()
	src.byKind = map[string][]model.Row{
		kube.KindDeployments: {
			appRow("default", "web", "Available", now.Add(-time.Hour), labels),
		},
		kube.KindPods: {
			appRow("default", "web-0", "Running", now.Add(-time.Minute), labels),
		},
	}
	s.openView(kindApplications, allNamespaces)
	s.flush()
	if s.kind != kindApplications {
		t.Fatalf("kind %q", s.kind)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"shop", "Helm", "2.0.0", "Running", "1/1 pods · 1/1 workloads"} {
		if !tt.HasText(want) {
			t.Errorf("applications table missing %q; texts %q", want, tt.Texts())
		}
	}
	s.openRow(0)
	tt = ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"RELATED WORKLOADS", "Deployment", "web", "Pod", "web-0", "Prometheus not configured"} {
		if !tt.HasText(want) {
			t.Errorf("application detail missing %q; texts %q", want, tt.Texts())
		}
	}
	if tt.HasText("YAML") {
		t.Errorf("application detail offers a YAML tab; texts %q", tt.Texts())
	}
	if err := tt.Click("web"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.kind != kube.KindDeployments {
		t.Fatalf("drilling into the deployment opened %q", s.kind)
	}
	if s.pendingSelect != "default/web" {
		t.Fatalf("pending select %q, want default/web", s.pendingSelect)
	}
}

func TestApplicationsNamespaceFilterAndLanguages(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	src := d.last()
	src.byKind = map[string][]model.Row{
		kube.KindDeployments: {
			appRow("default", "web", "Available", now, map[string]string{labelAppInstance: "web"}),
			appRow("kube-system", "dns", "Available", now, map[string]string{labelAppInstance: "dns"}),
		},
	}
	s.openView(kindApplications, "default")
	s.flush()
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("web") {
		t.Fatalf("default namespace hid its application; texts %q", tt.Texts())
	}
	if tt.HasText("dns") {
		t.Fatalf("namespace filter still shows kube-system; texts %q", tt.Texts())
	}

	s.lang = langZH
	s.followSystem = false
	s.themeChoice = themePaper
	tt = ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("应用") {
		t.Fatalf("zh-CN catalog label missing; texts %q", tt.Texts())
	}
	s.themeChoice = themeGraphite
	tt = ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("应用") {
		t.Fatalf("dark theme did not draw Applications; texts %q", tt.Texts())
	}
	if s.tr("Applications") != "应用" {
		t.Fatalf("tr(Applications) = %q", s.tr("Applications"))
	}
	s.lang = langTW
	if s.tr("Applications") != "應用" {
		t.Fatalf("zh-TW Applications = %q", s.tr("Applications"))
	}
}

func TestApplicationsExplainsAListThatNeverSyncs(t *testing.T) {
	s, d := testState(t)
	s.src = &unsyncedSource{fakeSource: d.last()}
	s.connectedAt = time.Now().Add(-6 * time.Second)
	s.openView(kindApplications, allNamespaces)
	s.flush()
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("The cluster has not listed workloads") {
		t.Fatalf("RBAC empty state missing; texts %q", tt.Texts())
	}
	if tt.HasText("No applications here") {
		t.Fatalf("a refused list was described as an empty cluster; texts %q", tt.Texts())
	}
	s.connectedAt = time.Now()
	tt = ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("Loading applications…") {
		t.Fatalf("a fresh list should still be loading; texts %q", tt.Texts())
	}
}

func TestApplicationsAreNotDeletedAsObjects(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	d.last().byKind = map[string][]model.Row{
		kube.KindDeployments: {
			appRow("default", "web", "Available", now, map[string]string{labelAppInstance: "web"}),
			appRow("default", "api", "Available", now, map[string]string{labelAppInstance: "api"}),
		},
	}
	s.openView(kindApplications, allNamespaces)
	s.flush()
	if len(s.shown) != 2 {
		t.Fatalf("shown %d applications, want 2", len(s.shown))
	}
	s.chooseRowsForTest(0, 1)
	tt := ui.NewTester(s.View, 1440, 900)
	if !tt.HasText("2 chosen") {
		t.Fatalf("the selection bar did not open; texts %q", tt.Texts())
	}
	if tt.HasText("Delete…") {
		t.Fatalf("a selection of applications offers Delete; texts %q", tt.Texts())
	}
	s.askDeleteChosen()
	if s.modalOpen {
		t.Fatal("batch delete opened for applications")
	}
	s.openRow(0)
	s.askDelete()
	if s.modalOpen {
		t.Fatal("delete opened for an application instance")
	}
}
