package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
)

// Installing a release from a chart repository (docs/UI.md §4.15): choose the
// repository, the chart and one version of it, name the release, edit the
// values, and check them against the cluster before anything is written.

// kindHelmCharts is the Helm -> Charts sidebar entry for searching repositories and
// launching chart installations.
const kindHelmCharts = "Charts"

func helmChartsKind() kube.Kind {
	return kube.Kind{Name: kindHelmCharts, KindName: "Helm chart", Group: "Helm"}
}

// openInstallFromChart opens the Install page prefilled with a repository/chart/version.
func (s *State) openInstallFromChart(repo, chart, version string) {
	s.openInstall()
	if !s.installOpen {
		return
	}
	if repo != "" {
		s.installRepo = repo
		s.searchInstallCharts()
	}
	if chart != "" {
		s.installChart = chart
		s.searchInstallVersions()
	}
	if version != "" {
		s.installVersion = version
	}
}

// helmChartsBody renders the Helm -> Charts browser page where users pick a
// repository, filter available charts, and install into the cluster.
func (s *State) helmChartsBody(c *ui.Context) {
	t := c.Theme()
	if s.helm == nil {
		s.note(c, "Helm not available", "Set helmPath in Settings or install helm to browse charts.")
		return
	}
	if s.helmReposReady && s.installRepo == "" && len(s.helmRepos) > 0 && !s.installSearching {
		s.chooseInstallRepo(s.helmRepos[0].Name)
	}
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(16, 18).Gap(12).FillWidth().Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, s.tr("Helm Charts")).FontSize(18).Bold()
					ui.Text(c, s.tr("Browse configured repositories and install charts into the cluster")).FontSize(11).TextColor(t.TextMuted)
				})
				if ui.Button(c, s.tr("Repositories…")).Clicked() {
					s.openRepos()
				}
				if ui.PrimaryButton(c, s.tr("Custom install…")).Clicked() {
					s.openInstall()
				}
			})
			names := s.repoNames()
			if len(names) == 0 {
				if !s.helmReposReady {
					s.note(c, "Reading chart repositories…", "Asking helm which repositories are configured.")
					return
				}
				s.noteWith(c, "No chart repositories configured", "Add a Helm chart repository to search and install charts.", "Manage repositories", s.openRepos)
				return
			}
			ui.Row(c).Gap(10).AlignItems(ui.End).Children(func() {
				chosen := s.installRepo
				ui.Select(c, &chosen, names).Width(200).Label("Repository")
				if chosen != "" && chosen != s.installRepo {
					s.chooseInstallRepo(chosen)
				}
				ui.SearchField(c, &s.chartsQuery).Width(260).Label("Filter charts").Placeholder("name or description")
				if ui.Button(c, "Refresh charts").Clicked() && s.installRepo != "" {
					s.searchInstallCharts()
				}
			})
			if s.installErr != "" {
				ui.Text(c, s.installErr).FontSize(11).TextColor(t.Danger)
			}
			if s.installSearching && len(s.installCharts) == 0 {
				ui.Text(c, "Searching repository…").FontSize(12).TextColor(t.TextMuted)
				return
			}
			q := strings.ToLower(strings.TrimSpace(s.chartsQuery))
			shown := 0
			for _, ch := range s.installCharts {
				entry := ch
				if q != "" && !strings.Contains(strings.ToLower(entry.Chart), q) &&
					!strings.Contains(strings.ToLower(entry.Description), q) {
					continue
				}
				shown++
				ui.Row(c).Gap(12).Padding(10, 12).Radius(6).Border(1, t.Border).Background(t.Surface).
					AlignItems(ui.Center).FillWidth().Children(func() {
					ui.Column(c).Gap(2).Grow(1).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, entry.Chart).FontSize(13).Bold()
							if entry.Version != "" {
								ui.Text(c, "v"+entry.Version).FontSize(10.5).TextColor(t.Accent).
									Padding(1, 6).Radius(999).Background(subtleSurface(t))
							}
							if entry.AppVersion != "" {
								ui.Text(c, "app "+entry.AppVersion).FontSize(10.5).TextColor(t.TextMuted)
							}
						})
						if entry.Description != "" {
							ui.Text(c, entry.Description).FontSize(11).TextColor(t.TextMuted).SingleLine()
						}
					})
					if ui.PrimaryButton(c, "Install").Clicked() {
						repo := s.installRepo
						if r, _, ok := strings.Cut(entry.Chart, "/"); ok {
							repo = r
						}
						s.openInstallFromChart(repo, entry.Chart, entry.Version)
					}
				})
			}
			if shown == 0 {
				ui.Text(c, "No matching charts in "+s.installRepo).FontSize(12).TextColor(t.TextMuted)
			}
		})
	})
}

