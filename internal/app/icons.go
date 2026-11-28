package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// Crisp 16x16 stroke-based monochrome icons matching Lens's Navigator sidebar.
var (
	iconSearch     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="7" cy="7" r="4.5"/><line x1="10.4" y1="10.4" x2="14" y2="14"/></svg>`))
	iconOverview   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><rect x="2" y="2" width="5" height="5" rx="1"/><rect x="9" y="2" width="5" height="5" rx="1"/><rect x="2" y="9" width="5" height="5" rx="1"/><rect x="9" y="9" width="5" height="5" rx="1"/></svg>`))
	iconApps       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="11" rx="1.5"/><path d="M2 6h12"/><circle cx="4.3" cy="4.3" r="0.6" fill="currentColor" stroke="none"/></svg>`))
	iconMetrics    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><polyline points="1.5,10 4.5,10 6.5,4 9.5,12.5 11.5,7.5 14.5,7.5"/></svg>`))
	iconNodes      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="4.5" rx="1"/><rect x="2" y="9" width="12" height="4.5" rx="1"/><circle cx="4.5" cy="4.75" r="0.6" fill="currentColor"/><circle cx="4.5" cy="11.25" r="0.6" fill="currentColor"/></svg>`))
	iconWorkloads  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="M8 1.8L13.5 5v6L8 14.2 2.5 11V5L8 1.8z"/><path d="M2.5 5L8 8.2 13.5 5M8 8.2v6"/></svg>`))
	iconConfig     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"><line x1="2" y1="4.5" x2="14" y2="4.5"/><line x1="2" y1="11.5" x2="14" y2="11.5"/><circle cx="5.5" cy="4.5" r="1.5" fill="currentColor"/><circle cx="10.5" cy="11.5" r="1.5" fill="currentColor"/></svg>`))
	iconNetwork    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="3" r="1.5"/><circle cx="3.5" cy="12.5" r="1.5"/><circle cx="12.5" cy="12.5" r="1.5"/><path d="M8 4.5v3M8 7.5l-3.5 3.8M8 7.5l3.5 3.8"/></svg>`))
	iconStorage    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4"><ellipse cx="8" cy="4" rx="5.5" ry="2"/><path d="M2.5 4v8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2V4"/><path d="M2.5 8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2"/></svg>`))
	iconDevices    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><rect x="4.2" y="4.2" width="7.6" height="7.6" rx="1.2"/><path d="M6.4 4.2V2.2M9.6 4.2V2.2M6.4 13.8V11.8M9.6 13.8V11.8M4.2 6.4H2.2M4.2 9.6H2.2M13.8 6.4H11.8M13.8 9.6H11.8"/></svg>`))
	iconNamespaces = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="M2 5.5L8 2l6 3.5-6 3.5L2 5.5z"/><path d="M2 9l6 3.5L14 9"/><path d="M2 12l6 3.2L14 12"/></svg>`))
	iconEvents     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.8"/><polyline points="8,4.8 8,8 10.6,9.5"/></svg>`))
	iconHelm       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"><circle cx="8" cy="8" r="4.5"/><circle cx="8" cy="8" r="1.5"/><line x1="8" y1="1.5" x2="8" y2="14.5"/><line x1="1.5" y1="8" x2="14.5" y2="8"/></svg>`))
	iconAccess     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="M8 2L13 4v3.8c0 3.2-2.1 5.4-5 6.4-2.9-1-5-3.2-5-6.4V4l5-2z"/></svg>`))
	iconCustom     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="M6.5 2.5h3v2a1.5 1.5 0 0 1 0 3v0h3v3h-2a1.5 1.5 0 0 0-3 0v3h-4v-11h3z"/></svg>`))
	iconSidebar    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="11" rx="1.5"/><line x1="6" y1="2.5" x2="6" y2="13.5"/></svg>`))
	iconClusters   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><rect x="2" y="2" width="5" height="5" rx="1"/><rect x="9" y="2" width="5" height="5" rx="1"/><rect x="2" y="9" width="5" height="5" rx="1"/><rect x="9" y="9" width="5" height="5" rx="1"/></svg>`))
	iconBack       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><polyline points="10,3.5 5.5,8 10,12.5"/></svg>`))
	iconForward    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><polyline points="6,3.5 10.5,8 6,12.5"/></svg>`))
	iconColumns    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="11" rx="1.5"/><line x1="6" y1="2.5" x2="6" y2="13.5"/><line x1="10" y1="2.5" x2="10" y2="13.5"/></svg>`))
	iconCreate     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><line x1="8" y1="3" x2="8" y2="13"/><line x1="3" y1="8" x2="13" y2="8"/></svg>`))
	iconLogs       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"><line x1="3" y1="4" x2="13" y2="4"/><line x1="3" y1="8" x2="11" y2="8"/><line x1="3" y1="12" x2="9" y2="12"/></svg>`))
	iconTerminal   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><polyline points="3.5,5 6.5,8 3.5,11"/><line x1="8.5" y1="11" x2="12.5" y2="11"/></svg>`))
	iconForwardNet = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><polyline points="9,3.5 13,7.5 9,11.5"/><line x1="3" y1="7.5" x2="13" y2="7.5"/><line x1="3" y1="12.5" x2="8" y2="12.5"/></svg>`))
	iconBell       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M4.2 6.8a3.8 3.8 0 1 1 7.6 0c0 3.2 1.2 4.3 1.2 4.3H3s1.2-1.1 1.2-4.3z"/><path d="M6.6 13.1a1.5 1.5 0 0 0 2.8 0"/></svg>`))
)

func catalogGroupIcon(group string) *ui.SVG {
	if rule, ok := catalogGroupRuleOf(group); ok {
		if icon := catalogIconByID(rule.Icon); icon != nil {
			return icon
		}
	}
	switch group {
	case kube.GroupWorkloads:
		return iconWorkloads
	case kube.GroupConfig:
		return iconConfig
	case kube.GroupNetwork:
		return iconNetwork
	case kube.GroupStorage:
		return iconStorage
	case "Helm":
		return iconHelm
	case kube.GroupAccess:
		return iconAccess
	case "Custom Resources":
		return iconCustom
	default:
		return iconCustom
	}
}

func catalogIconByID(id string) *ui.SVG {
	switch id {
	case catalogIconNetwork:
		return iconNetwork
	case catalogIconDevices:
		return iconDevices
	default:
		return nil
	}
}

func catalogKindIcon(kind kube.Kind) *ui.SVG {
	switch kind.Name {
	case kindClusterOverview, kindWorkloadsOverview:
		return iconOverview
	case kindApplications:
		return iconApps
	case kindClusterMetrics:
		return iconMetrics
	case kube.KindNodes:
		return iconNodes
	case kube.KindNamespaces:
		return iconNamespaces
	case kube.KindEvents:
		return iconEvents
	}
	if strings.EqualFold(kind.Group, "Helm") {
		return iconHelm
	}
	return nil
}
