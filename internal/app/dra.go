package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

const (
	draAlloc = "alloc"
	draPod   = "pod"
	draNode  = "node"
)

// draAnswer is one Device Resources read. alloc answers are for the connection
// generation they started in; pod and node answers are for one tab's request.
type draAnswer struct {
	gen     int
	view    *viewState
	req     int
	key     string
	kind    string
	err     string
	states  map[string]string
	devices []model.DRADevice
}

// sliceAllocLoader lists ResourceClaims so Resource Slice rows can count
// allocated devices. The index is stored on the connection; the main thread
// rebuilds the rows.
type sliceAllocLoader interface {
	LoadSliceAllocations(ctx context.Context) error
}

type sliceRowRebuilder interface {
	RebuildSliceRows()
}

type claimStateSource interface {
	ResourceClaimStates(ctx context.Context, namespace string, names []string) (map[string]string, error)
}

type nodeDeviceSource interface {
	NodeDevices(ctx context.Context, node string, labels map[string]string) ([]model.DRADevice, error)
}

// tickDRA starts the Device Resources reads the frame is showing: the
// allocation index while a Resource Slice table is open, and the claim state
// or node devices of an open detail panel.
func (s *State) tickDRA() {
	s.tickSliceAllocations()
	s.eachVisibleView(func(v *viewState) { s.tickDRADetail(v) })
}

func (s *State) eachVisibleView(fn func(*viewState)) {
	if s.viewState != nil {
		fn(s.viewState)
	}
	if !s.split {
		return
	}
	other := s.otherPane()
	if other < 0 || other >= len(s.panes) {
		return
	}
	pane := s.panes[other]
	if pane.tabIdx < 0 || pane.tabIdx >= len(pane.views) {
		return
	}
	fn(pane.views[pane.tabIdx])
}

func (s *State) slicesVisible() bool {
	found := false
	s.eachVisibleView(func(v *viewState) {
		if v != nil && v.kind == kube.KindResourceSlices {
			found = true
		}
	})
	return found
}

func (s *State) draKindPresent(kindName string) bool {
	for _, kind := range s.kinds {
		if kind.Group == kube.GroupDeviceResources && kind.KindName == kindName {
			return true
		}
	}
	return false
}

