package app

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// viewState is one tab of the window: the kind it shows, the filter and the
// sort over its rows, the row it chose and the detail panel it opened.
//
// The window keeps one viewState per tab, and State embeds the one it shows, so
// the view code asks s.kind and reads "the kind of the tab drawn now". Every
// write to it happens on the main thread, as every write to State does. Work
// that must reach a tab other than the one shown takes its *viewState
// explicitly instead of going through State.
type viewState struct {
	// The kind the table shows, and the namespace filter it was asked for
	// (nsValue), the one its rows came from (nsApplied) and the one the watch
	// is pointed at (ns, empty for every namespace of the cluster).
	kind      string
	nsValue   string
	nsApplied string
	ns        string
	// nsMulti holds checked namespaces when the user picks multiple namespaces;
	// 0 or 1 selected keeps nsValue in sync for single-namespace watches & pins.
	nsMulti        map[string]bool
	nsMultiVer     uint64
	nsMultiApplied uint64

	// The rows and the table showing them.
	rows         []model.Row // every row the watch holds for this tab
	shown        []model.Row // rows after the filter and the sort
	rowsDirty    bool
	query        string
	queryApplied string
	sortOrder    ui.SortOrder // the table header writes the sort here
	sortApplied  ui.SortOrder

	rowList    ui.ListState
	rowIdx     int
	lastRowIdx int
	selectedID string
	// sel holds the rows chosen past the one the table makes current: a
	// Ctrl-click adds a row, a Shift-click takes the range from the row last
	// chosen, Ctrl+A chooses the rows the filter shows, and the bar under the
	// filter acts on all of them at once.
	sel ui.Selection[string]

	// The table's columns, built once for the kind, namespace and column
	// choices they depend on rather than on every frame: colCacheGen is the
	// count of the changes to what the column menu hid.
	tableColumns   []ui.TableColumn
	colCacheKind   string
	colCacheNS     string
	colCacheShowNS bool
	colCacheGen    uint64
	// colCacheBudget is the room the columns were chosen for, in DIPs, and 0
	// when every column shows: a split pane drops what does not fit, so the
	// columns of a narrow pane are another set from a wide one's.
	colCacheBudget int

	// The detail panel on the right, open on one object of this tab.
	detail          *model.Detail
	detailOpen      bool
	detailTab       int
	drawer          float32 // width of the panel in DIPs
	yaml            editor.State
	detailEventsFor string
	detailEvents    []model.Row
	// Gateway API routes that target the Service this tab has open.
	routeReq          int
	serviceRoutesBusy bool
	serviceRoutesFor  string
	serviceRoutes     []kube.ServiceRoute
	serviceRoutesErr  string
	// Device Resources the detail panel asked for: a pod's claim states, or
	// the devices a node publishes. draKey is the object the request is for.
	draReq         int
	draBusy        bool
	draKey         string
	draErr         string
	podClaimState  map[string]string
	nodeDevices    []model.DRADevice
	nodeDevicesFor string
	detailPodsFor  string
	detailPods     []model.Row

	// The events page's own filters: the type and the reason shown, each
	// "all" until chosen, and the reason menu the rows fill.
	eventType          string
	eventReason        string
	reasonOptions      []string
	eventTypeApplied   string
	eventReasonApplied string

	// Generic status quick-filter for workloads/pods/nodes/etc.
	statusFilter        string
	statusFilterApplied string
	statusOptions       []string

	// pendingSelect is the object a jump asked this tab for, which it chooses
	// once its rows hold it; pendingSince ends the wait for one that never
	// arrives, as an object deleted since its event was written.
	// pendingLogs opens that object's logs once the row is chosen, which is
	// how Applications reaches a pod's logs.
	pendingSelect     string
	pendingOpenDetail bool
	pendingLogs       bool
	pendingSince      time.Time

	// Applications keeps the instances it grouped for this tab. appsListed is
	// false until a workload watch has listed, so an empty table is not shown
	// while the cluster is still answering or refusing the list.
	apps         map[string]appInstance
	appsListed   bool
	appsNS       string
	appsHelmSig  string
	appDetailSig string
}

// newView returns the state of a tab showing kind, empty for the tab that is
// still to be told which kind it shows.
func newView(kind string) *viewState {
	v := &viewState{
		kind:       kind,
		nsValue:    allNamespaces,
		nsApplied:  allNamespaces,
		rowIdx:     -1,
		lastRowIdx: -1,
		drawer:     400,

		eventType:    eventTypeAll,
		eventReason:  eventReasonAll,
		statusFilter: statusFilterAll,
	}
	v.yaml = editor.State{ReadOnly: true, Label: "YAML"}
	v.yaml.Buffer = editor.NewBuffer("")
	v.yaml.Buffer.SetLanguage(editor.LanguageFor("object.yaml"))
	v.rowList.Selected = &v.rowIdx
	v.rowList.Sort = &v.sortOrder
	// The table lets the user choose several rows by key: a Ctrl-click adds
	// one, a Shift-click takes a range, Ctrl+A chooses the rows in view. A
	// right click on a row already chosen keeps the choice, so its menu can act
	// on all of them.
	v.rowList.Selection = &v.sel
	v.rowList.MenuKeepsSelection = true
	// A row stands a little higher than the table's least, and its corners round
	// with the theme: a dense table reads as a wall of text otherwise.
	v.rowList.RowHeight = 30
	v.rowList.RoundRows = true
	// Rows come and go as objects do: the list follows the row it chose by ID,
	// within this tab's table alone.
	v.rowList.Key = func(row int) any {
		if row < 0 || row >= len(v.shown) {
			return nil
		}
		return v.shown[row].ID()
	}
	v.sortOrder = defaultSortFor(kind)
	return v
}

// newViews returns the tabs a window opens with: one, showing no kind yet, which
// initKinds fills with pods.
func newViews() []*viewState { return []*viewState{newView("")} }

// clearRows forgets the rows of a tab whose cluster or namespace changed: they
// are another cluster's objects, not this one's.
func (v *viewState) clearRows() {
	v.rows, v.shown, v.rowsDirty = nil, nil, true
	v.rowIdx, v.lastRowIdx, v.selectedID = -1, -1, ""
	v.sel.Clear()
	v.detail, v.detailOpen = nil, false
	v.routeReq++
	v.serviceRoutesBusy = false
	v.serviceRoutesFor = ""
	v.serviceRoutes = nil
	v.serviceRoutesErr = ""
	v.draReq++
	v.draBusy = false
	v.draKey = ""
	v.draErr = ""
	v.podClaimState = nil
	v.nodeDevices = nil
	v.nodeDevicesFor = ""
	v.apps, v.appsListed, v.appsNS, v.appsHelmSig, v.appDetailSig = nil, false, "", "", ""
}

// defaultSortFor is the order a kind's table starts in: events by when they last
// happened, newest first, so what just went wrong is at the top; everything else
// by name.
func defaultSortFor(kind string) ui.SortOrder {
	if kind == kube.KindEvents {
		return ui.SortOrder{Column: model.KeyAge, Descending: true}
	}
	return ui.SortOrder{Column: model.KeyName}
}
