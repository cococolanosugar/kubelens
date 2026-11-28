package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestThemeShots renders the same window in Light and Dark Modern, to look at
// without a display: the names are fixed, and KUBELENS_SHOT only says where
// they go (its directory), so a normal test run skips it:
//
//	KUBELENS_SHOT=build/theme-light.png go test ./internal/app -run TestThemeShots
func TestThemeShots(t *testing.T) {
	out := os.Getenv("KUBELENS_SHOT")
	if out == "" {
		t.Skip("set KUBELENS_SHOT=<file.png> to render Light/Dark themes beside it")
	}
	dir := filepath.Dir(out)
	server := fakeAPIServer(t, testClusterPods(), []string{"default", "kube-system"})
	writeKubeconfig(t, server.URL)
	s := New()
	defer s.Close()
	s.Start()
	waitForPods(t, s, 5)
	s.followSystem = false

	for _, choice := range themeChoices {
		s.themeChoice = choice
		s.status = "rendered in " + themeLabel(choice)
		frame := ui.Render(s.View, 1440, 900, 1)
		path := filepath.Join(dir, "theme-"+string(choice)+".png")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, frame); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", path)
	}
}
