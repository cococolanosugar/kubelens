package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/xushc/kubelens/internal/helm"
)

// helmBody is the Helm tab's body: what helm answered, or why it could not be
// asked. The tab has no watch behind it, so every state here says where the
// releases came from rather than pretending to be live.
func (s *State) helmBody(c *ui.Context) {
	t := c.Theme()
	switch {
	case s.helmErr != "":
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(8).Padding(40).Children(func() {
			ui.Text(c, "Helm is not available").FontSize(14).Bold()
			ui.Text(c, s.helmErr).FontSize(12).TextColor(t.Danger).MaxWidth(620)
			ui.Text(c, "Kubelens runs the helm you have, rather than an SDK of its own: a release is changed by the same helm a terminal would use.").
				FontSize(11).TextColor(t.TextMuted).MaxWidth(560)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Settings…").Tooltip("Name the helm to run").Clicked() {
					s.openSettings()
				}
				if ui.Button(c, "Try again").Clicked() {
					s.connectHelm(s.active)
					s.loadHelm(true)
				}
			})
		})
	case s.helmListErr != "":
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(8).Padding(40).Children(func() {
			ui.Text(c, "helm could not list the releases").FontSize(14).Bold()
			ui.Text(c, s.helmListErr).FontSize(12).TextColor(t.Danger).MaxWidth(700)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Try again").Clicked() {
					s.loadHelm(true)
				}
				if ui.Button(c, "Settings…").Clicked() {
					s.openSettings()
				}
			})
		})
	case !s.helmReady && s.helmLoading:
		s.note(c, "Reading releases with helm…", "helm answers for "+s.active+" in "+s.namespaceLabel()+".")
	case !s.synced():
		s.note(c, "No releases read yet", "The Helm tab reads its releases through helm; ask again with Refresh.")
	case len(s.rows) == 0:
		s.noteWith(c, "No Helm releases here", s.helmRowsHint(), "Install a chart…", s.openInstall)
	case len(s.shown) == 0:
		s.noteWith(c, "Nothing matches this filter", "Clear the filter or choose another namespace.",
			"Clear the filter", func() { s.query = "" })
	default:
		s.table(c)
	}
}

// helmRowsHint explains an empty Helm table, in the namespace it was asked
// about.
func (s *State) helmRowsHint() string {
	if s.ns == "" {
		return "No helm release is installed in any namespace this context lets you see."
	}
	return "No helm release is installed in namespace " + s.ns + ". Choose another namespace above."
}

// upgradePage draws the upgrade: the chart helm renders from, the values it
// renders with, and what the dry run said about them.
func (s *State) upgradePage(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "Upgrade "+s.upgradeTarget.Name).FontSize(16).Bold()
	ui.Text(c, "Helm release · "+s.upgradeTarget.Namespace+" · now "+s.upgradeTarget.Chart+
		" at revision "+strconv.Itoa(s.upgradeTarget.Revision)).
		FontSize(11).TextColor(t.TextMuted).SingleLine()
	ui.Divider(c)

	ui.Text(c, "Chart").FontSize(11).TextColor(t.TextMuted)
	ui.TextInput(c, &s.upgradeChart).Placeholder("./chart, or repo/chart").Width(520)
	ui.Text(c, "helm renders the release from its chart, and a release does not record where the chart came from, "+
		"so it has to be named here: a path to a chart directory, or a repository reference.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(720)
	s.upgradeRepoPicker(c)
	if version := strings.TrimSpace(s.upgradeVersion); version != "" {
		ui.Text(c, "The check renders version "+version+" of the chart.").FontSize(11).TextColor(t.TextMuted).MaxWidth(720)
	}

	ui.Text(c, "Values").FontSize(11).TextColor(t.TextMuted).Padding(8, 0, 0, 0)
	ui.Text(c, "These start from what the release was given. Chart defaults fill in whatever they leave out.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(720)
	editor.View(c, &s.upgradeValues).Width(900).Height(260).FillWidth()

	if s.upgradeDiffOpen {
		ui.Text(c, s.tr("Values diff (left: current release, right: edited)")).FontSize(11).TextColor(t.TextMuted).Padding(6, 0, 0, 0)
		ui.Box(c).Width(900).Height(200).Children(func() {
			editor.DiffView(c, &s.upgradeDiff).Fill()
		})
	}

	if s.upgradeErr != "" {
		ui.Text(c, s.upgradeErr).FontSize(11).TextColor(t.Danger).MaxWidth(900)
	} else if s.upgradePassed {
		s.upgradeRendered(c)
	}

	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		check := ui.Button(c, "Check (dry run)")
		if s.upgradeChecking || s.upgradeBusy {
			check.Disabled(true)
		}
		if check.Clicked() {
			s.checkUpgrade()
		}
		diffLabel := "Diff values"
		if s.upgradeDiffOpen {
			diffLabel = "Hide diff"
		}
		if ui.Button(c, s.tr(diffLabel)).Tooltip(s.tr("Compare edited values against the release's current values")).Clicked() {
			s.upgradeDiffOpen = !s.upgradeDiffOpen
			if s.upgradeDiffOpen {
				s.upgradeDiff = editor.DiffState{
					Old:    editor.NewBuffer(s.helmValues[s.upgradeTarget.ID()]),
					New:    editor.NewBuffer(s.upgradeValuesNow()),
					Layout: editor.DiffSplit,
				}
			}
		}
		if s.upgradeChecking {
			ui.Text(c, "rendering…").FontSize(11).TextColor(t.TextMuted)
		}
		if s.upgradePassed && s.upgradeChecked != s.upgradeSignature() {
			// The page changed since the check: what it read is not what would
			// be written.
			ui.Text(c, "the page changed since the check: check again").FontSize(11).TextColor(t.Warning)
		}
		ui.Spacer(c)
		if ui.Button(c, "Cancel").Clicked() {
			s.closeUpgrade()
		}
		write := ui.PrimaryButton(c, "Upgrade")
		if !s.upgradeReady() {
			write.Disabled(true)
		}
		if write.Clicked() {
			s.runUpgrade()
		}
	})
}

