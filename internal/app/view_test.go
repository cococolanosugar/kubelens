package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// testState is a state with a fixed kubeconfig, so the tests need no cluster.
func testState() *State {
	return newState(func() ([]kube.Context, string, error) {
		return []kube.Context{
			{Name: "dev", Cluster: "dev", Server: "https://dev.example.com"},
			{Name: "prod", Cluster: "prod", Server: "https://prod.example.com", Current: true},
		}, "prod", nil
	})
}

func TestViewShowsContextsAndPods(t *testing.T) {
	s := testState()
	tt := ui.NewTester(s.View, 1280, 800)

	for _, want := range []string{"Kubelens", "dev", "prod", "api-7d9f2c-2kx", "CrashLoopBackOff"} {
		if !tt.HasText(want) {
			t.Errorf("view has no %q; texts %q", want, tt.Texts())
		}
	}
	if s.active != "prod" {
		t.Errorf("active context %q, want prod", s.active)
	}
}

func TestClickContextActivatesIt(t *testing.T) {
	s := testState()
	tt := ui.NewTester(s.View, 1280, 800)

	if err := tt.Click("dev"); err != nil {
		t.Fatal(err)
	}
	if s.active != "dev" {
		t.Errorf("active context %q after clicking dev, want dev", s.active)
	}
}

func TestKubeconfigErrorIsShown(t *testing.T) {
	s := newState(func() ([]kube.Context, string, error) {
		return nil, "", errors.New("no kubeconfig found")
	})
	tt := ui.NewTester(s.View, 1280, 800)

	if !tt.HasText("no kubeconfig found") {
		t.Errorf("view does not show the kubeconfig error; texts %q", tt.Texts())
	}
}
