package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
	"github.com/xushc/kubelens/internal/store"
)

type fakePhase1Source struct {
	*fakeSource
	secretKV map[string]string
	cmKV     map[string]string
	taints   []model.TaintDetail
}

func (f *fakePhase1Source) SaveSecretKeyValue(_ context.Context, _, _, key, value string, remove bool) error {
	if remove {
		delete(f.secretKV, key)
	} else {
		f.secretKV[key] = value
	}
	return nil
}

func (f *fakePhase1Source) SaveConfigMapKeyValue(_ context.Context, _, _, key, value string, remove bool) error {
	if remove {
		delete(f.cmKV, key)
	} else {
		f.cmKV[key] = value
	}
	return nil
}

func (f *fakePhase1Source) SaveNodeTaints(_ context.Context, _ string, taints []model.TaintDetail) error {
	f.taints = append([]model.TaintDetail(nil), taints...)
	return nil
}

func (f *fakePhase1Source) Detail(namespace, name string) (model.Detail, bool) {
	switch f.kind {
	case kube.KindSecrets:
		entries := make([]model.SecretEntry, 0, len(f.secretKV))
		for k, v := range f.secretKV {
			entries = append(entries, model.SecretEntry{Key: k, Value: v, Size: len(v)})
		}
		return model.Detail{
			Kind:       "Secret",
			Namespace:  namespace,
			Name:       name,
			Status:     "Opaque",
			Age:        "5m",
			Created:    time.Now(),
			SecretData: entries,
		}, true
	case kube.KindConfigMaps:
		entries := make([]model.Label, 0, len(f.cmKV))
		for k, v := range f.cmKV {
			entries = append(entries, model.Label{Name: k, Value: v})
		}
		return model.Detail{
			Kind:       "ConfigMap",
			Namespace:  namespace,
			Name:       name,
			Status:     "Active",
			Age:        "5m",
			Created:    time.Now(),
			ConfigData: entries,
		}, true
	case kube.KindNodes:
		return model.Detail{
			Kind:    "Node",
			Name:    name,
			Status:  "Ready",
			Age:     "1d",
			Created: time.Now(),
			Taints:  append([]model.TaintDetail(nil), f.taints...),
		}, true
	case kube.KindIngresses:
		return model.Detail{
			Kind:      "Ingress",
			Namespace: namespace,
			Name:      name,
			Status:    "nginx",
			Age:       "1h",
			Created:   time.Now(),
			Annotations: []model.Label{
				{Name: "a", Value: "1"},
				{Name: "b", Value: "2"},
				{Name: "c", Value: "3"},
				{Name: "nginx.ingress.kubernetes.io/ssl-redirect", Value: "true"},
			},
			IngressRules: []model.IngressRuleDetail{
				{Host: "api.example.com", Path: "/v1", PathType: "Prefix", Backend: "api-svc:80", ServiceName: "api-svc"},
			},
		}, true
	}
	return f.fakeSource.Detail(namespace, name)
}

