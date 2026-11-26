package app

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// rolloutDialog is the page of the revisions a deployment's ReplicaSets kept:
// what each one ran, why, and the one its pods are on. Every revision but the
// current one offers to take the deployment back to it.
func (s *State) rolloutDialog(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "Rollout history · "+s.rolloutTarget.Name).FontSize(16).Bold()
	ui.Text(c, "Deployment · namespace "+s.rolloutTarget.Namespace).
		FontSize(11).TextColor(t.TextMuted).SingleLine()
	ui.Divider(c)
	ui.Scroll(c).MaxHeight(320).Children(func() {
		switch {
		case s.rolloutLoading:
			ui.Text(c, "Reading the ReplicaSets the controller kept…").FontSize(12).TextColor(t.TextMuted)
		case s.rolloutErr != "":
			ui.Text(c, s.rolloutErr).FontSize(12).TextColor(t.Danger).MaxWidth(760)
		case len(s.rollout.Revisions) == 0:
			ui.Text(c, "This deployment has no numbered revisions yet: the controller numbers them "+
				"as it rolls pods out.").FontSize(12).TextColor(t.TextMuted).MaxWidth(700)
		default:
			for _, revision := range s.rollout.Revisions {
				s.rolloutRow(c, revision)
			}
		}
	})
	if !s.rolloutLoading && s.rolloutErr == "" && s.rollout.HistoryLimit > 0 {
		// The list is only what the controller still keeps: saying so is the
		// difference between a short history and a lie about it.
		ui.Text(c, fmt.Sprintf("The controller keeps the last %d revisions (spec.revisionHistoryLimit); "+
			"the ReplicaSets of older ones, and their numbers, are gone.",
			s.rollout.HistoryLimit)).FontSize(11).TextColor(t.TextMuted).MaxWidth(760)
	}
	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if s.rolloutErr != "" {
			if ui.Button(c, "Try again").Clicked() {
				if source, ok := s.src.(RolloutSource); ok {
					s.loadRollout(source)
				}
			}
		}
		ui.Spacer(c)
		if ui.Button(c, "Close").Clicked() {
			s.closeRollout()
		}
	})
}

// rolloutRow is one revision of the history.
func (s *State) rolloutRow(c *ui.Context, revision kube.Revision) {
	t := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(3, 0).Children(func() {
		ui.Text(c, "r"+strconv.Itoa(revision.Revision)).FontSize(12).FontWeight(550).Width(44).Shrink(0)
		if revision.Current {
			ui.Badge(c, "current").FontSize(10)
		} else {
			// The same width as the badge keeps the columns under each other.
			ui.Text(c, "").Width(56).Shrink(0)
		}
		ui.Text(c, orDash(revision.Images)).FontSize(11).Width(260).Shrink(0).SingleLine()
		ui.Text(c, orDash(revision.ChangeCause)).FontSize(11).TextColor(t.TextMuted).
			Grow(1).SingleLine()
		ui.Text(c, revision.Created.Format("2006-01-02 15:04")).FontSize(11).
			TextColor(t.TextMuted).Width(120).Shrink(0)
		if kube.CanRollback(s.kind) {
			button := ui.Button(c, "Roll back…")
			if revision.Current {
				button.Disabled(true).Tooltip("The pods are on this revision already")
			} else if button.Clicked() {
				s.askRollback(revision)
			}
		}
	})
}

// orDash shows an empty cell as a dash rather than a gap.
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
