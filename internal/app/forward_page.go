package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/store"
)

// kindPortForwards is the Network -> Port Forwarding management page listing
// active sessions and saved forwarding rules persisted in config.json.
const kindPortForwards = "Port Forwarding"

func portForwardsKind() kube.Kind {
	return kube.Kind{Name: kindPortForwards, KindName: "Port forwarding", Group: kube.GroupNetwork}
}

func (s *State) saveForwardRule(namespace, target, remote string, local int) {
	target = strings.TrimSpace(target)
	remote = strings.TrimSpace(remote)
	if target == "" || remote == "" {
		s.status = "target and remote port are required"
		return
	}
	if namespace != "" && !strings.Contains(target, "/") {
		target = namespace + "/" + target
	} else if namespace != "" && strings.HasPrefix(target, "svc/") && strings.Count(target, "/") == 1 {
		target = "svc/" + namespace + "/" + strings.TrimPrefix(target, "svc/")
	}
	rule := store.SavedForward{
		Context:   s.active,
		Namespace: namespace,
		Target:    target,
		Remote:    remote,
		Local:     local,
	}
	for _, existing := range s.savedForwards {
		if existing.Context == rule.Context && existing.Target == rule.Target &&
			existing.Remote == rule.Remote && existing.Local == rule.Local {
			s.status = "forward rule already saved"
			return
		}
	}
	s.savedForwards = append(s.savedForwards, rule)
	s.persist()
	s.status = "saved port forward rule " + rule.Target
}

func (s *State) deleteForwardRule(idx int) {
	if idx < 0 || idx >= len(s.savedForwards) {
		return
	}
	rule := s.savedForwards[idx]
	s.savedForwards = append(s.savedForwards[:idx], s.savedForwards[idx+1:]...)
	s.persist()
	s.status = "removed port forward rule " + rule.Target
}

func (s *State) startSavedForward(rule store.SavedForward) {
	tab := s.openForward()
	tab.pod = rule.Target
	tab.remote = rule.Remote
	if rule.Local > 0 {
		tab.local = strconv.Itoa(rule.Local)
	} else {
		tab.local = ""
	}
	s.startForwardFromForm(tab)
}

func (s *State) activeForwardTab() *forwardTab {
	for _, tab := range s.tabs {
		if ft, ok := tab.(*forwardTab); ok {
			return ft
		}
	}
	return nil
}

func (s *State) portForwardsBody(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(16, 18).Gap(14).FillWidth().Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, s.tr("Port Forwarding")).FontSize(18).Bold()
					ui.Text(c, s.tr("Active port forwards and saved rules for ")+s.clusterName()).
						FontSize(11).TextColor(t.TextMuted)
				})
			})

			// Quick add & start bar.
			ui.Row(c).Gap(8).Padding(10, 12).Radius(8).Border(1, t.Border).Background(t.Surface).
				AlignItems(ui.End).FillWidth().Children(func() {
				ui.TextInput(c, &s.pfDraftTarget).Width(240).Label(s.tr("Pod or service")).Placeholder("ns/pod or svc/ns/name")
				ui.TextInput(c, &s.pfDraftRemote).Width(90).Label(s.tr("Port")).Placeholder("8080")
				ui.TextInput(c, &s.pfDraftLocal).Width(90).Label(s.tr("Local port")).Placeholder("any")
				if ui.PrimaryButton(c, s.tr("Start")).Clicked() {
					tab := s.openForward()
					tab.pod = s.pfDraftTarget
					tab.remote = s.pfDraftRemote
					tab.local = s.pfDraftLocal
					s.startForwardFromForm(tab)
				}
				if ui.Button(c, s.tr("Save rule")).Clicked() {
					local, _ := parseLocalPort(s.pfDraftLocal)
					s.saveForwardRule("", s.pfDraftTarget, s.pfDraftRemote, local)
				}
			})

			// Section 1: Active forwards.
			ui.Column(c).Gap(8).Padding(12, 14).Radius(8).Border(1, t.Border).Background(t.Surface).
				FillWidth().Children(func() {
				ui.Text(c, s.tr("Active forwards")).FontSize(12.5).Bold()
				ft := s.activeForwardTab()
				if ft == nil || len(ft.sessions) == 0 {
					ui.Text(c, s.tr("No active port forwards in this session.")).FontSize(11.5).TextColor(t.TextMuted)
				} else {
					for _, sess := range ft.sessions {
						session := sess
						dot := t.Success
						switch {
						case session.ended || session.stopped:
							dot = t.TextMuted
						case session.err != "":
							dot = t.Danger
						}
						ui.Row(c).Gap(8).Padding(6, 8).Radius(6).Background(t.Background).
							AlignItems(ui.Center).FillWidth().Children(func() {
							ui.Text(c, "●").FontSize(8).TextColor(dot)
							ui.Text(c, session.target()).FontSize(12).Bold().Grow(1).SingleLine()
							ui.Text(c, session.localAddress()).Font("monospace").FontSize(11.5).SingleLine()
							ui.Text(c, session.state()).FontSize(11).TextColor(t.TextMuted).SingleLine()
							if session.local > 0 && !session.stopped && !session.ended && session.err == "" {
								if ui.Button(c, "Open").Clicked() {
									s.openForwardBrowser(session)
								}
							}
							if ui.Button(c, s.tr("Save")).Clicked() {
								tgt := session.pod
								if session.service != "" {
									tgt = "svc/" + session.service
									if session.namespace != "" {
										tgt = "svc/" + session.namespace + "/" + session.service
									}
								} else if session.namespace != "" {
									tgt = session.namespace + "/" + session.pod
								}
								rem := strconv.Itoa(session.remote)
								if session.remoteName != "" {
									rem = session.remoteName
								}
								s.saveForwardRule("", tgt, rem, session.local)
							}
							if session.forward != nil && !session.stopped {
								if ui.Button(c, "Stop").Clicked() {
									session.forward.Stop()
									session.stopped = true
									s.status = "stopped forwarding " + session.target()
								}
							}
						})
					}
				}
			})

			// Section 2: Saved rules for the current cluster.
			ui.Column(c).Gap(8).Padding(12, 14).Radius(8).Border(1, t.Border).Background(t.Surface).
				FillWidth().Children(func() {
				ui.Text(c, s.tr("Saved rules")).FontSize(12.5).Bold()
				shown := 0
				for i, rule := range s.savedForwards {
					if rule.Context != "" && s.active != "" && rule.Context != s.active {
						continue
					}
					shown++
					idx := i
					r := rule
					localLabel := "auto"
					if r.Local > 0 {
						localLabel = fmt.Sprintf("127.0.0.1:%d", r.Local)
					}
					ui.Row(c).Gap(8).Padding(6, 8).Radius(6).Background(t.Background).
						AlignItems(ui.Center).FillWidth().Children(func() {
						ui.Text(c, r.Target+":"+r.Remote).FontSize(12).Bold().Grow(1).SingleLine()
						ui.Text(c, "→ "+localLabel).Font("monospace").FontSize(11).TextColor(t.TextMuted).SingleLine()
						if ui.Button(c, s.tr("Start")).Clicked() {
							s.startSavedForward(r)
						}
						if ui.Button(c, s.tr("Delete")).Clicked() {
							s.deleteForwardRule(idx)
						}
					})
				}
				if shown == 0 {
					ui.Text(c, s.tr("No saved rules for this cluster yet.")).FontSize(11.5).TextColor(t.TextMuted)
				}
			})
		})
	})
}
