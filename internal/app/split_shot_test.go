package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// TestSplitShot renders the window split over two kinds, for the report that
// goes with a release: it writes only what KUBELENS_SHOT names.
//
//	KUBELENS_SHOT=build/split.png go test ./internal/app -run TestSplitShot
func TestSplitShot(t *testing.T) {
	out := os.Getenv("KUBELENS_SHOT")
	if out == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to render the split window")
	}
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
	tt.Frame()
	shot(t, out, s)
}
