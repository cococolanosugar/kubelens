package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/model"
)

// ── The detail panel ─────────────────────────────────────────────────────

// detailPanel shows the chosen object: its headline state, an overview of it
// and its YAML.
func (s *State) detailPanel(c *ui.Context) {
	t := c.Theme()
	detail := s.detail
	if detail == nil {
		return
	}
	ui.Column(c).Width(s.drawer).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		ui.Row(c).Padding(10, 12, 4, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, detail.Name).FontSize(14).Bold().Grow(1).SingleLine()
			if ui.Button(c, "×").Width(26).Shrink(0).Tooltip("Close").Clicked() {
				s.closeDetail()
			}
		})
		ui.Row(c).Padding(0, 12, 4, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "●").FontSize(8).TextColor(statusColor(t, detail.Status))
			ui.Text(c, detail.Kind).FontSize(11).TextColor(t.TextMuted).SingleLine()
			ui.Text(c, detail.Status).FontSize(12).SingleLine()
			if detail.Namespace != "" {
				ui.Text(c, detail.Namespace).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
			ui.Spacer(c)
			ui.Text(c, detail.Age).FontSize(11).TextColor(t.TextMuted)
		})
		s.actionButtons(c)
		// An application is a group, not one object: its panel is the instance
		// and the workloads in it, with no YAML to edit.
		if detail.Kind == "Application" {
			ui.Tabs(c, &s.detailTab, s.tr("Overview"))
			ui.Divider(c)
			s.overview(c)
			return
		}
		// The metrics page is the third: the first two keep their places, so a
		// test and a habit that point at YAML point at the same page. Object
		// events sit at the end for Kubernetes objects.
		tabs, eventsTab, manifestTab, routesTab := s.detailTabPlan()
		hasMetrics := false
		if _, _, _, ok := s.metricsFor(); ok {
			hasMetrics = true
		}
		ui.Tabs(c, &s.detailTab, tabs...)
		ui.Divider(c)
		switch {
		case s.detailTab == 1:
			s.yamlTab(c)
		case hasMetrics && s.detailTab == metricsTab:
			s.metricsTab(c)
		case eventsTab >= 0 && s.detailTab == eventsTab:
			s.detailEventsTab(c)
		case manifestTab >= 0 && s.detailTab == manifestTab:
			s.manifestTab(c)
		case routesTab >= 0 && s.detailTab == routesTab:
			s.serviceRoutesTab(c)
		default:
			s.overview(c)
		}
	})
}

