package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// TestNarrowShots renders the narrow window and the split after a keyboard move,
// for the report that goes with a release: it writes only what KUBELENS_SHOT
// names, and the two files beside it.
//
//	KUBELENS_SHOT=build/narrow.png go test ./internal/app -run TestNarrowShots
func TestNarrowShots(t *testing.T) {
	out := os.Getenv("KUBELENS_SHOT")
	if out == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to render the narrow window")
	}
	// A window 900 DIPs wide, one pane, next to the same window at 1440: the
	// narrow one keeps the columns that fit and leaves its edge alone.
	narrow, _ := testState(t)
	writeWindow(t, out, narrow, 900, 900)
	writeWindow(t, beside(out, "-wide"), narrow, 1440, 900)

	// The split, after the keyboard moved the pods tab from one pane to the
	// other: the left pane keeps the deployments, the right shows the pods.
	s, d := testState(t)
	if src := d.last(); src != nil {
		src.byKind = map[string][]model.Row{
			kube.KindDeployments: {
				model.NewRow(kube.DeploymentsSchema, "default", "api", "Available", time.Now(),
					"3h", "3/3", "3", "3", "api:1.4.2"),
				model.NewRow(kube.DeploymentsSchema, "zadig", "aslan", "Available", time.Now(),
					"17d", "1/1", "1", "1", "aslan:2.1.0"),
			},
		}
	}
	s.openView(kube.KindDeployments, allNamespaces)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	s.toggleSplit()
	tt.Frame()
	s.switchPane(1)
	s.setKind(kube.KindDeployments)
	if src := d.last(); src != nil {
		src.sent = false
	}
	tt.Frame()
	s.switchPane(0)
	tt.Frame()
	s.selectView(0)
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyRight)
	tt.Frame()
	// The right pane shows what it was given, so the shot has two tables.
	s.switchPane(1)
	s.selectView(len(s.views) - 1)
	tt.Frame()
	writeWindow(t, beside(out, "-move"), s, 1440, 900)
}

// writeWindow renders a state's window at a size and writes it as out.
func writeWindow(t *testing.T, out string, s *State, width, height int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, ui.Render(s.View, width, height, 1)); err != nil {
		t.Fatal(err)
	}
}

// beside names a file beside another, with a suffix before its extension:
// build/narrow.png and "-wide" are build/narrow-wide.png.
func beside(path, suffix string) string {
	return strings.TrimSuffix(path, filepath.Ext(path)) + suffix + filepath.Ext(path)
}