// upgradeRendered shows what the dry run rendered: how many objects, what helm
// said it would do, and the manifests themselves.
func (s *State) upgradeRendered(c *ui.Context) {
	t := c.Theme()
	objects := 1 + strings.Count(s.upgradeResult.Manifest, "\n---\n")
	noun := " objects"
	if objects == 1 {
		noun = " object"
	}
	ui.Text(c, "The dry run rendered "+strconv.Itoa(objects)+noun+": "+s.upgradeResult.Description).
		FontSize(11).TextColor(t.Success).MaxWidth(900)
	ui.Scroll(c).MaxHeight(150).Children(func() {
		ui.Text(c, s.upgradeResult.Manifest).FontSize(11).MaxWidth(900)
	})
}

// historyPage draws a release's history, and, when it was opened to roll back,
// the confirm that takes the release back to one of its revisions.
func (s *State) historyPage(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "History · "+s.historyTarget.Name).FontSize(16).Bold()
	ui.Text(c, "Helm release · namespace "+s.historyTarget.Namespace+" · chart "+s.historyTarget.Chart).
		FontSize(11).TextColor(t.TextMuted).SingleLine()
	ui.Divider(c)
	if s.historyConfirm > 0 {
		s.rollbackConfirm(c)
		return
	}
	ui.Scroll(c).MaxHeight(340).Children(func() {
		switch {
		case s.historyLoading:
			ui.Text(c, "Reading the history…").FontSize(12).TextColor(t.TextMuted)
		case s.historyErr != "":
			ui.Text(c, s.historyErr).FontSize(12).TextColor(t.Danger).MaxWidth(760)
		case len(s.historyRevs) == 0:
			ui.Text(c, "This release has no revisions.").FontSize(12).TextColor(t.TextMuted)
		default:
			for _, revision := range s.historyRevs {
				s.revisionRow(c, revision)
			}
		}
	})
	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if s.historyErr != "" {
			if ui.Button(c, "Try again").Clicked() {
				s.openHistory(s.historyTarget, s.historyRollback)
			}
		}
		ui.Spacer(c)
		if ui.Button(c, "Close").Clicked() {
			s.closeHistory()
		}
	})
}

// revisionRow is one revision of the history.
func (s *State) revisionRow(c *ui.Context, revision helm.Revision) {
	t := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(3, 0).Children(func() {
		ui.Text(c, "r"+strconv.Itoa(revision.Revision)).FontSize(12).FontWeight(550).Width(44).Shrink(0)
		ui.Text(c, revision.Status).FontSize(12).Width(110).Shrink(0).SingleLine()
		ui.Text(c, revision.Chart).FontSize(11).TextColor(t.TextMuted).Width(190).Shrink(0).SingleLine()
		ui.Text(c, revision.Updated.Format("2006-01-02 15:04")).FontSize(11).TextColor(t.TextMuted).Width(130).Shrink(0)
		ui.Text(c, revision.Description).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
		if s.historyRollback {
			if ui.Button(c, "Roll back…").Clicked() {
				s.historyConfirm = revision.Revision
			}
		}
	})
}

// rollbackConfirm asks about the revision the history page was asked for.
func (s *State) rollbackConfirm(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "Roll "+s.historyTarget.Name+" back to revision "+strconv.Itoa(s.historyConfirm)+"?").FontSize(14).Bold()
	ui.Text(c, "The release is set back to what it was at that revision. Its history keeps every revision, "+
		"including the one it is on now, so this can be undone the same way.").
		FontSize(12).TextColor(t.TextMuted).MaxWidth(620)
	if s.historyErr != "" {
		ui.Text(c, s.historyErr).FontSize(11).TextColor(t.Danger).MaxWidth(620)
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		cancel := ui.Button(c, "Cancel")
		if s.historyBusy {
			cancel.Disabled(true)
		}
		if cancel.Clicked() {
			s.historyConfirm = 0
		}
		rollback := ui.PrimaryButton(c, "Roll back")
		if s.historyBusy {
			rollback.Disabled(true)
		}
		if rollback.Clicked() {
			s.runRollback(s.historyConfirm)
		}
	})
}

func (s *State) manifestTab(c *ui.Context) {
	editor.View(c, &s.helmManifestEd).Grow(1).FillWidth()
}
