package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
	"github.com/xushc/kubelens/internal/model"
	"github.com/xushc/kubelens/internal/store"
)

// The settings page and the welcome page, opened and answered the way a person
// does, over the window a test builds.

// promServer answers like a Prometheus: a matrix of one sample, or the error it
// is told to.
func promServer(t *testing.T, errBody string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/query_range") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if errBody != "" {
			w.Write([]byte(errBody))
			return
		}
		w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1700000000,"1"]]}]}}`))
	}))
}

// waitPromTest flushes what the background brought until the page stopped
// asking.
func waitPromTest(t *testing.T, s *State) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if !s.promTesting && (s.promTestMsg != "" || s.settingsErr != "") {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the page is still asking: testing %v, message %q", s.promTesting, s.promTestMsg)
}

// TestSettingsPageShowsWhatItConfigures opens the page with the keys, as a
// person would, and checks it says where the metrics read from and where the
// window keeps its state.
func TestSettingsPageShowsWhatItConfigures(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	if !s.settingsOpen {
		t.Fatalf("Ctrl+, did not open the page; status %q", s.status)
	}
	for _, want := range []string{"Settings", "Prometheus address", "Test connection", "Save", "KEYS", "CLUSTER", "Version"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
	// The page names the context and the namespace of the tab shown.
	if !tt.HasText(s.namespaceLabel()) {
		t.Errorf("the page does not name the namespace; texts %q", tt.Texts())
	}
}

// TestSavingThePrometheusKeepsIt types an address and saves it: the window
// reads metrics from it, and hands it to the store.
func TestSavingThePrometheusKeepsIt(t *testing.T) {
	s, _ := testState(t)
	var saved []string
	s.saver = func(cfg store.Config) { saved = append(saved, cfg.PrometheusURL) }
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	if err := tt.Click("Prometheus address"); err != nil {
		t.Fatal(err)
	}
	tt.Type("http://prom.example:9090")
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.prometheus != "http://prom.example:9090" {
		t.Errorf("prometheus %q, want what was typed and saved", s.prometheus)
	}
	if s.prom.Address() != "http://prom.example:9090" {
		t.Errorf("the metrics client reads %q", s.prom.Address())
	}
	if len(saved) == 0 || saved[len(saved)-1] != "http://prom.example:9090" {
		t.Errorf("the store was handed %v, want the address", saved)
	}
}

// TestClosingThePageKeepsNoDraft leaves the page without saving: what was typed
// is dropped, and the next open starts from what the window reads.
func TestClosingThePageKeepsNoDraft(t *testing.T) {
	s, _ := testState(t)
	s.prometheus = "http://kept.example:9090"
	s.prom = metrics.New("http://kept.example:9090")
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	if s.settingsProm != "http://kept.example:9090" {
		t.Errorf("the page starts on %q, want what the window reads", s.settingsProm)
	}
	s.settingsProm = "http://typed.example:9090"
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.settingsOpen {
		t.Fatal("Close left the page open")
	}
	if s.prometheus != "http://kept.example:9090" {
		t.Errorf("prometheus %q, want the saved one: closing keeps no draft", s.prometheus)
	}

	// Reopening starts from the saved address, not the dropped draft.
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	if s.settingsProm != "http://kept.example:9090" {
		t.Errorf("the page reopens on %q, want the saved address", s.settingsProm)
	}
}

// TestTestingThePrometheusSaysItAnswers asks a Prometheus that speaks the
// protocol: the page says so, and keeps it off the window until Save.
func TestTestingThePrometheusSaysItAnswers(t *testing.T) {
	server := promServer(t, "")
	defer server.Close()

	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	s.settingsProm = server.URL
	if err := tt.Click("Test connection"); err != nil {
		t.Fatal(err)
	}
	waitPromTest(t, s)
	if !s.promTestOK {
		t.Fatalf("the page says %q, want it to accept %s", s.promTestMsg, server.URL)
	}
	if s.prometheus != "" {
		t.Errorf("testing saved %q: only Save keeps the address", s.prometheus)
	}
}

// TestTestingThePrometheusShowsTheRefusal shows what a Prometheus says when it
// refuses the query, not a page that went quiet.
func TestTestingThePrometheusShowsTheRefusal(t *testing.T) {
	server := promServer(t, `{"status":"error","errorType":"bad_data","error":"something broke"}`)
	defer server.Close()

	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	s.settingsProm = server.URL
	if err := tt.Click("Test connection"); err != nil {
		t.Fatal(err)
	}
	waitPromTest(t, s)
	if s.promTestOK {
		t.Fatal("the page accepted a Prometheus that refused the query")
	}
	if !strings.Contains(s.promTestMsg, "something broke") {
		t.Errorf("the page says %q, want the Prometheus' own words", s.promTestMsg)
	}
	tt.Frame()
	if !tt.HasText(s.promTestMsg) {
		t.Errorf("the refusal is not on the page; texts %q", tt.Texts())
	}
}

// TestResetSettingsPutsTheKeptStateBack resets what the window remembers: the
// hotbar, the hidden columns and the address.
func TestResetSettingsPutsTheKeptStateBack(t *testing.T) {
	s, _ := testState(t)
	s.prometheus = "http://prom.example:9090"
	s.prom = metrics.New(s.prometheus)
	s.unpinCluster("dev")
	s.toggleColumn(model.KeyNode)
	tt := ui.NewTester(s.View, 1440, 900)

	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	if err := tt.Click("Reset what it keeps"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.prometheus != "" {
		t.Errorf("prometheus %q after a reset, want none", s.prometheus)
	}
	if len(s.hotbar) != 2 || s.hotbar[0] != "prod" || s.hotbar[1] != "dev" {
		t.Errorf("hotbar %v after a reset, want [prod dev]", s.hotbar)
	}
	if s.hiddenFor(kube.KindPods)[model.KeyNode] {
		t.Error("the reset kept the hidden column")
	}
}

type fakePromDiscoverySource struct {
	*fakeSource
	url   string
	label string
	found bool
}

func (f *fakePromDiscoverySource) DiscoverPrometheus(context.Context) (string, http.RoundTripper, string, bool) {
	return f.url, http.DefaultTransport, f.label, f.found
}

func TestAutoDetectPrometheusWiresClusterProxy(t *testing.T) {
	server := promServer(t, "")
	defer server.Close()

	s, d := testState(t)
	s.prometheus, s.settingsProm, s.prom = "", "", nil
	s.src = &fakePromDiscoverySource{
		fakeSource: d.last(),
		url:        server.URL,
		label:      "monitoring/kube-prometheus-stack-prometheus:http-web (cluster proxy)",
		found:      true,
	}

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	if err := tt.Click("Auto-detect"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.promDiscovering && time.Now().Before(deadline) {
		s.flush()
		time.Sleep(time.Millisecond)
	}
	s.flush()
	if s.prom == nil || s.prom.Address() != server.URL {
		t.Fatalf("prom=%v, want %q", s.prom, server.URL)
	}
	if !s.promTestOK || !strings.Contains(s.promTestMsg, "kube-prometheus-stack-prometheus") {
		t.Fatalf("unexpected discovery status ok=%v msg=%q", s.promTestOK, s.promTestMsg)
	}
}

func TestLanguageSwitcherSupportsOnlyThreeLanguagesAndDefaultsToEnglish(t *testing.T) {
	if len(languageChoices) != 3 || len(languageNames) != 3 {
		t.Fatalf("expected exactly 3 language choices/names, got %v / %v", languageChoices, languageNames)
	}
	if languageNamed("") != langEN || languageNamed("unknown") != langEN || languageNamed("ja-JP") != langEN {
		t.Fatalf("unexpected fallback from languageNamed")
	}
	if languageNamed("zh-CN") != langZH || languageNamed("zh-TW") != langTW {
		t.Fatalf("failed to normalize zh-CN / zh-TW")
	}

	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()

	if s.currentLang() != langEN {
		t.Fatalf("default lang = %q, want %q", s.currentLang(), langEN)
	}
	if !tt.HasText("Switch cluster") || !tt.HasText("Settings") {
		t.Fatalf("default UI should render in English")
	}

	// Open Settings and verify the three language options and live switching.
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Frame()
	for _, label := range []string{"English", "简体中文", "繁體中文"} {
		if !tt.HasText(label) {
			t.Fatalf("Settings missing language option %q", label)
		}
	}

	if err := tt.Click("简体中文"); err != nil {
		t.Fatalf("click 简体中文: %v", err)
	}
	tt.Frame()
	if s.currentLang() != langZH {
		t.Fatalf("lang = %q after selecting 简体中文, want %q", s.currentLang(), langZH)
	}
	if !tt.HasText("切换集群") || !tt.HasText("工作负载") || !tt.HasText("设置") {
		t.Fatalf("expected Simplified Chinese UI labels after switching")
	}

	if err := tt.Click("繁體中文"); err != nil {
		t.Fatalf("click 繁體中文: %v", err)
	}
	tt.Frame()
	if s.currentLang() != langTW {
		t.Fatalf("lang = %q after selecting 繁體中文, want %q", s.currentLang(), langTW)
	}
	if !tt.HasText("切換叢集") || !tt.HasText("工作負載") || !tt.HasText("設定") {
		t.Fatalf("expected Traditional Chinese UI labels after switching")
	}

	if err := tt.Click("English"); err != nil {
		t.Fatalf("click English: %v", err)
	}
	tt.Frame()
	if s.currentLang() != langEN {
		t.Fatalf("lang = %q after switching back to English, want %q", s.currentLang(), langEN)
	}
	if !tt.HasText("Switch cluster") || !tt.HasText("Settings") {
		t.Fatalf("expected English UI labels after switching back")
	}
}