// overview lists the object's fields, its containers and conditions (a pod's
// own) and its labels. The fields sit in a grid of two, each label over its
// value; a container is a card of its own, because a running image and the
// restarts it has taken are one thing to read together.
func (s *State) overview(c *ui.Context) {
	detail := s.detail
	if detail == nil {
		return
	}
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 14, 14, 14).Gap(6).Children(func() {
			fields := append([]model.Label{}, detail.Fields...)
			if u, ok := s.liveUsageForRow(model.Row{Namespace: detail.Namespace, Name: detail.Name}, s.kind); ok {
				fields = append(fields,
					model.Label{Name: s.tr("Live CPU"), Value: formatCPUUsageCompact(u.CPUMillis)},
					model.Label{Name: s.tr("Live Memory"), Value: formatMemUsageCompact(u.MemBytes)},
				)
			}
			fields = append(fields, model.Label{Name: s.tr("Created"), Value: detail.Created.Format("2006-01-02 15:04:05")})
			s.fields(c, fields)

			if detail.Kind == "Application" {
				s.applicationResources(c)
			}

			s.detailNodeCapacity(c, detail)

			if len(detail.Links) > 0 {
				s.section(c, s.tr("RELATED"))
				s.detailLinks(c, detail.Links)
			}

			if detail.ReleaseNotes != "" {
				s.section(c, s.tr("RELEASE NOTES"))
				ui.Text(c, detail.ReleaseNotes).Font("monospace").FontSize(10.5).
					Padding(8, 10).Radius(6).Border(1, t.Border).Background(t.Background)
			}

			s.detailRelatedPodsSection(c, detail)

			if detail.Kind == "Node" {
				s.detailTaintsSection(c, detail)
			}

			if len(detail.Scheduling) > 0 {
				s.section(c, s.tr("SCHEDULING"))
				s.fields(c, detail.Scheduling)
			}

			if len(detail.Tolerations) > 0 {
				s.section(c, s.tr("TOLERATIONS"))
				for _, tol := range detail.Tolerations {
					ui.Text(c, tol).Font("monospace").FontSize(10.5).TextColor(t.TextMuted)
				}
			}

			if len(detail.IngressRules) > 0 {
				s.detailIngressRulesSection(c, detail)
			}

			if len(detail.NetworkPolicyRules) > 0 {
				s.section(c, s.tr("RULES"))
				for _, r := range detail.NetworkPolicyRules {
					ui.Text(c, r).Font("monospace").FontSize(10.5).TextColor(t.TextMuted).
						Padding(4, 8).Radius(5).Background(subtleSurface(t))
				}
			}

			if len(detail.PolicyRules) > 0 {
				s.detailPolicyRulesSection(c, detail)
			}

			if detail.Kind == "Secret" || len(detail.SecretData) > 0 {
				s.dataSectionHeader(c, true)
				s.secretDataCards(c, detail)
			}

			if detail.Kind == "ConfigMap" || len(detail.ConfigData) > 0 {
				s.dataSectionHeader(c, false)
				s.configDataCards(c, detail.ConfigData)
			}

			if len(detail.Ports) > 0 {
				s.section(c, s.tr("PORTS"))
				for _, port := range detail.Ports {
					s.detailPortRow(c, detail, port)
				}
			}

			if len(detail.Containers) > 0 {
				s.section(c, s.tr("CONTAINERS"))
				for _, container := range detail.Containers {
					s.containerCard(c, detail.Namespace, container)
				}
			}

			if len(detail.Volumes) > 0 {
				s.section(c, s.tr("VOLUMES"))
				for _, vol := range detail.Volumes {
					s.detailVolumeRow(c, detail.Namespace, vol)
				}
			}

			s.detailPodClaims(c)
			s.detailNodeDevices(c)
			if section := detailAPIOf(detail.Kind).DRADevicesSection; section != "" {
				s.detailDRADevices(c, section, detail.DRADevices)
			}

			if len(detail.Conditions) > 0 {
				s.section(c, s.tr("CONDITIONS"))
				for _, condition := range detail.Conditions {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(1, 0).Children(func() {
						ui.Text(c, "●").FontSize(8).TextColor(conditionColor(t, condition.Status))
						ui.Text(c, condition.Type).FontSize(12).Grow(1).SingleLine()
						ui.Text(c, condition.Status).FontSize(11).TextColor(t.TextMuted)
						if condition.Reason != "" {
							ui.Text(c, condition.Reason).FontSize(11).TextColor(t.TextMuted).SingleLine()
						}
					})
				}
			}

			if len(detail.Labels) > 0 {
				s.section(c, s.tr("LABELS"))
				for _, label := range detail.Labels {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, label.Name).Font("monospace").FontSize(10.5).TextColor(t.TextMuted).SingleLine()
						ui.Text(c, "=").FontSize(10.5).TextColor(t.TextMuted)
						ui.Text(c, label.Value).Font("monospace").FontSize(10.5).SingleLine()
					})
				}
			}

			if len(detail.Annotations) > 0 {
				s.detailAnnotationsSection(c, detail)
			}
		})
	})
}

// fields lays labels and values two to a row, each label over its value: a
// label beside its value keeps neither readable once a value wraps. The rows
// keep a gap of their own, and the cells one wider than the page's sections, so
// that a grid of eight fields reads as four pairs rather than as one block.
func (s *State) fields(c *ui.Context, fields []model.Label) {
	ui.Column(c).Gap(10).Children(func() {
		for i := 0; i < len(fields); i += 2 {
			row := i
			ui.Row(c).Gap(18).AlignItems(ui.Start).FillWidth().Children(func() {
				s.fieldCell(c, fields[row])
				if row+1 < len(fields) {
					s.fieldCell(c, fields[row+1])
					return
				}
				ui.Box(c).Grow(1)
			})
		}
	})
}

// fieldCell is one label over its value.
func (s *State) fieldCell(c *ui.Context, field model.Label) {
	t := c.Theme()
	ui.Column(c).Grow(1).Gap(3).Children(func() {
		ui.Text(c, field.Name).FontSize(10).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, field.Value).FontSize(12)
	})
}

// containerCard draws one container as a card: its name and readiness, the
// image it runs, and where it is in its life.
func (s *State) detailPortRow(c *ui.Context, detail *model.Detail, port model.PortDetail) {
	t := c.Theme()
	proto := port.Protocol
	if proto == "" {
		proto = "TCP"
	}
	ui.Row(c).Gap(8).Padding(5, 8).Radius(6).Border(1, t.Border).Background(t.Background).
		AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, fmt.Sprintf("%d/%s", port.Port, proto)).Font("monospace").FontSize(11.5).Bold().SingleLine()
		if port.Name != "" {
			ui.Text(c, port.Name).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
		if port.Target != "" {
			ui.Text(c, "→ "+port.Target).Font("monospace").FontSize(10.5).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)
		if proto == "TCP" && (detail.Kind == "Pod" || detail.Kind == "Service") {
			if ui.Button(c, "Forward").Tooltip("Forward this port to localhost").Clicked() {
				s.forwardDetailPort(detail, port)
			}
		}
	})
}