// installNamePlaceholder is the name the page suggests before one is typed.
const installNamePlaceholder = "the release's name, as helm list would show it"

// openInstall opens the page on an empty release: no repository is chosen
// until helm answers which ones there are.
func (s *State) openInstall() {
	if s.helm == nil {
		s.status = "helm is not available"
		return
	}
	if s.modalOpen || s.editing || s.diffOpen || s.applyBusy ||
		s.upgradeOpen || s.historyOpen || s.reposOpen {
		s.status = "finish the change this window shows first"
		return
	}
	s.installRepo, s.installChart, s.installVersion = "", "", ""
	s.installName, s.installErr, s.installChecked = "", "", ""
	s.installCharts, s.installVersions = nil, nil
	s.installResult = helm.Result{}
	s.installReadme, s.installPreviewing = "", false
	s.installSearching, s.installChecking, s.installBusy = false, false, false
	s.installNamespace = "default"
	if namespace := watchedNamespace(s.nsValue); namespace != "" {
		s.installNamespace = namespace
	}
	s.installValues = editor.State{Label: "values.yaml"}
	s.installValues.Buffer = editor.NewBuffer("")
	s.installValues.Buffer.SetLanguage(editor.LanguageFor("values.yaml"))
	s.installOpen = true
	s.loadRepos(false)
	// A helm whose one repository is already known needs no read to take it.
	s.takeOnlyRepo()
}

// closeInstall drops the page without installing anything.
func (s *State) closeInstall() {
	s.installOpen, s.installBusy = false, false
	s.installChecking, s.installSearching = false, false
	s.installErr, s.installChecked = "", ""
	s.installResult = helm.Result{}
	s.installReadme, s.installPreviewing = "", false
}

func (s *State) loadInstallChartDefaults() {
	inspect, ok := s.helm.(HelmInspectSource)
	ref := s.installChartRef()
	if !ok || ref == "" || s.installPreviewing {
		return
	}
	s.installPreviewing, s.installErr = true, ""
	ver, gen, ctx := strings.TrimSpace(s.installVersion), s.gen, s.ctx
	go func() {
		vals, err := inspect.ShowValues(ctx, ref, ver)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmChartValuesRead, id: ref, values: vals, err: err}
		s.wakeUp()
	}()
}

func (s *State) loadInstallChartReadme() {
	inspect, ok := s.helm.(HelmInspectSource)
	ref := s.installChartRef()
	if !ok || ref == "" || s.installPreviewing {
		return
	}
	s.installPreviewing, s.installErr = true, ""
	ver, gen, ctx := strings.TrimSpace(s.installVersion), s.gen, s.ctx
	go func() {
		readme, err := inspect.ShowReadme(ctx, ref, ver)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmChartReadmeRead, id: ref, values: readme, err: err}
		s.wakeUp()
	}()
}

// chooseInstallRepo picks the repository a new release comes from and asks helm
// what charts it offers.
func (s *State) chooseInstallRepo(name string) {
	s.installRepo = name
	s.installChart, s.installVersion = "", ""
	s.installCharts, s.installVersions = nil, nil
	s.installErr, s.installChecked = "", ""
	s.searchInstallCharts()
}

