package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// The settings page lists the kubeconfig files the window reads, in the order
// it reads them: adding, reordering and removing one reads the context list
// again from the files as they are then.

func TestAddingAKubeconfigReadsTheContextsAgain(t *testing.T) {
	var read []string
	load := func() ([]kube.Context, string, error) {
		read = append(read, os.Getenv("KUBECONFIG"))
		return []kube.Context{{Name: "dev", Cluster: "dev", Current: true}}, "dev", nil
	}
	s := newState(load, func(context.Context, string) (Source, error) {
		return &fakeSource{namespaces: []string{"default"}, rows: testPods()}, nil
	})
	t.Cleanup(func() { kube.UseKubeconfigs(nil) })
	s.Start()
	waitTable(t, s, 5e9, "", func() bool { return s.phase == phaseLive })

	s.kubeNew = `C:\tmp\extra.yaml`
	s.addKubeconfig()
	if len(s.kubeconfigs) != 1 || s.kubeconfigs[0] != `C:\tmp\extra.yaml` {
		t.Fatalf("the list holds %v, want the one path added", s.kubeconfigs)
	}
	if got := read[len(read)-1]; !strings.Contains(got, "extra.yaml") {
		t.Errorf("the contexts were read with KUBECONFIG %q, want the path added", got)
	}

	s.kubeNew = `C:\tmp\other.yaml`
	s.addKubeconfig()
	if len(s.kubeconfigs) != 2 {
		t.Fatalf("the list holds %v, want two paths", s.kubeconfigs)
	}
	s.moveKubeconfig(1, -1)
	if s.kubeconfigs[0] != `C:\tmp\other.yaml` {
		t.Errorf("after moving it earlier the list is %v", s.kubeconfigs)
	}
	s.removeKubeconfig(0)
	if len(s.kubeconfigs) != 1 || s.kubeconfigs[0] != `C:\tmp\extra.yaml` {
		t.Errorf("after removing one the list is %v", s.kubeconfigs)
	}
	if got := read[len(read)-1]; !strings.Contains(got, "extra.yaml") || strings.Contains(got, "other.yaml") {
		t.Errorf("the last read used KUBECONFIG %q, want only the path left", got)
	}
}

func TestTheSettingsPageListsTheKubeconfigs(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.yaml")
	if err := os.WriteFile(first, []byte("apiVersion: v1\nkind: Config\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.yaml")

	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Cluster: "dev", Current: true}}, "dev", nil
	}, func(context.Context, string) (Source, error) {
		return &fakeSource{namespaces: []string{"default"}}, nil
	})
	t.Cleanup(func() { kube.UseKubeconfigs(nil) })
	s.Start()
	waitTable(t, s, 5e9, "", func() bool { return s.phase == phaseLive })

	s.kubeconfigs = []string{first, missing}
	s.kubeProblems = kube.KubeconfigProblems(s.kubeconfigs)
	s.openSettings()
	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"KUBECONFIG", first, missing, "cannot read", "↓", "↑", "×", "Add a kubeconfig file"} {
		if !tt.HasText(want) {
			t.Errorf("the settings page does not say %q; texts %q", want, tt.Texts())
		}
	}
}

func TestAKubeconfigListThatCannotBeReadSaysWhy(t *testing.T) {
	s := newState(func() ([]kube.Context, string, error) {
		return nil, "", os.ErrNotExist
	}, func(context.Context, string) (Source, error) {
		return &fakeSource{}, nil
	})
	t.Cleanup(func() { kube.UseKubeconfigs(nil) })
	s.kubeNew = `C:\tmp\broken.yaml`
	s.addKubeconfig()
	if s.kubeErr == "" {
		t.Fatal("a kubeconfig list that cannot be read left the window without a reason")
	}
	if s.phase != phaseNoContext {
		t.Errorf("the phase is %v, want no context", s.phase)
	}
}