func (s *State) containerCard(c *ui.Context, namespace string, container model.ContainerDetail) {
	t := c.Theme()
	ui.Column(c).Gap(3).Padding(8, 10).Radius(6).Border(1, t.Border).
		Background(t.Background).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			dot := t.Warning
			if container.Ready {
				dot = t.Success
			}
			ui.Text(c, "●").FontSize(8).TextColor(dot)
			ui.Text(c, container.Name).FontSize(12).Bold().Grow(1).SingleLine()
			if container.Init {
				ui.Text(c, "init").FontSize(9.5).TextColor(t.TextMuted).
					Padding(1, 5).Radius(999).Background(subtleSurface(t)).SingleLine()
			}
			if container.Restarts > 0 {
				ui.Text(c, fmt.Sprintf("%d restarts", container.Restarts)).FontSize(10).
					TextColor(t.Warning).Padding(1, 6).Radius(999).
					Border(1, t.Warning.Alpha(0.4)).SingleLine()
			}
		})
		ui.Text(c, container.Image).Font("monospace").FontSize(10.5).
			TextColor(t.TextMuted).SingleLine()
		if container.State != "" {
			ui.Text(c, container.State).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
		if len(container.Mounts) > 0 {
			ui.Text(c, "MOUNTS").FontSize(9.5).Bold().TextColor(t.TextMuted).Padding(4, 0, 0, 0)
			for _, m := range container.Mounts {
				ro := ""
				if m.ReadOnly {
					ro = " (ro)"
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, m.MountPath+ro).Font("monospace").FontSize(10).Grow(1).SingleLine()
					ui.Text(c, m.Name).FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
			}
		}
		if len(container.EnvRefs) > 0 {
			ui.Text(c, "ENV").FontSize(9.5).Bold().TextColor(t.TextMuted).Padding(4, 0, 0, 0)
			limit := min(len(container.EnvRefs), 12)
			for _, env := range container.EnvRefs[:limit] {
				e := env
				if e.Kind != "" && e.RefName != "" {
					row := ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().
						Tooltip("Open " + e.Kind + " " + e.RefName)
					row.Children(func() {
						ui.Text(c, e.Name).Font("monospace").FontSize(10).TextColor(t.TextMuted).SingleLine()
						ui.Text(c, e.Source).Font("monospace").FontSize(10).TextColor(t.Accent).Grow(1).SingleLine()
					})
					if row.Clicked() {
						s.openLinkedObject(model.Link{Kind: e.Kind, Namespace: namespace, Name: e.RefName})
					}
				} else {
					ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
						ui.Text(c, e.Name).Font("monospace").FontSize(10).TextColor(t.TextMuted).SingleLine()
						ui.Text(c, e.Source).Font("monospace").FontSize(10).Grow(1).SingleLine()
					})
				}
			}
			if len(container.EnvRefs) > limit {
				ui.Text(c, fmt.Sprintf("+%d more env entries (see YAML)", len(container.EnvRefs)-limit)).
					FontSize(10).TextColor(t.TextMuted)
			}
		}
		if len(container.Probes) > 0 {
			ui.Text(c, s.tr("PROBES")).FontSize(9.5).Bold().TextColor(t.TextMuted).Padding(4, 0, 0, 0)
			for _, probe := range container.Probes {
				ui.Text(c, probe).Font("monospace").FontSize(10).TextColor(t.TextMuted)
			}
		}
	})
}

func (s *State) dataSectionHeader(c *ui.Context, isSecret bool) {
	ui.Row(c).Padding(12, 0, 2, 0).AlignItems(ui.Center).FillWidth().Children(func() {
		t := c.Theme()
		ui.Text(c, s.tr("DATA")).FontSize(10).Bold().LetterSpacing(0.8).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, s.tr("+ Add key")).Clicked() {
			s.askAddData(isSecret)
		}
	})
}

func (s *State) detailTaintsSection(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	ui.Row(c).Padding(12, 0, 2, 0).AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, fmt.Sprintf("%s (%d)", s.tr("TAINTS"), len(detail.Taints))).FontSize(10).Bold().
			LetterSpacing(0.8).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, s.tr("Edit taints…")).Clicked() {
			s.askEditTaints()
		}
	})
	if len(detail.Taints) == 0 {
		ui.Text(c, s.tr("No taints configured.")).FontSize(11).TextColor(t.TextMuted)
		return
	}
	for _, taint := range detail.Taints {
		ui.Row(c).Gap(6).Padding(4, 8).Radius(5).Background(subtleSurface(t)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, formatTaintLine(taint)).Font("monospace").FontSize(10.5).Grow(1).SingleLine()
		})
	}
}