func TestSecretConfigMapDataEditAndNodeTaintsAndDetailCards(t *testing.T) {
	s, d := testState(t)
	now := time.Now()
	base := d.last()
	base.byKind = map[string][]model.Row{
		kube.KindSecrets:   {model.NewRowOf("default", "api-sec", "Opaque", now, nil)},
		kube.KindNodes:     {model.NewRowOf("", "worker-1", "Ready", now, nil)},
		kube.KindIngresses: {model.NewRowOf("default", "edge", "nginx", now, nil)},
	}
	src := &fakePhase1Source{
		fakeSource: base,
		secretKV:   map[string]string{"token": "initial-secret"},
		cmKV:       map[string]string{"mode": "dev"},
		taints:     []model.TaintDetail{{Key: "zone", Value: "gpu", Effect: "NoSchedule"}},
	}
	s.src = src
	tt := ui.NewTester(s.View, 1440, 900)

	// 1. Secret edit flow (stays masked until revealed, saves updated key value)
	s.setKind(kube.KindSecrets)
	base.sent = false
	s.flush()
	tt.Frame()
	s.openRow(0)
	tt.Frame()
	if tt.HasText("initial-secret") {
		t.Fatalf("expected secret value masked by default; texts %q", tt.Texts())
	}
	tt.Click("Edit")
	tt.Frame()
	if !s.modalOpen || s.confirm != confirmDataEdit {
		t.Fatalf("expected confirmDataEdit modal open")
	}
	s.target.DataValue = "rotated-secret"
	tt.Click("Save")
	waitState(t, s, "secret edit saved", func() bool { return !s.modalOpen && src.secretKV["token"] == "rotated-secret" })
	tt.Frame()
	if s.detail == nil || len(s.detail.SecretData) != 1 || s.detail.SecretData[0].Value != "rotated-secret" {
		t.Fatalf("expected refreshed SecretData after edit, got %+v", s.detail)
	}

	// 2. Node taints edit flow
	s.setKind(kube.KindNodes)
	base.sent = false
	s.flush()
	tt.Frame()
	s.openRow(0)
	tt.Frame()
	if !tt.HasText("zone=gpu:NoSchedule") {
		t.Fatalf("expected existing taint visible in Node detail; texts %q", tt.Texts())
	}
	tt.Click("Edit taints…")
	tt.Frame()
	s.target.TaintsText = "dedicated=ml:NoExecute"
	tt.Click("Save taints")
	waitState(t, s, "taints saved", func() bool { return !s.modalOpen && len(src.taints) == 1 && src.taints[0].Key == "dedicated" })
	tt.Frame()
	if !tt.HasText("dedicated=ml:NoExecute") {
		t.Fatalf("expected updated taint in detail view; texts %q", tt.Texts())
	}

	// 3. Ingress rules + collapsible annotations (>3 hidden until Show clicked)
	s.setKind(kube.KindIngresses)
	base.sent = false
	s.flush()
	tt.Frame()
	s.openRow(0)
	tt.Frame()
	if !tt.HasText("api.example.com/v1") {
		t.Fatalf("expected Ingress rule path visible; texts %q", tt.Texts())
	}
	if tt.HasText("nginx.ingress.kubernetes.io/ssl-redirect") {
		t.Fatalf("expected annotations (>3) collapsed initially")
	}
	tt.Click("Show")
	tt.Frame()
	if !tt.HasText("nginx.ingress.kubernetes.io/ssl-redirect") {
		t.Fatalf("expected annotations visible after Show click")
	}
}

func TestPerClusterSettingsPrometheusNamespacesAndAlias(t *testing.T) {
	s, d := testState(t)
	var saved store.Config
	s.saver = func(cfg store.Config) { saved = cfg }
	s.prometheus = "http://global-prom:9090"
	s.syncPrometheusClient()

	// Configure prod cluster prefs via Cluster Settings modal.
	s.openClusterPrefs("prod")
	if !s.clusterPrefsOpen {
		t.Fatalf("expected cluster prefs modal open")
	}
	s.clusterPrefsDraft.alias = "Prod Core"
	s.clusterPrefsDraft.prometheusURL = "http://prod-prom:9090"
	s.clusterPrefsDraft.defaultNamespace = "payments"
	s.clusterPrefsDraft.accessibleNamespaces = "payments, checkout"
	s.saveClusterPrefs()

	if s.clusterDisplayName("prod") != "Prod Core" {
		t.Fatalf("expected cluster alias Prod Core, got %q", s.clusterDisplayName("prod"))
	}
	if saved.ClusterPrefs["prod"].PrometheusURL != "http://prod-prom:9090" {
		t.Fatalf("expected ClusterPrefs persisted, got %+v", saved.ClusterPrefs)
	}

	// Connect to prod: Prometheus override, DefaultNamespace, and AccessibleNamespaces apply.
	d.err = nil
	s.connect("prod")
	waitState(t, s, "prod live", func() bool { return s.phase == phaseLive && s.active == "prod" })
	if got := s.effectivePrometheusURL(); got != "http://prod-prom:9090" {
		t.Fatalf("effectivePrometheusURL = %q, want http://prod-prom:9090", got)
	}
	if s.nsValue != "payments" {
		t.Fatalf("expected default namespace payments, got %q", s.nsValue)
	}
	if !strings.Contains(strings.Join(s.nsOptions, ","), "checkout") {
		t.Fatalf("expected accessible namespace checkout in nsOptions, got %v", s.nsOptions)
	}
}