// chooseInstallChart picks the chart and asks helm which versions of it the
// repository has.
func (s *State) chooseInstallChart(chart string) {
	s.installChart, s.installVersion = chart, ""
	s.installVersions = nil
	s.installErr, s.installChecked = "", ""
	s.searchInstallVersions()
}

// searchInstallCharts asks helm which charts the chosen repository offers.
func (s *State) searchInstallCharts() {
	source := s.helm
	repo := s.installRepo
	if source == nil || repo == "" {
		return
	}
	s.installSearching = true
	gen, ctx := s.gen, s.ctx
	go func() {
		charts, err := source.Search(ctx, repo, false)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmInstallChartsRead, id: repo, charts: charts, err: err}
		s.wakeUp()
	}()
}

// searchInstallVersions asks helm for every version of the chosen chart.
func (s *State) searchInstallVersions() {
	source := s.helm
	ref := s.installChartRef()
	if source == nil || ref == "" {
		return
	}
	s.installSearching = true
	gen, ctx := s.gen, s.ctx
	go func() {
		charts, err := source.Search(ctx, ref, true)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmInstallVersionsRead, id: ref, charts: charts, err: err}
		s.wakeUp()
	}()
}

// installChartRef is the reference helm installs from: the repository and the
// chart, as a repository reference.
func (s *State) installChartRef() string {
	if s.installRepo == "" || s.installChart == "" {
		return ""
	}
	return s.installRepo + "/" + s.installChart
}

// installValuesNow is the values the editor holds.
func (s *State) installValuesNow() string {
	if s.installValues.Buffer == nil {
		return ""
	}
	return s.installValues.Buffer.String()
}

// installSignature is what the page holds: a check is about this and no other.
func (s *State) installSignature() string {
	return strings.Join([]string{
		strings.TrimSpace(s.installName),
		strings.TrimSpace(s.installNamespace),
		s.installChartRef(),
		strings.TrimSpace(s.installVersion),
		s.installValuesNow(),
	}, "\x00")
}

// installReady reports whether the page may write: a check passed on what the
// page holds now, and every field an install needs is there.
func (s *State) installReady() bool {
	return s.helm != nil && s.installOpen && s.installChecked != "" &&
		s.installChecked == s.installSignature() &&
		strings.TrimSpace(s.installName) != "" &&
		strings.TrimSpace(s.installNamespace) != "" &&
		s.installChartRef() != "" &&
		!s.installChecking && !s.installBusy
}

// checkInstall renders the release with helm in the background: a server dry run
// against the cluster, which validates the objects without creating anything.
func (s *State) checkInstall() {
	source := s.helm
	if source == nil {
		s.installErr = "helm is not available"
		return
	}
	name := strings.TrimSpace(s.installName)
	namespace := strings.TrimSpace(s.installNamespace)
	chart := s.installChartRef()
	switch {
	case name == "":
		s.installErr = "the release needs a name"
		return
	case namespace == "":
		s.installErr = "the release needs a namespace"
		return
	case chart == "":
		s.installErr = "choose a chart to install"
		return
	}
	signature, version, values := s.installSignature(), strings.TrimSpace(s.installVersion), s.installValuesNow()
	s.installChecking, s.installErr = true, ""
	s.installResult = helm.Result{}
	gen, ctx := s.gen, s.ctx
	go func() {
		result, err := source.Install(ctx, helm.InstallOptions{
			Name: name, Namespace: namespace, Chart: chart, Version: version, Values: values, DryRun: true,
		})
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmInstallChecked, result: result, said: signature, err: err}
		s.wakeUp()
	}()
}

// runInstall writes the release the page checked.
func (s *State) runInstall() {
	if !s.installReady() {
		return
	}
	source := s.helm
	name := strings.TrimSpace(s.installName)
	namespace := strings.TrimSpace(s.installNamespace)
	chart, version, values := s.installChartRef(), strings.TrimSpace(s.installVersion), s.installValuesNow()
	s.installBusy, s.installErr = true, ""
	gen, ctx := s.gen, s.ctx
	go func() {
		_, err := source.Install(ctx, helm.InstallOptions{
			Name: name, Namespace: namespace, Chart: chart, Version: version, Values: values,
		})
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmInstalled, id: namespace + "/" + name, err: err}
		s.wakeUp()
	}()
}