func (s *State) detailIngressRulesSection(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	s.section(c, s.tr("RULES"))
	ui.Column(c).Gap(4).FillWidth().Children(func() {
		for _, r := range detail.IngressRules {
			rule := r
			row := ui.Row(c).Gap(6).Padding(5, 8).Radius(5).Background(subtleSurface(t)).AlignItems(ui.Center).FillWidth()
			if rule.ServiceName != "" {
				row.Tooltip("Open Service " + rule.ServiceName)
			}
			row.Children(func() {
				ui.Column(c).Gap(1).Grow(1).Children(func() {
					ui.Text(c, rule.Host+rule.Path).Font("monospace").FontSize(11).Bold().SingleLine()
					ui.Text(c, rule.PathType+" → "+rule.Backend).Font("monospace").FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
				if rule.ServiceName != "" {
					ui.Text(c, "→").FontSize(11).TextColor(t.TextMuted)
				}
			})
			if rule.ServiceName != "" && row.Clicked() {
				s.openLinkedObject(model.Link{Kind: "Service", Namespace: detail.Namespace, Name: rule.ServiceName})
			}
		}
	})
}

func (s *State) detailPolicyRulesSection(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	s.section(c, s.tr("RULES"))
	ui.Column(c).Gap(4).FillWidth().Children(func() {
		for _, rule := range detail.PolicyRules {
			ui.Column(c).Gap(2).Padding(6, 8).Radius(5).Border(1, t.Border).Background(t.Background).FillWidth().Children(func() {
				ui.Text(c, rule.Verbs).Font("monospace").FontSize(11).Bold()
				ui.Text(c, rule.APIGroups+" / "+rule.Resources).Font("monospace").FontSize(10.5).TextColor(t.TextMuted)
				if rule.ResourceNames != "" {
					ui.Text(c, "names: "+rule.ResourceNames).Font("monospace").FontSize(10).TextColor(t.TextMuted)
				}
			})
		}
	})
}

func (s *State) detailAnnotationsSection(c *ui.Context, detail *model.Detail) {
	t := c.Theme()
	key := detail.Kind + "/" + detail.Namespace + "/" + detail.Name
	expanded := len(detail.Annotations) <= 3 || s.annotationsExpanded[key]
	ui.Row(c).Padding(12, 0, 2, 0).AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, fmt.Sprintf("%s (%d)", s.tr("ANNOTATIONS"), len(detail.Annotations))).
			FontSize(10).Bold().LetterSpacing(0.8).TextColor(t.TextMuted).Grow(1)
		if len(detail.Annotations) > 3 {
			label := "Show"
			if expanded {
				label = "Hide"
			}
			if ui.Button(c, s.tr(label)).Clicked() {
				if s.annotationsExpanded == nil {
					s.annotationsExpanded = map[string]bool{}
				}
				s.annotationsExpanded[key] = !expanded
			}
		}
	})
	if !expanded {
		return
	}
	for _, ann := range detail.Annotations {
		a := ann
		ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
			ui.Text(c, a.Name).Font("monospace").FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			ui.Text(c, "=").FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c, a.Value).Font("monospace").FontSize(10.5).Grow(1).SingleLine()
		})
	}
}

func (s *State) detailVolumeRow(c *ui.Context, namespace string, vol model.VolumeDetail) {
	t := c.Theme()
	row := ui.Row(c).Gap(8).Padding(5, 8).Radius(5).Background(subtleSurface(t)).
		AlignItems(ui.Center).FillWidth()
	if vol.Kind != "" && vol.RefName != "" {
		row.Tooltip("Open " + vol.Kind + " " + vol.RefName)
	}
	row.Children(func() {
		ui.Text(c, vol.Name).FontSize(11).Bold().Width(110).Shrink(0).SingleLine()
		color := t.TextMuted
		if vol.Kind != "" && vol.RefName != "" {
			color = t.Accent
		}
		ui.Text(c, vol.Source).Font("monospace").FontSize(10.5).TextColor(color).Grow(1).SingleLine()
		if vol.Kind != "" && vol.RefName != "" {
			ui.Text(c, "→").FontSize(11).TextColor(t.TextMuted)
		}
	})
	if vol.Kind != "" && vol.RefName != "" && row.Clicked() {
		s.openLinkedObject(model.Link{Kind: vol.Kind, Namespace: namespace, Name: vol.RefName})
	}
}

// conditionColor colors what a condition says: green for a condition that
// holds, red for one that does not, gray for one that says nothing yet.
func conditionColor(t *ui.Theme, status string) ui.Color {
	switch status {
	case "True":
		return t.Success
	case "False":
		return t.Danger
	}
	return t.TextMuted
}

// section titles a group inside the panel: small, upper case, spaced, so that a
// group reads as a group without a rule of its own.
func (s *State) section(c *ui.Context, title string) {
	t := c.Theme()
	ui.Text(c, title).FontSize(10).Bold().LetterSpacing(0.8).TextColor(t.TextMuted).
		Padding(12, 0, 2, 0)
}
