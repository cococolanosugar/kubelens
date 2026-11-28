package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// serviceRouteAnswer is one listing of the Gateway API routes that target a Service.
// view is the tab that asked; flush writes the answer onto that tab even if
// another tab is showing by then.
type serviceRouteAnswer struct {
	view   *viewState
	req    int
	key    string
	routes []kube.ServiceRoute
	err    string
}

// serviceRouteSource is a connection that can list Gateway API routes for a Service.
type serviceRouteSource interface {
	RoutesForService(ctx context.Context, namespace, name string) ([]kube.ServiceRoute, error)
}

// detailTabPlan is the detail panel's tabs, in the order the panel draws them.
// Metrics stays the third tab when the object has charts, which is what
// metricsTab assumes. Routes is last, and only on a Service when the cluster
// serves at least one Gateway API route kind.
func (s *State) detailTabPlan() (tabs []string, eventsTab, manifestTab, routesTab int) {
	return s.detailTabs(s.kind, s.detail)
}

// detailTabs is detailTabPlan for one tab, so a split pane can list routes for
// the Service it shows without borrowing the other pane's tab.
func (s *State) detailTabs(kind string, detail *model.Detail) (tabs []string, eventsTab, manifestTab, routesTab int) {
	tabs = []string{s.tr("Overview"), "YAML"}
	eventsTab, manifestTab, routesTab = -1, -1, -1
	if detail != nil {
		name := detail.Kind
		if name == "" {
			name = kind
		}
		switch strings.ToLower(strings.TrimSuffix(name, "s")) {
		case "pod", "node":
			tabs = append(tabs, s.tr("Metrics"))
		}
	}
	if detail != nil && kind != kindHelm && kind != kube.KindEvents &&
		detail.Kind != "Event" && detail.Kind != "Helm release" {
		eventsTab = len(tabs)
		tabs = append(tabs, s.tr("Events"))
	}
	if kind == kindHelm && detail != nil && detail.Kind == "Helm release" {
		manifestTab = len(tabs)
		tabs = append(tabs, s.tr("Manifest"))
	}
	if s.serviceHasRoutes(detail) {
		routesTab = len(tabs)
		tabs = append(tabs, s.tr("Routes"))
	}
	return tabs, eventsTab, manifestTab, routesTab
}

// serviceHasRoutes reports whether this object is a Service and the catalog
// has a Gateway API route kind to look through.
func (s *State) serviceHasRoutes(detail *model.Detail) bool {
	if detail == nil || detail.Kind != "Service" {
		return false
	}
	for _, kind := range s.kinds {
		if kind.Group == kube.GroupGatewayAPI && kube.IsGatewayRoute(kind.KindName) {
			return true
		}
	}
	return false
}

// tickServiceRoutes lists routes for every visible Service whose Routes tab is
// open: the pane the window acts on, and the other pane of a split.
func (s *State) tickServiceRoutes() {
	s.tickRoutes(s.viewState)
	if !s.split {
		return
	}
	other := s.otherPane()
	pane := s.panes[other]
	if pane.tabIdx < 0 || pane.tabIdx >= len(pane.views) {
		return
	}
	s.tickRoutes(pane.views[pane.tabIdx])
}