func (s *State) tickSliceAllocations() {
	if s.draAsk == nil || s.phase != phaseLive || s.sliceAllocBusy || s.sliceAllocGen == s.gen {
		return
	}
	if !s.slicesVisible() {
		return
	}
	if !s.draKindPresent("ResourceClaim") || !s.draKindPresent("ResourceSlice") {
		return
	}
	src, ok := s.src.(sliceAllocLoader)
	if !ok {
		return
	}
	s.sliceAllocBusy = true
	gen := s.gen
	ctx := s.ctx
	ch := s.draAsk
	wake := s.wake
	go func() {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		err := src.LoadSliceAllocations(cctx)
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		select {
		case ch <- draAnswer{gen: gen, kind: draAlloc, err: msg}:
		case <-ctx.Done():
			return
		}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) applyDRA(answer draAnswer) {
	if answer.kind == draAlloc {
		if answer.gen != s.gen {
			return
		}
		s.sliceAllocBusy = false
		s.sliceAllocGen = answer.gen
		if answer.err != "" {
			s.status = answer.err
			return
		}
		if src, ok := s.src.(sliceRowRebuilder); ok {
			src.RebuildSliceRows()
		}
		return
	}
	v := answer.view
	if v == nil || answer.req != v.draReq {
		return
	}
	v.draBusy = false
	if v.detail == nil {
		return
	}
	switch answer.kind {
	case draPod:
		if podClaimKey(v.detail) != answer.key {
			return
		}
		v.podClaimState = answer.states
		v.draErr = answer.err
	case draNode:
		if nodeDeviceKey(v.detail) != answer.key {
			return
		}
		v.nodeDevices = answer.devices
		v.nodeDevicesFor = v.detail.Name
		v.draErr = answer.err
	}
}

func (s *State) tickDRADetail(v *viewState) {
	if s.draAsk == nil || v == nil || !v.detailOpen || v.detail == nil || v.draBusy {
		return
	}
	switch v.detail.Kind {
	case "Pod":
		s.tickPodClaims(v)
	case "Node":
		s.tickNodeDevices(v)
	}
}

func (s *State) tickPodClaims(v *viewState) {
	names := podClaimNames(v.detail)
	if len(names) == 0 || !s.draKindPresent("ResourceClaim") {
		return
	}
	key := podClaimKey(v.detail)
	if v.draKey == key {
		return
	}
	src, ok := s.src.(claimStateSource)
	if !ok {
		v.draKey = key
		v.draErr = "this connection cannot list ResourceClaims"
		return
	}
	v.draReq++
	req := v.draReq
	v.draKey = key
	v.draBusy = true
	v.draErr = ""
	v.podClaimState = nil
	ctx := s.ctx
	ch := s.draAsk
	wake := s.wake
	namespace := v.detail.Namespace
	go func() {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		states, err := src.ResourceClaimStates(cctx, namespace, names)
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		select {
		case ch <- draAnswer{view: v, req: req, key: key, kind: draPod, err: msg, states: states}:
		case <-ctx.Done():
			return
		}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) tickNodeDevices(v *viewState) {
	if v.detail.Name == "" || !s.draKindPresent("ResourceSlice") {
		return
	}
	key := nodeDeviceKey(v.detail)
	if v.draKey == key {
		return
	}
	labels := detailLabelMap(v.detail)
	src, ok := s.src.(nodeDeviceSource)
	if !ok {
		v.draKey = key
		v.nodeDevicesFor = v.detail.Name
		v.nodeDevices = nil
		v.draErr = "this connection cannot list ResourceSlices"
		return
	}
	v.draReq++
	req := v.draReq
	v.draKey = key
	v.draBusy = true
	v.draErr = ""
	v.nodeDevices = nil
	v.nodeDevicesFor = ""
	ctx := s.ctx
	ch := s.draAsk
	wake := s.wake
	node := v.detail.Name
	go func() {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		devices, err := src.NodeDevices(cctx, node, labels)
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		select {
		case ch <- draAnswer{view: v, req: req, key: key, kind: draNode, err: msg, devices: devices}:
		case <-ctx.Done():
			return
		}
		if wake != nil {
			wake()
		}
	}()
}

func podClaimNames(detail *model.Detail) []string {
	if detail == nil {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	for _, claim := range detail.PodClaims {
		if claim.Claim == "" || seen[claim.Claim] {
			continue
		}
		seen[claim.Claim] = true
		names = append(names, claim.Claim)
	}
	return names
}

func podClaimKey(detail *model.Detail) string {
	if detail == nil || detail.Kind != "Pod" {
		return ""
	}
	names := podClaimNames(detail)
	if len(names) == 0 {
		return ""
	}
	return "pod:" + detail.Namespace + "/" + detail.Name + "|" + strings.Join(names, ",")
}

func nodeDeviceKey(detail *model.Detail) string {
	if detail == nil || detail.Kind != "Node" || detail.Name == "" {
		return ""
	}
	return "node:" + detail.Name
}

func detailLabelMap(detail *model.Detail) map[string]string {
	if detail == nil || len(detail.Labels) == 0 {
		return nil
	}
	out := make(map[string]string, len(detail.Labels))
	for _, label := range detail.Labels {
		out[label.Name] = label.Value
	}
	return out
}

func (s *State) invalidateDRADetail() {
	s.invalidateDRAOn(s.viewState)
}

func (s *State) invalidateAllDRA() {
	seen := map[*viewState]bool{}
	clear := func(v *viewState) {
		if v == nil || seen[v] {
			return
		}
		seen[v] = true
		s.invalidateDRAOn(v)
	}
	clear(s.viewState)
	for _, v := range s.views {
		clear(v)
	}
	for i := range s.panes {
		for _, v := range s.panes[i].views {
			clear(v)
		}
	}
}

func (s *State) invalidateDRAOn(v *viewState) {
	if v == nil {
		return
	}
	v.draReq++
	v.draBusy = false
	v.draKey = ""
	v.draErr = ""
	v.podClaimState = nil
	v.nodeDevices = nil
	v.nodeDevicesFor = ""
}

func (s *State) detailPodClaims(c *ui.Context) {
	detail := s.detail
	if detail == nil || len(detail.PodClaims) == 0 {
		return
	}
	t := c.Theme()
	s.section(c, s.tr("RESOURCE CLAIMS"))
	if s.draErr != "" {
		ui.Text(c, s.draErr).FontSize(11).TextColor(t.Danger)
	}
	for _, claim := range detail.PodClaims {
		item := claim
		state := item.State
		if item.Claim != "" {
			if got, ok := s.podClaimState[item.Claim]; ok && got != "" {
				state = got
			}
		}
		if state == "" && s.draBusy {
			state = "…"
		}
		row := ui.Row(c).Gap(8).Padding(5, 8).Radius(6).Border(1, t.Border).
			Background(t.Background).AlignItems(ui.Center).FillWidth()
		targetKind, targetName := "", ""
		switch {
		case item.Claim != "":
			targetKind, targetName = "ResourceClaim", item.Claim
			row.Tooltip("Open ResourceClaim " + item.Claim)
		case item.Source == "template" && item.Ref != "":
			targetKind, targetName = "ResourceClaimTemplate", item.Ref
			row.Tooltip("Open ResourceClaimTemplate " + item.Ref)
		}
		row.Children(func() {
			ui.Column(c).Gap(1).Grow(1).Children(func() {
				title := item.Name
				if title == "" {
					title = item.Ref
				}
				ui.Text(c, title).FontSize(12).Bold().SingleLine()
				meta := item.Source
				if item.Ref != "" {
					if meta != "" {
						meta += " · "
					}
					meta += item.Ref
				}
				if item.Containers != "" {
					if meta != "" {
						meta += " · "
					}
					meta += item.Containers
				}
				if meta != "" {
					ui.Text(c, meta).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				}
			})
			if state != "" {
				ui.Text(c, state).FontSize(11).TextColor(statusColor(t, state)).SingleLine()
			}
		})
		if targetName != "" && row.Clicked() {
			if !s.navigateToObject(kube.ResourceGroup+"/"+kube.ResourceVersion, targetKind, detail.Namespace, targetName, true) {
				s.status = targetKind + " is not in the catalog yet"
			}
		}
	}
}

func (s *State) detailNodeDevices(c *ui.Context) {
	detail := s.detail
	if detail == nil || detail.Kind != "Node" || !s.draKindPresent("ResourceSlice") {
		return
	}
	ready := s.nodeDevicesFor == detail.Name && !s.draBusy
	if !ready {
		if s.draBusy {
			t := c.Theme()
			s.section(c, s.tr("DEVICES"))
			ui.Text(c, s.tr("Loading devices…")).FontSize(11).TextColor(t.TextMuted)
		}
		return
	}
	if len(s.nodeDevices) == 0 && s.draErr == "" {
		return
	}
	s.section(c, s.tr("DEVICES"))
	if s.draErr != "" {
		ui.Text(c, s.draErr).FontSize(11).TextColor(c.Theme().Danger)
	}
	s.detailDRADeviceList(c, s.nodeDevices)
}

func (s *State) detailDRADevices(c *ui.Context, title string, devices []model.DRADevice) {
	if len(devices) == 0 {
		return
	}
	s.section(c, s.tr(title))
	s.detailDRADeviceList(c, devices)
}

func (s *State) detailDRADeviceList(c *ui.Context, devices []model.DRADevice) {
	t := c.Theme()
	for _, dev := range devices {
		item := dev
		row := ui.Column(c).Gap(2).Padding(6, 8).Radius(6).Border(1, t.Border).
			Background(t.Background).FillWidth()
		if item.Claim != "" && item.ClaimNS != "" {
			row.Tooltip("Open ResourceClaim " + item.ClaimNS + "/" + item.Claim)
		}
		row.Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Text(c, item.Name).FontSize(12).Bold().Grow(1).SingleLine()
				if item.Health != "" {
					ui.Text(c, item.Health).FontSize(10.5).TextColor(t.Warning).SingleLine().Tooltip(item.Health)
				}
			})
			var metaParts []string
			if item.Driver != "" {
				metaParts = append(metaParts, item.Driver)
			}
			if item.Pool != "" {
				metaParts = append(metaParts, item.Pool)
			}
			if meta := strings.Join(metaParts, " · "); meta != "" {
				ui.Text(c, meta).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			}
			if item.Attributes != "" {
				ui.Text(c, item.Attributes).Font("monospace").FontSize(10).TextColor(t.TextMuted)
			}
			if item.Capacity != "" {
				ui.Text(c, item.Capacity).Font("monospace").FontSize(10).TextColor(t.TextMuted).SingleLine()
			}
			if item.Taints != "" {
				ui.Text(c, item.Taints).FontSize(10.5).TextColor(t.Warning).SingleLine()
			}
			if item.Claim != "" {
				label := item.Claim
				if item.ClaimNS != "" {
					label = item.ClaimNS + "/" + item.Claim
				}
				ui.Text(c, label).FontSize(11).TextColor(t.Accent).SingleLine()
			}
		})
		if item.Claim != "" && item.ClaimNS != "" && row.Clicked() {
			if !s.navigateToObject(kube.ResourceGroup+"/"+kube.ResourceVersion, "ResourceClaim", item.ClaimNS, item.Claim, true) {
				s.status = "ResourceClaim is not in the catalog yet"
			}
		}
	}
}
