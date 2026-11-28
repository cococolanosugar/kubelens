package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/helm"
)

// The chart repositories helm knows (docs/UI.md §4.15): where a new release's
// chart comes from. helm keeps the list in its own configuration, so what this
// page adds is what a terminal's helm finds too.

// helmReposFreshness is how long the repositories a page read are current: the
// list changes when a person changes it, and one read keeps every page that
// needs it from asking again.
const helmReposFreshness = time.Minute

// loadRepos reads the chart repositories helm knows, in the background.
func (s *State) loadRepos(force bool) {
	if s.helm == nil || s.helmReposBusy {
		return
	}
	if !force && s.helmReposReady && time.Since(s.helmReposAt) < helmReposFreshness {
		return
	}
	s.helmReposBusy = true
	source, gen, ctx := s.helm, s.gen, s.ctx
	go func() {
		repos, err := source.Repos(ctx)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmReposRead, repos: repos, err: err}
		s.wakeUp()
	}()
}

// repoNames are the repositories as a select lists them.
func (s *State) repoNames() []string {
	names := make([]string, 0, len(s.helmRepos))
	for _, repo := range s.helmRepos {
		names = append(names, repo.Name)
	}
	return names
}

// keepRepoChoices drops the repository a page chose once helm no longer has it,
// so a page cannot search a repository that was removed under it.
func (s *State) keepRepoChoices() {
	known := map[string]bool{}
	for _, repo := range s.helmRepos {
		known[repo.Name] = true
	}
	if s.installRepo != "" && !known[s.installRepo] {
		s.installRepo, s.installChart, s.installVersion = "", "", ""
		s.installCharts, s.installVersions = nil, nil
		s.installChecked = ""
	}
	if s.upgradeRepo != "" && !known[s.upgradeRepo] {
		s.upgradeRepo, s.upgradeVersions, s.upgradePickErr = "", nil, ""
	}
	s.takeOnlyRepo()
}

// takeOnlyRepo takes the one repository helm knows when a page needs one: one
// repository is no choice to make, and its charts and versions follow.
func (s *State) takeOnlyRepo() {
	if s.kind == kindHelmCharts && s.installRepo == "" && len(s.helmRepos) > 0 {
		s.chooseInstallRepo(s.helmRepos[0].Name)
		return
	}
	if len(s.helmRepos) != 1 {
		return
	}
	only := s.helmRepos[0].Name
	switch {
	case s.installOpen && s.installRepo == "":
		s.chooseInstallRepo(only)
	case s.upgradeOpen && s.upgradeRepo == "":
		s.upgradeRepo = only
		s.searchUpgradeVersions()
	}
}

// ── The repositories page ────────────────────────────────────────────────

// openRepos opens the page on the repositories helm knows.
func (s *State) openRepos() {
	if s.helm == nil {
		s.status = "helm is not available"
		return
	}
	if s.modalOpen || s.editing || s.diffOpen || s.applyBusy ||
		s.upgradeOpen || s.historyOpen || s.installOpen {
		s.status = "finish the change this window shows first"
		return
	}
	s.repoErr, s.repoNote, s.repoConfirm = "", "", ""
	s.repoBusy = false
	s.reposOpen = true
	s.loadRepos(false)
}

// closeRepos drops the page.
func (s *State) closeRepos() {
	s.reposOpen, s.repoBusy = false, false
	s.repoErr, s.repoNote, s.repoConfirm = "", "", ""
}

// addRepo asks helm to add the repository named in the page.
func (s *State) addRepo() {
	source := s.helm
	if source == nil {
		s.repoErr = "helm is not available"
		return
	}
	name, url := strings.TrimSpace(s.repoNewName), strings.TrimSpace(s.repoNewURL)
	if name == "" || url == "" {
		s.repoErr = "a repository needs a name and an address"
		return
	}
	s.repoBusy, s.repoErr, s.repoNote = true, "", ""
	gen, ctx := s.gen, s.ctx
	go func() {
		said, err := source.AddRepo(ctx, name, url)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmRepoAdded, id: name, note: said, err: err}
		s.wakeUp()
	}()
}

// removeRepo asks helm to forget the repository the page confirmed.
func (s *State) removeRepo() {
	source := s.helm
	name := s.repoConfirm
	if source == nil || name == "" {
		return
	}
	s.repoBusy, s.repoErr, s.repoNote = true, "", ""
	gen, ctx := s.gen, s.ctx
	go func() {
		said, err := source.RemoveRepo(ctx, name)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmRepoRemoved, id: name, note: said, err: err}
		s.wakeUp()
	}()
}

// updateRepos asks helm to download every repository's index again, which is how
// the page learns of a chart version added since the last read.
func (s *State) updateRepos() {
	source := s.helm
	if source == nil {
		return
	}
	s.repoBusy, s.repoErr, s.repoNote = true, "", ""
	gen, ctx := s.gen, s.ctx
	go func() {
		said, err := source.UpdateRepos(ctx)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmRepoUpdated, note: said, err: err}
		s.wakeUp()
	}()
}

