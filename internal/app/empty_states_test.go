package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// TestAnEmptyKindOffersToMakeOne: an empty table says what is missing and gives
// the way to fill it, rather than leaving the reader to find Create themselves.
func TestAnEmptyKindOffersToMakeOne(t *testing.T) {
	d := &dialer{}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "prod", Cluster: "prod"}}, "prod", nil
	}, func(ctx context.Context, name string) (Source, error) {
		src, err := d.connect(ctx, name)
		if err == nil {
			src.(*fakeSource).rows = nil
		}
		return src, err
	})
	s.Start()
	waitLive(t, s)

	tt := ui.NewTester(s.View, 1280, 800)
	if !tt.HasText("Create one") {
		t.Fatalf("the empty table offers no way to make one; texts %q", tt.Texts())
	}
	if err := tt.Click("Create one"); err != nil {
		t.Fatal(err)
	}
	if !s.creating {
		t.Errorf("Create one did not open the create dialog")
	}
}

// TestAFilteredTableClearsItsFilter: a filter that hides every row says so and
// offers to take itself away, since the table is not empty.
func TestAFilteredTableClearsItsFilter(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()

	s.query = "no-such-pod"
	tt.Frame()
	if !tt.HasText("Nothing matches this filter") {
		t.Fatalf("the filtered table says nothing about the filter; texts %q", tt.Texts())
	}
	if err := tt.Click("Clear the filter"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.query != "" {
		t.Errorf("the filter is still %q", s.query)
	}
	if len(s.shown) == 0 {
		t.Errorf("the table still shows no row after the filter was cleared")
	}
}

// TestANoPrometheusPageLeadsToTheSettings: the page that cannot read metrics
// says where the address goes and opens it.
func TestANoPrometheusPageLeadsToTheSettings(t *testing.T) {
	s, _ := testState(t)
	s.openView(kindClusterMetrics, allNamespaces)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("No Prometheus configured") {
		t.Fatalf("the page says nothing about Prometheus; texts %q", tt.Texts())
	}
	if err := tt.Click("Open settings"); err != nil {
		t.Fatal(err)
	}
	if !s.settingsOpen {
		t.Errorf("Open settings did not open the settings page")
	}
}

// TestTheTerminalTakesTheWindowsSide: the terminal of a dock tab is light in a
// light window and dark in a dark one, rather than a dark block in either.
func TestTheTerminalTakesTheWindowsSide(t *testing.T) {
	s, _ := testState(t)
	tt := ui.NewTester(s.View, 1440, 900)

	s.followSystem = false
	s.themeChoice = themePaper
	tt.Frame()
	if s.themeDark {
		t.Fatal("the paper theme draws as dark")
	}
	if opts := terminalOptions(nil, s.themeDark); opts.Theme == nil {
		t.Error("the terminal takes no theme from the window")
	}

	s.themeChoice = themeGraphite
	tt.Frame()
	if !s.themeDark {
		t.Fatal("the graphite theme draws as light")
	}
}