// applyInstalled takes what writing the release answered.
func (s *State) applyInstalled(a helmAnswer) {
	s.installBusy = false
	if a.err != nil {
		s.installErr = a.err.Error()
		s.logError("installing "+a.id, a.err)
		return
	}
	name := strings.TrimSpace(s.installName)
	s.closeInstall()
	s.status = "installed " + name
	s.loadHelm(true)
}

// ── The upgrade page's way into a repository ─────────────────────────────

// upgradeChartRef is the repository reference of the chart a release came from,
// which is what an upgrade from a repository renders it from.
func (s *State) upgradeChartRef() string {
	name := helm.ChartNameOf(s.upgradeTarget.Chart)
	if s.upgradeRepo == "" || name == "" {
		return ""
	}
	return s.upgradeRepo + "/" + name
}

// searchUpgradeVersions asks helm for every version of the release's chart in
// the repository the page chose.
func (s *State) searchUpgradeVersions() {
	source := s.helm
	ref := s.upgradeChartRef()
	if source == nil || ref == "" {
		return
	}
	s.upgradeVersions, s.upgradePickErr = nil, ""
	s.upgradeSearching = true
	gen, ctx := s.gen, s.ctx
	go func() {
		charts, err := source.Search(ctx, ref, true)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmUpgradeVersionsRead, id: ref, charts: charts, err: err}
		s.wakeUp()
	}()
}

// useUpgradeVersion takes the version chosen in the page: the chart to render
// and its version, which the page then has to check again.
func (s *State) useUpgradeVersion() {
	ref := s.upgradeChartRef()
	if ref == "" || strings.TrimSpace(s.upgradeVersion) == "" {
		return
	}
	s.upgradeChart = ref
	s.upgradePassed, s.upgradeChecked = false, ""
	s.status = "the upgrade page renders " + ref + " at " + strings.TrimSpace(s.upgradeVersion)
}

// applyCharts takes the charts a search answered: the install page's two
// searches, and the upgrade page's one.
func (s *State) applyCharts(a helmAnswer) {
	switch a.kind {
	case helmInstallChartsRead:
		if (!s.installOpen && s.kind != kindHelmCharts) || a.id != s.installRepo {
			return
		}
		s.installSearching = false
		if a.err != nil {
			s.installErr = a.err.Error()
			s.logError("searching the charts of "+a.id, a.err)
			return
		}
		s.installCharts = a.charts
		if s.installChart == "" && len(a.charts) == 1 {
			// One chart is no choice to make: choosing it saves the page a
			// step, and the versions follow.
			s.chooseInstallChart(a.charts[0].Chart)
		}

	case helmInstallVersionsRead:
		if !s.installOpen || a.id != s.installChartRef() {
			return
		}
		s.installSearching = false
		if a.err != nil {
			s.installErr = a.err.Error()
			s.logError("searching the versions of "+a.id, a.err)
			return
		}
		s.installVersions = a.charts
		if s.installVersion == "" && len(a.charts) > 0 {
			s.installVersion = a.charts[0].Version
		}

	case helmUpgradeVersionsRead:
		s.upgradeSearching = false
		if a.id != s.upgradeChartRef() {
			return
		}
		if a.err != nil {
			s.upgradePickErr = a.err.Error()
			s.logError("searching the versions of "+a.id, a.err)
			return
		}
		s.upgradeVersions = a.charts
		if len(a.charts) == 0 {
			s.upgradePickErr = "the repository has no " + helm.ChartNameOf(s.upgradeTarget.Chart)
		}
	}
}

// ── The install page ─────────────────────────────────────────────────────