// tickRoutes lists routes for one tab. One request per object: the answer
// arrives on routeAsk and flush writes it onto that tab.
func (s *State) tickRoutes(v *viewState) {
	if s.routeAsk == nil || v == nil || !v.detailOpen || v.detail == nil || v.detail.Kind != "Service" {
		return
	}
	_, _, _, routesTab := s.detailTabs(v.kind, v.detail)
	if routesTab < 0 || v.detailTab != routesTab {
		return
	}
	key := v.detail.Namespace + "/" + v.detail.Name
	if v.serviceRoutesBusy || v.serviceRoutesFor == key {
		return
	}
	v.serviceRoutes = nil
	v.serviceRoutesErr = ""
	v.serviceRoutesFor = key
	src, ok := s.src.(serviceRouteSource)
	if !ok {
		v.serviceRoutesErr = "this connection cannot list Gateway API routes"
		return
	}
	v.routeReq++
	req := v.routeReq
	v.serviceRoutesBusy = true
	ctx := s.ctx
	ch := s.routeAsk
	wake := s.wake
	namespace, name := v.detail.Namespace, v.detail.Name
	go func() {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		routes, err := src.RoutesForService(cctx, namespace, name)
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		select {
		case ch <- serviceRouteAnswer{view: v, req: req, key: key, routes: routes, err: msg}:
		case <-ctx.Done():
			return
		}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) applyServiceRoutes(answer serviceRouteAnswer) {
	v := answer.view
	if v == nil || answer.req != v.routeReq {
		return
	}
	if v.detail == nil || v.detail.Kind != "Service" || v.detail.Namespace+"/"+v.detail.Name != answer.key {
		v.serviceRoutesBusy = false
		return
	}
	v.serviceRoutes = answer.routes
	v.serviceRoutesErr = answer.err
	v.serviceRoutesBusy = false
}

// invalidateServiceRoutes drops the listing on the tab the window is showing.
// A reply already in flight fails the request check and is ignored.
func (s *State) invalidateServiceRoutes() {
	s.invalidateRoutesOn(s.viewState)
}

// invalidateAllServiceRoutes drops every tab's listing, which a new cluster
// makes stale.
func (s *State) invalidateAllServiceRoutes() {
	seen := map[*viewState]bool{}
	clear := func(v *viewState) {
		if v == nil || seen[v] {
			return
		}
		seen[v] = true
		s.invalidateRoutesOn(v)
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

func (s *State) invalidateRoutesOn(v *viewState) {
	if v == nil {
		return
	}
	v.routeReq++
	v.serviceRoutesBusy = false
	v.serviceRoutesFor = ""
	v.serviceRoutes = nil
	v.serviceRoutesErr = ""
}

// serviceRoutesTab lists Gateway API routes that target the open Service.
func (s *State) serviceRoutesTab(c *ui.Context) {
	key := ""
	if s.detail != nil {
		key = s.detail.Namespace + "/" + s.detail.Name
	}
	// The listing is asked on the next frame. Until that answer is this
	// Service's, the tab is still loading — an empty slice is also what "no
	// routes" looks like, and showing that first would flash a false empty page.
	if s.serviceRoutesFor != key || (s.serviceRoutesBusy && len(s.serviceRoutes) == 0 && s.serviceRoutesErr == "") {
		s.note(c, s.tr("Loading routes…"), s.tr("Looking up Gateway API routes that target this Service."))
		return
	}
	if len(s.serviceRoutes) == 0 {
		detail := s.serviceRoutesErr
		if detail == "" {
			detail = s.tr("No Gateway API route targets this Service.")
		}
		s.note(c, s.tr("No routes"), detail)
		return
	}
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 14).Gap(8).Children(func() {
			if s.serviceRoutesErr != "" {
				ui.Text(c, s.serviceRoutesErr).FontSize(11).TextColor(t.Danger).MaxWidth(360)
			}
			for _, route := range s.serviceRoutes {
				s.serviceRouteCard(c, route)
			}
		})
	})
}

func (s *State) serviceRouteCard(c *ui.Context, route kube.ServiceRoute) {
	t := c.Theme()
	card := ui.Column(c).Gap(3).Padding(8, 10).Radius(6).Border(1, t.Border).Background(t.Background).
		FillWidth().Tooltip("Open " + route.Kind + " " + route.Name)
	card.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, route.Kind).FontSize(11).TextColor(t.TextMuted).Shrink(0)
			name := route.Name
			if route.Namespace != "" {
				name = route.Namespace + "/" + route.Name
			}
			ui.Text(c, name).FontSize(12).Bold().TextColor(t.Accent).Grow(1).SingleLine()
			if route.Age != "" {
				ui.Text(c, route.Age).FontSize(10.5).TextColor(t.TextMuted)
			}
		})
		ui.Text(c, "Hostnames  "+route.Hostnames).FontSize(11).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, "Parent Gateways  "+route.Parents).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
	if card.Clicked() {
		s.navigateToObject(route.APIVersion, route.Kind, route.Namespace, route.Name, true)
	}
}
