package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// The kubeconfig files the window reads, which the settings page lists and
// orders (docs/UI.md §6.3). kubectl reads KUBECONFIG as a list of files, the
// first that names a context winning; the window reads the list the person gave
// it the same way, and says which path it could not read.

// addKubeconfig adds the path typed below the list.
func (s *State) addKubeconfig() {
	path := strings.TrimSpace(s.kubeNew)
	if path == "" {
		return
	}
	s.kubeNew = ""
	s.setKubeconfigs(append(append([]string{}, s.kubeconfigs...), path))
}

// removeKubeconfig stops reading the file at i.
func (s *State) removeKubeconfig(i int) {
	if i < 0 || i >= len(s.kubeconfigs) {
		return
	}
	paths := append([]string{}, s.kubeconfigs[:i]...)
	paths = append(paths, s.kubeconfigs[i+1:]...)
	s.setKubeconfigs(paths)
}

// moveKubeconfig moves the file at i earlier or later, as the order says which
// file wins when two of them name the same context.
func (s *State) moveKubeconfig(i, delta int) {
	to := i + delta
	if i < 0 || i >= len(s.kubeconfigs) || to < 0 || to >= len(s.kubeconfigs) {
		return
	}
	paths := append([]string{}, s.kubeconfigs...)
	paths[i], paths[to] = paths[to], paths[i]
	s.setKubeconfigs(paths)
}

// setKubeconfigs makes the list the one the window reads: the contexts are read
// again from it, and the window opens the context it was on when the files still
// name it. A list that cannot be read at all keeps its error rather than leaving
// an empty window with no reason.
func (s *State) setKubeconfigs(paths []string) {
	s.kubeconfigs = paths
	kube.UseKubeconfigs(paths)
	s.kubeProblems = kube.KubeconfigProblems(paths)
	s.persist()

	previous := s.active
	if s.loader != nil {
		s.reload(s.loader)
	}
	s.kubeErr = s.contextErr
	if s.contextErr != "" || len(s.contexts) == 0 {
		return
	}
	// The context of before, when the files still name it: changing where the
	// contexts are read from is not a reason to leave the one shown.
	for i, ctx := range s.contexts {
		if ctx.Name == previous {
			s.active, s.contextIdx, s.lastContext = ctx.Name, i, i
			break
		}
	}
	s.ensurePins()
	s.connect(s.active)
}

// kubeconfigSection is the KUBECONFIG section of the settings page.
func (s *State) kubeconfigSection(c *ui.Context) {
	t := c.Theme()
	s.pageSection(c, "KUBECONFIG")
	ui.Text(c, "The files the window reads, in this order: the first file that names a context wins, "+
		"as kubectl reads KUBECONFIG. Empty means ~/.kube/config, or the KUBECONFIG the window was started with.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(480)
	if len(s.kubeconfigs) == 0 {
		ui.Text(c, "the default of this machine").FontSize(11).TextColor(t.TextMuted)
	}
	for i, path := range s.kubeconfigs {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, path).FontSize(11).SingleLine().Grow(1).MaxWidth(380)
			if i > 0 {
				if ui.Button(c, "↑").Width(26).Tooltip("Read it earlier").Clicked() {
					s.moveKubeconfig(i, -1)
				}
			}
			if i < len(s.kubeconfigs)-1 {
				if ui.Button(c, "↓").Width(26).Tooltip("Read it later").Clicked() {
					s.moveKubeconfig(i, 1)
				}
			}
			if ui.Button(c, "×").Width(26).Tooltip("Stop reading it").Clicked() {
				s.removeKubeconfig(i)
			}
		})
	}
	ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
		ui.TextInput(c, &s.kubeNew).Label("Add a kubeconfig file").
			Placeholder(`C:\Users\you\.kube\config`).Width(360)
		if ui.PrimaryButton(c, "Add").Clicked() {
			s.addKubeconfig()
		}
		if ui.Button(c, "Browse…").Tooltip("Choose a kubeconfig file").Clicked() {
			s.browseKubeconfig()
		}
	})
	if len(s.kubeProblems) > 0 {
		ui.Text(c, "The window cannot read these, and skips them as kubectl does:").
			FontSize(11).TextColor(t.Danger).MaxWidth(480)
		for _, problem := range s.kubeProblems {
			ui.Text(c, problem).FontSize(11).TextColor(t.Danger).MaxWidth(480)
		}
	}
	if s.kubeErr != "" {
		ui.Text(c, s.kubeErr).FontSize(11).TextColor(t.Danger).MaxWidth(480)
	}
}