// installPage draws a new release: where its chart comes from, the release to
// make, the values to render it with, and what the dry run said.
func (s *State) installPage(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "Install a release").FontSize(16).Bold()
	sentence := "A release is a chart rendered with values and recorded by helm"
	if bin := s.helmBin(); bin != "" {
		sentence += " · " + bin
	}
	ui.Text(c, sentence).FontSize(11).TextColor(t.TextMuted).SingleLine()
	ui.Divider(c)

	ui.Row(c).Gap(10).AlignItems(ui.End).Children(func() {
		ui.TextInput(c, &s.installName).Label("Release name").Placeholder(installNamePlaceholder).Width(260).AutoFocus()
		ui.TextInput(c, &s.installNamespace).Label("Namespace").Width(200)
	})
	ui.Text(c, "The namespace has to be there already: creating objects in a namespace this window cannot see "+
		"is not something an install should decide.").FontSize(11).TextColor(t.TextMuted).MaxWidth(760)

	ui.Divider(c)
	names := s.repoNames()
	switch {
	case s.helmReposErr != "":
		ui.Text(c, s.helmReposErr).FontSize(12).TextColor(t.Danger).MaxWidth(760)
	case !s.helmReposReady:
		ui.Text(c, "Reading the repositories with helm…").FontSize(12).TextColor(t.TextMuted)
	case len(names) == 0:
		ui.Text(c, "No repository yet: a chart comes from one.").FontSize(12).TextColor(t.TextMuted).MaxWidth(760)
		if ui.Button(c, "Repositories…").Clicked() {
			s.closeInstall()
			s.openRepos()
		}
	default:
		ui.Row(c).Gap(10).AlignItems(ui.End).Children(func() {
			if ui.Select(c, &s.installRepo, names).Label("Repository").Width(220).Changed() {
				s.chooseInstallRepo(s.installRepo)
			}
			if len(s.installCharts) > 0 {
				charts := make([]string, 0, len(s.installCharts))
				for _, chart := range s.installCharts {
					charts = append(charts, chart.Chart)
				}
				if ui.Select(c, &s.installChart, charts).Label("Chart").Width(220).Changed() {
					s.chooseInstallChart(s.installChart)
				}
			}
			if len(s.installVersions) > 0 {
				versions := make([]string, 0, len(s.installVersions))
				for _, chart := range s.installVersions {
					versions = append(versions, chart.Version)
				}
				if ui.Select(c, &s.installVersion, versions).Label("Version").Width(180).Changed() {
					// A version is part of what the check read.
					s.installChecked = ""
				}
			}
			if s.installSearching {
				ui.Text(c, "asking helm…").FontSize(11).TextColor(t.TextMuted)
			}
		})
		if s.installRepo != "" && !s.installSearching && len(s.installCharts) == 0 {
			ui.Text(c, "The repository offers no chart.").FontSize(11).TextColor(t.TextMuted)
		}
		if ref := s.installChartRef(); ref != "" {
			line := "helm installs " + ref
			if version := strings.TrimSpace(s.installVersion); version != "" {
				line += " at " + version
			}
			ui.Text(c, line).FontSize(11).TextColor(t.TextMuted).MaxWidth(720)
		}
	}

	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Width(900).Children(func() {
		ui.Text(c, "Values").FontSize(11).TextColor(t.TextMuted).Grow(1)
		if _, canInspect := s.helm.(HelmInspectSource); canInspect && s.installChartRef() != "" {
			if ui.Button(c, s.tr("Load default values")).Disabled(s.installPreviewing).Clicked() {
				s.loadInstallChartDefaults()
			}
			if ui.Button(c, s.tr("Chart README")).Disabled(s.installPreviewing).Clicked() {
				s.loadInstallChartReadme()
			}
		}
	})
	ui.Text(c, "Leave these empty to run the chart's own defaults. This is the whole set of values the release "+
		"is given: chart defaults fill in whatever they leave out.").FontSize(11).TextColor(t.TextMuted).MaxWidth(760)
	editor.View(c, &s.installValues).Width(900).Height(200).FillWidth()
	if s.installReadme != "" {
		ui.Text(c, "README").FontSize(11).TextColor(t.TextMuted).Padding(6, 0, 0, 0)
		ui.Scroll(c).MaxHeight(120).Children(func() {
			ui.Text(c, s.installReadme).Font("monospace").FontSize(10.5).MaxWidth(900)
		})
	}

	if s.installErr != "" {
		ui.Text(c, s.installErr).FontSize(11).TextColor(t.Danger).MaxWidth(900)
	} else if s.installChecked != "" {
		s.installRendered(c)
	}

	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		check := ui.Button(c, "Check (dry run)")
		if s.installChecking || s.installBusy {
			check.Disabled(true)
		}
		if check.Clicked() {
			s.checkInstall()
		}
		if s.installChecking {
			ui.Text(c, "rendering…").FontSize(11).TextColor(t.TextMuted)
		}
		if s.installChecked != "" && s.installChecked != s.installSignature() {
			ui.Text(c, "the page changed since the check: check again").FontSize(11).TextColor(t.Warning)
		}
		ui.Spacer(c)
		cancel := ui.Button(c, "Cancel")
		if s.installBusy {
			cancel.Disabled(true)
		}
		if cancel.Clicked() {
			s.closeInstall()
		}
		install := ui.PrimaryButton(c, "Install")
		if !s.installReady() {
			install.Disabled(true)
		}
		if install.Clicked() {
			s.runInstall()
		}
	})
}