// applyRepoChanged takes what changing the repositories answered: whatever helm
// said, and then the list as it is now, because helm is the list's keeper.
func (s *State) applyRepoChanged(a helmAnswer) {
	s.repoBusy = false
	if a.err != nil {
		s.repoErr = a.err.Error()
		s.logError("changing the chart repositories", a.err)
		return
	}
	s.repoErr, s.repoNote, s.repoConfirm = "", a.note, ""
	switch a.kind {
	case helmRepoAdded:
		s.repoNewName, s.repoNewURL = "", ""
	case helmRepoRemoved:
		if a.id == s.installRepo {
			s.installRepo, s.installChart, s.installVersion = "", "", ""
		}
		if a.id == s.upgradeRepo {
			s.upgradeRepo, s.upgradeVersions = "", nil
		}
	case helmRepoUpdated:
	}
	s.helmReposReady = false
	s.loadRepos(true)
}

// ── The page ─────────────────────────────────────────────────────────────

// reposPage draws the chart repositories, and what adding and removing one
// takes.
func (s *State) reposPage(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "Chart repositories").FontSize(16).Bold()
	ui.Text(c, "A chart repository is where helm finds the charts a release is installed from. "+
		"helm keeps this list itself, so a terminal's helm sees the same repositories.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(760)
	ui.Divider(c)
	ui.Scroll(c).MaxHeight(280).Children(func() {
		switch {
		case s.helmReposErr != "":
			ui.Text(c, s.helmReposErr).FontSize(12).TextColor(t.Danger).MaxWidth(700)
			if ui.Button(c, "Try again").Clicked() {
				s.loadRepos(true)
			}
		case !s.helmReposReady:
			ui.Text(c, "Reading the repositories with helm…").FontSize(12).TextColor(t.TextMuted)
		case len(s.helmRepos) == 0:
			ui.Text(c, "No repository yet. A chart comes from a repository, so a new release needs one.").
				FontSize(12).TextColor(t.TextMuted).MaxWidth(700)
		default:
			for _, repo := range s.helmRepos {
				s.repoRow(c, repo)
			}
		}
	})
	ui.Divider(c)
	s.pageSection(c, "ADD A REPOSITORY")
	ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
		ui.TextInput(c, &s.repoNewName).Label("Name").Placeholder("bitnami").Width(180).AutoFocus()
		ui.TextInput(c, &s.repoNewURL).Label("Address").Placeholder("https://charts.example.com").Width(420)
		add := ui.Button(c, "Add")
		if s.repoBusy {
			add.Disabled(true)
		}
		if add.Clicked() {
			s.addRepo()
		}
	})
	ui.Text(c, "helm reads the repository's index when it is added, so an address that is not a repository "+
		"fails here, in helm's own words.").FontSize(11).TextColor(t.TextMuted).MaxWidth(720)
	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		update := ui.Button(c, "Update the indexes").Tooltip("Download every repository's index again")
		if s.repoBusy {
			update.Disabled(true)
		}
		if update.Clicked() {
			s.updateRepos()
		}
		if s.repoBusy {
			ui.Text(c, "asking helm…").FontSize(11).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
		if ui.PrimaryButton(c, "Close").Clicked() {
			s.closeRepos()
		}
	})
	if s.repoErr != "" {
		ui.Text(c, s.repoErr).FontSize(11).TextColor(t.Danger).MaxWidth(720)
	} else if s.repoNote != "" {
		ui.Text(c, s.repoNote).FontSize(11).TextColor(t.Success).MaxWidth(720)
	}
}

// repoRow is one repository: what it is, and the button that asks to remove it.
func (s *State) repoRow(c *ui.Context, repo helm.Repo) {
	t := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(3, 0).Children(func() {
		ui.Text(c, repo.Name).FontSize(12).FontWeight(550).Width(160).Shrink(0).SingleLine()
		ui.Text(c, repo.URL).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
		remove := ui.Button(c, "Remove…")
		if s.repoBusy || s.repoConfirm != "" {
			remove.Disabled(true)
		}
		if remove.Clicked() {
			s.repoConfirm = repo.Name
		}
	})
	if s.repoConfirm == repo.Name && s.helmReposBusy == false {
		s.removeRepoConfirm(c, repo)
	}
}

// removeRepoConfirm asks about removing the repository helm knows, once: helm
// has no undo for a removal.
func (s *State) removeRepoConfirm(c *ui.Context, repo helm.Repo) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(6, 14).Children(func() {
		ui.Text(c, "Remove "+repo.Name+" from helm's repositories?").FontSize(12).MaxWidth(460)
		cancel := ui.Button(c, "Cancel")
		if s.repoBusy {
			cancel.Disabled(true)
		}
		if cancel.Clicked() {
			s.repoConfirm = ""
		}
		remove := ui.PrimaryButton(c, "Remove")
		if s.repoBusy {
			remove.Disabled(true)
		}
		if remove.Clicked() {
			s.removeRepo()
		}
	})
	ui.Text(c, "The charts installed from it stay installed: this only forgets where they came from.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(560)
}
