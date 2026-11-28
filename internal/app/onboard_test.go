package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/store"
)

// The welcome page of a first run: a window that never ran here shows it, one
// that ran before opens on its table, and either way the answer is kept.

// TestFirstRunShowsTheWelcomePage opens the window the way the app does, on a
// settings file that is not there yet.
func TestFirstRunShowsTheWelcomePage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("KUBELENS_CONFIG", path)

	s := New()
	defer s.Close()
	if !s.onboarding {
		t.Fatal("a first run did not show the welcome page")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Welcome to Kubelens", "CLUSTER", "Prometheus address", "WHAT TO TRY FIRST", "Skip", "Start"} {
		if !tt.HasText(want) {
			t.Errorf("the welcome page has no %q; texts %q", want, tt.Texts())
		}
	}
}

// TestSkippingTheWelcomeKeepsTheWindowWorking answers the page the short way:
// the table opens, and the next run does not ask again.
func TestSkippingTheWelcomeKeepsTheWindowWorking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("KUBELENS_CONFIG", path)

	s := New()
	defer s.Close()
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("Skip"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.onboarding {
		t.Fatal("Skip left the welcome page open")
	}
	if !s.onboarded {
		t.Error("Skip did not answer the page")
	}
	if !tt.HasText("Kubelens") || !tt.HasText("Settings") || !tt.HasText("Pods") || !tt.HasText("welcome skipped: Ctrl+, opens the settings") {
		t.Errorf("the window is not usable after Skip; texts %q", tt.Texts())
	}

	// The answer is what the file keeps: closing writes it, and a window that
	// opens on that file has no page.
	s.Close()
	cfg, err := store.Load(path)
	if err != nil {
		t.Fatalf("the settings: %v", err)
	}
	if !cfg.Onboarded {
		t.Error("the settings file does not say the page was answered")
	}
}

// TestStartOpensTheChosenContext answers the page with a choice: that context
// is what the window opens, and the address typed is what metrics read.
func TestStartOpensTheChosenContext(t *testing.T) {
	s, d := testState(t)
	s.onboarding, s.onboarded = true, false
	s.onboardCtx = "dev"
	var saved []store.Config
	s.saver = func(cfg store.Config) { saved = append(saved, cfg) }
	tt := ui.NewTester(s.View, 1440, 900)

	s.onboardProm = "http://prom.example:9090"
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.active != "dev" {
		t.Errorf("active context %q, want the one chosen on the page", s.active)
	}
	if calls := d.called(); len(calls) == 0 || calls[len(calls)-1] != "dev" {
		t.Errorf("dialled %v, want dev", calls)
	}
	if s.prometheus != "http://prom.example:9090" {
		t.Errorf("prometheus %q, want the address the page took", s.prometheus)
	}
	if !s.onboarded || s.onboarding {
		t.Errorf("onboarded %v, page %v after Start", s.onboarded, s.onboarding)
	}
	if len(saved) == 0 || !saved[len(saved)-1].Onboarded {
		t.Errorf("the store was handed %+v, want the answer in it", saved)
	}
}

// TestAWindowThatRanBeforeHasNoWelcomePage is the other side: a file that says
// the page was answered opens on the table.
func TestAWindowThatRanBeforeHasNoWelcomePage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"onboarded":true,"lastContext":""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBELENS_CONFIG", path)

	s := New()
	defer s.Close()
	if s.onboarding {
		t.Fatal("a window that ran before showed the welcome page")
	}
	tt := ui.NewTester(s.View, 1440, 900)
	if tt.HasText("Welcome to Kubelens") {
		t.Errorf("the welcome page is on the window; texts %q", tt.Texts())
	}
}

// TestClosingTheWelcomePageSkipsIt treats the page's own close as an answer: a
// window that shows it again on every start is a window that nags.
func TestClosingTheWelcomePageSkipsIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("KUBELENS_CONFIG", path)

	s := New()
	defer s.Close()
	if !s.onboarding {
		t.Fatal("a first run did not show the welcome page")
	}
	// Escape closes the modal, as it closes every dialog of the window.
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.onboarding {
		t.Fatal("Escape left the welcome page open")
	}
	if !s.onboarded {
		t.Error("Escape did not answer the page")
	}
	if !strings.Contains(s.status, "skipped") {
		t.Errorf("status %q, want it to say the page was skipped", s.status)
	}
}