// installRendered shows what the dry run rendered, as the upgrade page does.
func (s *State) installRendered(c *ui.Context) {
	t := c.Theme()
	objects := 1 + strings.Count(s.installResult.Manifest, "\n---\n")
	noun := " objects"
	if objects == 1 {
		noun = " object"
	}
	ui.Text(c, "The dry run rendered "+strconv.Itoa(objects)+noun+": "+s.installResult.Description).
		FontSize(11).TextColor(t.Success).MaxWidth(900)
	ui.Scroll(c).MaxHeight(120).Children(func() {
		ui.Text(c, s.installResult.Manifest).FontSize(11).MaxWidth(900)
	})
}

// ── The upgrade page's picker ────────────────────────────────────────────

// upgradeRepoPicker draws the way an upgrade page chooses a chart version from
// a repository. A release does not record where its chart came from, so the
// repository and the version are named here rather than looked up.
func (s *State) upgradeRepoPicker(c *ui.Context) {
	t := c.Theme()
	names := s.repoNames()
	ui.Text(c, "Or render it from a repository").FontSize(11).TextColor(t.TextMuted).Padding(6, 0, 0, 0)
	if len(names) == 0 {
		ui.Text(c, "No repository yet: add one in Repositories…, or name a chart directory above.").
			FontSize(11).TextColor(t.TextMuted).MaxWidth(720)
		if ui.Button(c, "Repositories…").Clicked() {
			s.closeUpgrade()
			s.openRepos()
		}
		return
	}
	ui.Row(c).Gap(10).AlignItems(ui.End).Children(func() {
		if ui.Select(c, &s.upgradeRepo, names).Label("Repository").Width(200).Changed() {
			s.upgradeVersions, s.upgradeVersion, s.upgradePickErr = nil, "", ""
			s.searchUpgradeVersions()
		}
		if len(s.upgradeVersions) > 0 {
			versions := make([]string, 0, len(s.upgradeVersions))
			for _, chart := range s.upgradeVersions {
				versions = append(versions, chart.Version)
			}
			if ui.Select(c, &s.upgradeVersion, versions).Label("Version").Width(170).Changed() {
				s.useUpgradeVersion()
			}
		}
		if s.upgradeSearching {
			ui.Text(c, "asking helm…").FontSize(11).TextColor(t.TextMuted)
		}
	})
	if s.upgradePickErr != "" {
		ui.Text(c, s.upgradePickErr).FontSize(11).TextColor(t.Danger).MaxWidth(720)
	} else if s.upgradeRepo != "" && len(s.upgradeVersions) > 0 {
		ui.Text(c, "Choosing a version names "+s.upgradeChartRef()+" at that version above; check it again before writing.").
			FontSize(11).TextColor(t.TextMuted).MaxWidth(720)
	}
}
