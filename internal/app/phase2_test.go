package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

type fakeHelmInspect struct {
	*fakeHelm
	notes       string
	manifest    string
	chartValues string
	readme      string
}

func (f *fakeHelmInspect) Manifest(context.Context, string, string) (string, error) {
	return f.manifest, nil
}

func (f *fakeHelmInspect) Notes(context.Context, string, string) (string, error) {
	return f.notes, nil
}

func (f *fakeHelmInspect) ShowValues(context.Context, string, string) (string, error) {
	return f.chartValues, nil
}

func (f *fakeHelmInspect) ShowReadme(context.Context, string, string) (string, error) {
	return f.readme, nil
}

func TestHelmInspectManifestNotesValuesDiffAndInstallPreview(t *testing.T) {
	s, _ := testState(t)
	now := time.Now()
	base := &fakeHelm{
		releases: []helm.Release{{
			Name: "web", Namespace: "default", Revision: 2, Updated: now, Status: "deployed", Chart: "web-1.2.0",
		}},
		values: map[string]string{"default/web": "replicas: 2\ncolor: blue\n"},
		repos:  []helm.Repo{{Name: "bitnami", URL: "https://charts.bitnami.com/bitnami"}},
		charts: map[string][]helm.ChartEntry{
			"bitnami":       {{Chart: "bitnami/nginx", Version: "18.0.0", AppVersion: "1.27.0", Description: "NGINX"}},
			"bitnami/nginx": {{Chart: "bitnami/nginx", Version: "18.0.0", AppVersion: "1.27.0"}},
		},
	}
	inspect := &fakeHelmInspect{
		fakeHelm:    base,
		notes:       "Visit http://web.default.svc.cluster.local",
		manifest:    "apiVersion: v1\nkind: Service\nmetadata:\n  name: web-svc\n  namespace: default\n---\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web-deploy\n  namespace: default\n",
		chartValues: "replicaCount: 3\nimage:\n  tag: latest\n",
		readme:      "# NGINX Helm Chart\nDeploys NGINX safely.",
	}
	s.helm = inspect
	s.helmReposReady, s.helmRepos = true, base.repos
	s.helmReady, s.helmReleases, s.helmListedFor, s.helmAt = true, base.releases, "", time.Now()

	tt := ui.NewTester(s.View, 1440, 900)
	s.setKind(kindHelm)
	tt.Frame()
	s.openRow(0)
	waitState(t, s, "helm manifest and notes loaded", func() bool {
		return s.detail != nil && s.detail.ReleaseNotes != "" && len(s.detail.Links) == 2
	})
	tt.Frame()
	if !tt.HasText("Visit http://web.default.svc.cluster.local") {
		t.Fatalf("expected Helm Release Notes rendered; texts %q", tt.Texts())
	}
	if !tt.HasText("web-svc") || !tt.HasText("Manifest") {
		t.Fatalf("expected rendered manifest resource links and Manifest tab; texts %q", tt.Texts())
	}

	// Open Upgrade page and toggle Diff values
	s.openUpgrade(base.releases[0])
	s.upgradeValues.Buffer.Reset("replicas: 4\ncolor: green\n")
	tt.Frame()
	tt.Click("Diff values")
	tt.Frame()
	if !s.upgradeDiffOpen || !tt.HasText("Values diff (left: current release, right: edited)") {
		t.Fatalf("expected upgrade Values diff open; texts %q", tt.Texts())
	}
	s.closeUpgrade()

	// Open Install page and load chart default values + README preview
	s.openInstallFromChart("bitnami", "nginx", "18.0.0")
	tt.Frame()
	s.loadInstallChartDefaults()
	waitState(t, s, "default chart values loaded", func() bool {
		return strings.Contains(s.installValuesNow(), "replicaCount: 3")
	})
	s.loadInstallChartReadme()
	waitState(t, s, "chart readme loaded", func() bool {
		return strings.Contains(s.installReadme, "# NGINX Helm Chart")
	})
}

func TestGlobalObjectSearchInPaletteAndStandardKinds(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	base := d.last()
	base.byKind = map[string][]model.Row{
		kube.KindPods: {
			model.NewRowOf("payments", "checkout-api-8f7b", "Running", now, nil),
		},
		kube.KindIngressClasses: {
			model.NewRowOf("", "nginx-external", "Default", now, nil),
		},
	}
	s.src = base
	s.openView(kube.KindPods, allNamespaces)
	base.sent = false
	s.flush()

	// Verify IngressClasses appears in Catalog and opens without error.
	if _, ok := s.kindInfo(kube.KindIngressClasses); !ok {
		t.Fatalf("expected %s registered in catalog", kube.KindIngressClasses)
	}
	s.openView(kube.KindIngressClasses, allNamespaces)
	base.sent = false
	s.flush()

	// Switch back or search cached Pods tab row via Ctrl+K global object search.
	s.openPalette()
	s.paletteQuery = "checkout-api"
	matches := s.paletteMatches()
	if len(matches) == 0 || matches[0].title != "checkout-api-8f7b" {
		t.Fatalf("expected global object search match for checkout-api-8f7b, got %+v", matches)
	}
}
