// Package app holds the state of the main window and the views that show it.
package app

import (
	"cmp"
	"context"
	"fmt"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/metrics"
	"github.com/xushc/kubelens/internal/model"
	"github.com/xushc/kubelens/internal/store"
)

// allNamespaces is the filter choice that watches every namespace.
const allNamespaces = "All namespaces"

// statusFilterAll shows every status in non-Event resource tables.
const statusFilterAll = "All statuses"

// phase is how the window stands with its cluster.
type phase int

const (
	phaseConnecting phase = iota
	phaseLive
	phaseError
	phaseNoContext
)

// clusterHealth remembers what the window last saw from one kubeconfig context,
// so switching away does not erase whether a cluster was live or failed to
// dial.
type clusterHealth struct {
	phase phase
	err   string
}

// Source is the live data behind the window: the real one watches a cluster
// through client-go, tests use a fake.
type Source interface {
	// Take returns the rows to show and whether anything changed since the
	// last call.
	Take() ([]model.Row, bool)
	// SetKind watches another resource kind.
	SetKind(kind string)
	// SetNamespace narrows the watch to one namespace, or every namespace
	// when ns is empty.
	SetNamespace(ns string)
	// Namespaces lists the namespaces the watch may choose from.
	Namespaces() []string
	// Synced reports whether the watch has listed what it watches: until it
	// has, an empty table means "not yet".
	Synced() bool
	// Detail reads one object the watch holds, with its YAML, for the panel:
	// called when the panel opens, not per frame.
	Detail(namespace, name string) (model.Detail, bool)
	// TakeOf returns what a watch the window does not show holds, for the pane
	// on the other side of a split: it reads the cluster while the window acts
	// on the other pane.
	TakeOf(kind, namespace string) ([]model.Row, bool)
	// Warm keeps a watch open for a kind and namespace the window does not
	// show, so that pane reads the cluster too. It reports whether the kind is
	// one the cluster serves.
	Warm(kind, namespace string) bool
	// Close stops the watch.
	Close() error
}

// A kube connection is what the window shows when it is live.
var _ Source = (*kube.Connection)(nil)

// Fetcher opens a context and returns its live data. Tests inject their own,
// so no test needs a cluster.
type Fetcher func(ctx context.Context, contextName string) (Source, error)

// dialResult is what a background dial brings back to the main thread.
type dialResult struct {
	gen int
	src Source
	err error
}

type navEntry struct {
	kind    string
	nsValue string
}

type noticeItem struct {
	at    time.Time
	level string
	text  string
}

// discoveredKinds is what a cluster answered when asked which resource kinds of
// its own it serves.
type discoveredKinds struct {
	gen   int
	kinds []kube.Kind
	err   string
}

// State is everything the main window shows: its view is a function of it.
// Only the main thread writes it: background work reports through results,
// which the view takes once per frame.
type State struct {
	contexts   []kube.Context
	active     string // the context the window is looking at
	contextErr string

	contextIdx       int
	lastContext      int
	clustersFolded   bool
	clusterQuery     string
	lastClusterQuery string
	clusterStatus    map[string]clusterHealth
	disconnected     bool
	clustersOpen     bool
	clustersQuery    string
	switchTarget     int

	// The connection, dialled in the background so the window never blocks.
	ctx        context.Context
	cancel     context.CancelFunc
	dial       Fetcher
	dialOpts   func(ctx context.Context, contextName string, opts kube.ConnectOptions) (Source, error)
	wake       func() // asks for a frame; set by the shell
	quit       func() // ends the app; set by the shell
	results    chan dialResult
	discovered chan discoveredKinds
	gen        int
	src        Source
	phase      phase
	connErr    string
	nsWarning  string
	// connectedAt is when the cluster answered, so the window can tell a
	// cluster that is still listing from one that never will.
	connectedAt time.Time
	// themeDark is whether the theme drawn last is a dark one: the terminal of a
	// dock tab takes its own palette from that side of the window's theme.
	themeDark bool

	// connectingAt is when the dial of the context shown started, so the status
	// bar can say how long it has been trying rather than "connecting" forever.
	connectingAt time.Time

	// The namespace choices of this cluster, shared by every tab; the choice
	// of one tab lives in its viewState.
	nsOptions []string

	// The tabs, and the one shown: the embedded viewState is that tab's, so
	// the view code reads s.kind, s.rows and the rest of the tab it draws.
	*viewState
	views  []*viewState
	tabIdx int

	// The split: whether the window shows two panes, the share of the room
	// the first one takes, the pane the window acts on, and the tabs of the
	// pane it does not act on. The pane it acts on keeps its tabs in views
	// above, so the view code reads them the way it always did.
	split        bool
	splitPct     float32
	lastSplitPct float32
	paneActive   int
	panes        [2]paneState
	// pendingPane is the pane a click landed in, made the active one between
	// frames: a pane cannot change under a frame that is drawing it.
	pendingPane int
	// pendingMove is a tab let go over the other pane's strip, moved when the
	// frame that saw it is done: both panes' tabs are not the ones the view
	// code reads while one of them draws.
	pendingMove *tabMove
	// drawing is the pane this frame is drawing, which the tab strip and the
	// table read to know which pane a click landed in.
	drawing int
	// paneRowSeen is the row each pane last had chosen, so a click on a row of
	// the pane the window does not act on is noticed and that pane takes it.
	paneRowSeen [2]int
	// restoredPanes is what the settings said each pane showed, left first:
	// the window opens split on them (restoreSplit).
	restoredPanes []store.Pane
	// tableWidth is the room the table of the pane drawn last had, in DIPs, as
	// the frame that drew it measured: a split pane chooses fewer columns than
	// a whole window (columnBudget).
	tableWidth float32

	// UI language code ("en", "zh-CN", "zh-TW"); empty defaults to English.
	lang langCode

	// Navigation sidebar collapse state and browser-like view history.
	sidebarCollapsed bool
	navBack          []navEntry
	navForward       []navEntry
	navigating       bool

	// Notification Center history fed from status updates and connection errors.
	notices            []noticeItem
	unreadNotices      int
	noticesOpen        bool
	lastNoticedStatus  string
	lastNoticedConnErr string

	// The resource kinds the sidebar catalogs, from the shipped table and what
	// the cluster defines.
	kinds  []kube.Kind
	groups []kindGroup

	// The catalog's headings a person opened, by name: a heading left out of it
	// starts folded, so the sidebar is a list of groups rather than of every
	// kind the cluster has (settings.go keeps them).
	expanded map[string]bool

	// Cluster Hotbar: ordered context names pinned to the leftmost vertical rail,
	// with named Hotbar profiles for grouping clusters.
	hotbar            []string
	hotbarProfiles    []store.HotbarProfile
	activeHotbar      string
	hotbarProfileOpen bool
	hotbarProfileNew  string

	// Sidebar catalog search box state.
	catalogSearchOpen bool
	catalogQuery      string
	chartsQuery       string

	// Columns the column menu hid, by kind and key, and the count of the
	// changes to them: the table's column list is cached against it.
	hidden    map[string]map[string]bool
	hiddenGen uint64

	// What the window keeps between runs: where it hands its settings, the
	// namespace each context was left on, and the Prometheus its metrics read.
	// A window a test builds has no saver and keeps them in memory alone.
	saver        func(store.Config)
	storer       *store.Store
	savedNS      map[string]string
	clusterPrefs map[string]store.ClusterPrefs
	prometheus   string

	clusterPrefsOpen    bool
	clusterPrefsTarget  string
	clusterPrefsDraft   clusterPrefsForm
	annotationsExpanded map[string]bool
	// configPath is where those settings are kept, which the settings page
	// names so a person can find the file behind it.
	configPath string
	// The kubeconfig files the window reads, in the order it reads them, as the
	// settings page lists them; loader reads the context list again after a
	// change, so a path added takes effect without a restart.
	kubeconfigs   []string
	kubeNew       string
	kubeDirs      []string
	kubeDirNew    string
	kubeDirsOpen  bool
	kubeProblems  []string
	kubeErr       string
	loader        func() ([]kube.Context, string, error)
	pasteKubeOpen bool
	pasteKubeName string
	pasteKubeYAML string
	pasteKubeDir  string
	pasteKubeErr  string

	// The Helm releases of the cluster: helm runs on demand rather than watching
	// the cluster, so a tab reads them when it comes forward and after a change,
	// and keeps what each release was given for the panel and the upgrade page.
	helm           HelmSource
	helmPath       string
	helmErr        string
	helmReady      bool
	helmLoading    bool
	helmListErr    string
	helmListedFor  string
	helmReleases   []helm.Release
	helmValues     map[string]string
	helmManifests  map[string]string
	helmNotes      map[string]string
	helmManifestEd editor.State
	helmAt         time.Time
	helmAnswers    chan helmAnswer

	// The chart repositories helm knows, and the page that adds and removes
	// them: what the last read answered, and what the page is doing now.
	helmRepos      []helm.Repo
	helmReposReady bool
	helmReposAt    time.Time
	helmReposErr   string
	helmReposBusy  bool
	reposOpen      bool
	repoNewName    string
	repoNewURL     string
	repoErr        string
	repoNote       string
	repoBusy       bool
	// repoConfirm is the repository the page asks about removing: helm has no
	// undo for a removal, so it asks once.
	repoConfirm string

	// The install page: the repository and chart a new release comes from, the
	// release to make, and the values to render it with.
	installOpen       bool
	installRepo       string
	installChart      string
	installVersion    string
	installName       string
	installNamespace  string
	installValues     editor.State
	installCharts     []helm.ChartEntry
	installVersions   []helm.ChartEntry
	installErr        string
	installSearching  bool
	installChecked    string
	installResult     helm.Result
	installReadme     string
	installPreviewing bool
	installChecking   bool
	installBusy       bool

	// The upgrade page's way into a repository: the chart its release came
	// from, the versions a repository offers of it, and the version chosen.
	upgradeVersion   string
	upgradeRepo      string
	upgradeVersions  []helm.ChartEntry
	upgradePickErr   string
	upgradeSearching bool

	// The upgrade page: the release, the chart to render it from, the values
	// edited, and what the dry run said about them.
	upgradeOpen     bool
	upgradeTarget   helm.Release
	upgradeChart    string
	upgradeValues   editor.State
	upgradeDiff     editor.DiffState
	upgradeDiffOpen bool
	upgradeText     string
	upgradeErr      string
	upgradeChecked  string
	upgradeResult   helm.Result
	upgradePassed   bool
	upgradeChecking bool
	upgradeBusy     bool

	// The history page: a release's revisions, and the revision the page asks to
	// confirm when it was opened to roll back.
	historyOpen     bool
	historyTarget   helm.Release
	historyRevs     []helm.Revision
	historyErr      string
	historyLoading  bool
	historyRollback bool
	historyConfirm  int
	historyBusy     bool

	// The rollout history of the deployment the panel shows: the revisions its
	// ReplicaSets remember, read from the background because the watch does not
	// hold them.
	rolloutOpen    bool
	rolloutTarget  actionTarget
	rollout        kube.Rollout
	rolloutErr     string
	rolloutLoading bool
	rolloutBusy    bool
	rolloutAnswers chan rolloutAnswer

	// The welcome page of a first run, and whether it was answered: the mark
	// rides in the settings file, so a window that ran before opens on its
	// table instead.
	onboarded   bool
	onboarding  bool
	onboardCtx  string
	onboardProm string
	onboardErr  string

	// The appearance the window draws in (theme.go): the preset chosen in the
	// settings page, the dark preset used when following a dark desktop, and
	// whether the system's light or dark decides for it.
	themeChoice  themeChoice
	darkChoice   themeChoice
	followSystem bool

	// selectionMark is the accent the window draws in before the table's own
	// themed subtree tints it (theme.go): the bar in front of a chosen name is
	// drawn in the real accent, which the tinted subtree would hide.
	selectionMark ui.Color

	// The settings page: whether it is open, the Prometheus typed into it and
	// what testing that address answered, from the background.
	settingsOpen bool
	settingsProm string
	settingsHelm string
	settingsErr  string
	promTesting  bool
	promTestMsg  string
	promTestOK   bool
	promTests    chan promTest

	// The update page: the shell's updater, the version this build runs, the
	// newer one a check found, and the answers the background brings on the
	// channels of their own.
	updater         Updater
	version         string
	updateChecks    chan updateCheckResult
	updateTicks     chan updateTick
	updateInstalls  chan updateInstallResult
	updatePending   PendingUpdate
	updatePhase     string
	updateVersion   string
	updateNotes     string
	updateErr       string
	updatePct       float64
	updateCheckedAt time.Time

	// queued holds what a context menu chose: its items run between frames,
	// after the frame that built the menu, so nothing moves while it draws.
	queued []func(c *ui.Context)

	// The metrics page: the Prometheus the window reads, what it answered of
	// the object the panel shows, and the channel the background brings it on.
	prom            *metrics.Client
	promAutoLabel   string
	promAutoGen     int
	promDiscovering bool
	promDiscs       chan promDiscovery
	metrics         metricCharts
	metricAsk       chan metricAnswer
	metricGen       int
	// routeAsk carries Gateway API route listings back to the main thread.
	// Each tab keeps the listing it asked for.
	routeAsk chan serviceRouteAnswer
	// draAsk carries Device Resources listings: the claim allocation index
	// behind Resource Slice rows, and the claim state or node devices a
	// detail panel asked for. sliceAllocGen is the connection generation the
	// index was built for.
	draAsk         chan draAnswer
	sliceAllocBusy bool
	sliceAllocGen  int
	// metricsWindowIdx is the window the charts cover, an index into
	// metricsWindows; the settings file keeps its label.
	metricsWindowIdx int
	// The cluster page: what it answered, and the channel it comes back on.
	cluster        clusterMetrics
	clusterAsk     chan clusterAnswer
	liveMetrics    model.ClusterMetricsSnapshot
	liveAsk        chan liveMetricsAnswer
	liveAsked      time.Time
	liveBusy       bool
	savedForwards  []store.SavedForward
	pfDraftTarget  string
	pfDraftRemote  string
	pfDraftLocal   string
	secretRevealed map[string]bool

	status string

	// The frame that could not be drawn, and how many have failed: the window
	// shows the report rather than dying, and stops offering to draw again
	// after crashLimit failures. crashShown stays set even when the report could
	// not be written, so a window that cannot log still shows the page.
	// openFolder is how the shell shows a directory in the desktop's file
	// manager.
	crashShown  bool
	crashReport string
	crashFrames int
	openFolder  func(path string)
	openURL     func(url string)

	// The desktop's dialogs, and what they answered: only the shell may show
	// one, and a dialog blocks until it is answered, so it runs on a goroutine
	// and answers on a channel the frame drains.
	pickPaths     func(title string, multiple bool) ([]string, error)
	saveFile      func(name string, data []byte) (string, error)
	detachWindow  func(title string, draw func(*ui.Context), onClose func()) func()
	detachedTabs  []detachedTab
	dialogAnswers chan dialogAnswer

	// Phase 3: Pod file copy & RBAC inspector dialogs.
	rbacAnswers    chan rbacAnswer
	rbacOpen       bool
	rbacNamespace  string
	rbacRules      []kube.AccessRule
	rbacIncomplete bool
	rbacLoading    bool
	rbacErr        string
	cpAnswers      chan cpAnswer
	cpOpen         bool
	cpNamespace    string
	cpPod          string
	cpContainer    string
	cpRemotePath   string
	cpLocalPath    string
	cpUploadMode   bool
	cpBusy         bool
	cpErr          string
	cpMsg          string

	// focusFilter and focusCatalog ask the next frame to put the keyboard in
	// the filter field or in the catalog, which Ctrl+F and Ctrl+T set.
	// catalogWalk opens every catalog heading while the keyboard walks it,
	// without touching what a person folded.
	focusFilter  bool
	focusCatalog bool
	catalogWalk  bool

	// The bottom dock: a tab per stream, the tab shown, whether the dock is
	// open and whether it takes the window, and the share of the window the
	// table keeps. Tabs live until they are closed, or the cluster they read is
	// left.
	tabs     []dockTab
	tab      int
	dockOpen bool
	dockFull bool
	dockPct  float32

	// Cluster Overview dashboard filters (node scope & primary time-series metric).
	overviewScope  string
	overviewMetric int

	// openings carries the streams the background opened back to the main
	// thread, as results carries the dialled connections; execs carries the
	// sessions a terminal runs in.
	openings chan logOpened
	execs    chan termOpened
	forwards chan forwardOpened
	actions  chan actionResult
	// batches carries the answers of a change over several chosen rows back to
	// the main thread, one object at a time.
	batches chan batchProgress

	// The dialog about a change to the cluster, and what it will do.
	confirm   confirm
	modalOpen bool
	target    actionTarget
	typed     string
	actionErr string

	// The objects a dialog about several of them acts on, the one the run
	// reached last, and what the cluster refused: a batch keeps its dialog shut
	// only when every object went.
	batchRows     []model.Row
	batchDone     int
	batchTotal    int
	batchName     string
	batchErrList  []string
	batchRunning  bool
	batchFinished bool

	// The command palette (Ctrl+K): whether it is open, what is typed, the
	// match Enter would run, and the list showing them.
	paletteOpen  bool
	paletteQuery string
	paletteIdx   int
	paletteList  ui.ListState
	// recentCommands is what the palette was used for lately, newest first:
	// the settings file keeps it, so the second run of the day is shorter.
	recentCommands []string

	// The create dialog: what to make, what to call it, and the template the
	// form writes until the user edits it.
	creating    bool
	createKind  string
	createName  string
	createNS    string
	createEdit  editor.State
	createDirty bool
	createErr   string

	// The YAML tab's edit: the object being changed, the dry run that checked
	// it, and the diff the user confirms before it is written.
	yamlEdit   editor.State
	editing    bool
	yamlErr    string
	previewing bool
	// pending is the object the cluster checked, and pendingVerb and
	// pendingWho say what writing it does and what to call it afterwards.
	pending     kube.ApplyOptions
	pendingVerb string
	pendingWho  string
	// diff is the change the user confirms: its two sides, whether the check
	// passed (commit), and what the cluster said about it.
	diff     editor.DiffState
	diffOld  string
	diffNew  string
	diffOpen bool
	diffErr  string
	commit   bool
	// conflict says the cluster refused the write because another manager owns
	// fields of the object. The diff then offers to take them over, and only
	// that offer forces the write (docs/UI.md §6.2).
	conflict  bool
	applyBusy bool
	applies   chan applyOutcome
	// editBase is the object the edit began from, and checkLive the cluster's
	// version the check passed against: an object newer than either is a change
	// that arrived meanwhile, which is merged rather than written over
	// (merge.go).
	editBase  map[string]any
	checkLive map[string]any
	// changed is the object that arrived while the edit was open, with the
	// fields it changed; merge is the three-way merge of it with the edit, and
	// the fields both sides changed differently.
	changedOpen    bool
	changedLive    map[string]any
	changedFields  []string
	mergeOpen      bool
	mergeConflicts []kube.MergeConflict
	mergeChoice    map[string]string
	mergeErr       string
}

// kindGroup is one heading of the sidebar's catalog, with the kinds under it.
// direct marks top-level items (e.g. Overview, Nodes, Namespaces, Events) shown
// directly without a collapsible heading; dynamic marks CRD API groups grouped
// under Custom Resources at the bottom.
type kindGroup struct {
	name    string
	direct  bool
	dynamic bool
	kinds   []kube.Kind
	idx     int // the chosen kind of the group, -1 for none
	last    int // the choice last acted on
	list    ui.ListState
}

// New reads the kubeconfig and the settings of the last run, and returns the
// state of the main window.
func New() *State {
	s := newState(kube.LoadContexts, dialCluster)
	s.dialOpts = dialClusterWithOptions
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx, s.cancel = ctx, cancel
	s.loadSettings()
	return s
}

// loadSettings reads what the window remembered from its last run. Settings it
// cannot read cost it that memory, never its start: a missing or unreadable file
// is a first run, and the window says so in the status line rather than refusing
// to open.
func (s *State) loadSettings() {
	path, err := store.Path()
	if err != nil {
		return
	}
	s.configPath = path
	cfg, st, err := store.Open(path)
	if st != nil {
		s.storer, s.saver = st, st.Save
	}
	if err != nil {
		s.status = "settings: " + err.Error()
	}
	s.useSettings(cfg)
}

// dialCluster opens a context through client-go, and asks the cluster which
// kinds of its own it serves before handing the window a connection: the first
// live frame then already draws the whole catalog, instead of asking for a
// frame of its own while the window is barely up.
func dialCluster(ctx context.Context, name string) (Source, error) {
	return dialClusterWithOptions(ctx, name, kube.ConnectOptions{})
}

func dialClusterWithOptions(ctx context.Context, name string, opts kube.ConnectOptions) (Source, error) {
	conn, err := kube.ConnectWithOptions(ctx, name, opts)
	if err != nil {
		return nil, err
	}
	// A cluster that will not say what it serves still browses what Kubelens
	// ships: discovery is a bonus, not a condition of connecting.
	conn.Discover(ctx)
	return conn, nil
}

// newState is New with its kubeconfig source and its cluster dialler injected,
// so tests need no kubeconfig and no cluster.
func newState(load func() ([]kube.Context, string, error), dial Fetcher) *State {
	s := &State{
		ctx:            context.Background(),
		dial:           dial,
		results:        make(chan dialResult, 4),
		openings:       make(chan logOpened, 4),
		execs:          make(chan termOpened, 4),
		forwards:       make(chan forwardOpened, 4),
		actions:        make(chan actionResult, 4),
		batches:        make(chan batchProgress, 16),
		applies:        make(chan applyOutcome, 4),
		metricAsk:      make(chan metricAnswer, 2),
		routeAsk:       make(chan serviceRouteAnswer, 4),
		draAsk:         make(chan draAnswer, 4),
		clusterAsk:     make(chan clusterAnswer, 2),
		liveAsk:        make(chan liveMetricsAnswer, 2),
		promTests:      make(chan promTest, 2),
		promDiscs:      make(chan promDiscovery, 2),
		updateChecks:   make(chan updateCheckResult, 2),
		updateTicks:    make(chan updateTick, 8),
		updateInstalls: make(chan updateInstallResult, 2),
		helmAnswers:    make(chan helmAnswer, 16),
		helmValues:     map[string]string{},
		helmManifests:  map[string]string{},
		helmNotes:      map[string]string{},
		helmManifestEd: editor.State{Label: "Manifest", ReadOnly: true, Buffer: editor.NewBuffer("")},
		rolloutAnswers: make(chan rolloutAnswer, 4),
		dialogAnswers:  make(chan dialogAnswer, 4),
		rbacAnswers:    make(chan rbacAnswer, 2),
		cpAnswers:      make(chan cpAnswer, 4),
		dockPct:        67,
		hidden:         map[string]map[string]bool{},
		savedNS:        map[string]string{},
		clusterStatus:  map[string]clusterHealth{},
		switchTarget:   -1,
	}
	s.nsOptions = []string{allNamespaces}
	s.themeChoice, s.darkChoice, s.followSystem = themePaper, themeGraphite, true
	s.views, s.tabIdx = newViews(), 0
	s.viewState = s.views[0]
	s.splitPct, s.lastSplitPct = 50, 50
	s.pendingPane = -1
	s.paneRowSeen = [2]int{-1, -1}
	s.wireMenus(s.views[0])
	s.initKinds()
	s.loader = load
	s.reload(load)
	return s
}

// initKinds builds the sidebar's catalog and shows the first kind, pods. The Helm
// releases close the catalog: they are the cluster's too, and reach their rows
// through helm rather than through a watch.
func (s *State) initKinds() {
	s.kinds = shippedKinds()
	s.groups = kindGroups(s.kinds)
	s.kind = ""
	s.setKind(kube.KindPods)
}

// shippedKinds is the catalog Kubelens itself knows, in Lens 2024 sidebar order,
// before dynamic CRD kinds are discovered from the cluster.
func shippedKinds() []kube.Kind {
	all := kube.Kinds()
	out := make([]kube.Kind, 0, len(all)+7)
	out = append(out, clusterOverviewKind(), applicationsKind(), clusterMetricsKind())
	insertedWorkloads := false
	insertedHelm := false
	insertedPortForwards := false
	for _, k := range all {
		if !insertedWorkloads && k.Group == kube.GroupWorkloads {
			out = append(out, workloadsOverviewKind())
			insertedWorkloads = true
		}
		if !insertedPortForwards && k.Group == kube.GroupStorage {
			out = append(out, portForwardsKind())
			insertedPortForwards = true
		}
		if !insertedHelm && k.Group == kube.GroupAccess {
			out = append(out, helmChartsKind(), helmKind())
			insertedHelm = true
		}
		out = append(out, k)
	}
	if !insertedPortForwards {
		out = append(out, portForwardsKind())
	}
	if !insertedHelm {
		out = append(out, helmChartsKind(), helmKind())
	}
	return out
}

func isNonWatchKind(name string) bool {
	switch name {
	case kindHelm, kindHelmCharts, kindClusterOverview, kindWorkloadsOverview, kindClusterMetrics, kindPortForwards, kindApplications:
		return true
	default:
		return false
	}
}

// kindGroups lists the catalog in Lens 2024 sidebar order: contiguous
// top-level direct cluster items (Overview/Nodes at the top, Namespaces/Events
// below Storage) appear without collapsible headings, while collapsible headings
// merge by group name so each heading appears once.
func kindGroups(kinds []kube.Kind) []kindGroup {
	groups := make([]kindGroup, 0, 10)
	at := make(map[string]int, 8)
	for _, kind := range kinds {
		if kind.Group == kube.GroupCluster {
			if n := len(groups); n > 0 && groups[n-1].direct {
				groups[n-1].kinds = append(groups[n-1].kinds, kind)
				continue
			}
			groups = append(groups, kindGroup{name: kind.Group, direct: true, idx: -1, last: -1, kinds: []kube.Kind{kind}})
			continue
		}
		if i, ok := at[kind.Group]; ok {
			groups[i].kinds = append(groups[i].kinds, kind)
			if catalogDynamic(kind) {
				groups[i].dynamic = true
			}
			continue
		}
		at[kind.Group] = len(groups)
		groups = append(groups, kindGroup{name: kind.Group, dynamic: catalogDynamic(kind), idx: -1, last: -1, kinds: []kube.Kind{kind}})
	}
	// Gateway API sits beside Network, and Device Resources beside Storage.
	// The pointer into each group's selection is taken after the move, so it
	// addresses the group where the sidebar actually draws it.
	groups = placeGroupAfter(groups, kube.GroupGatewayAPI, kube.GroupNetwork)
	groups = placeGroupAfter(groups, kube.GroupDeviceResources, kube.GroupStorage)
	for i := range groups {
		groups[i].list.Selected = &groups[i].idx
	}
	return groups
}

// catalogDynamic reports whether a kind is filed under Custom Resources.
// Gateway API and Device Resources are dynamic objects, but Lens gives each
// its own heading.
func catalogDynamic(kind kube.Kind) bool {
	return kind.Dynamic && kind.Group != kube.GroupGatewayAPI && kind.Group != kube.GroupDeviceResources
}

// placeGroupAfter moves the group named name to sit immediately after the
// group named after. A missing group leaves the catalog as it is.
func placeGroupAfter(groups []kindGroup, name, after string) []kindGroup {
	idx := -1
	for i, group := range groups {
		if group.name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return groups
	}
	moved := groups[idx]
	groups = append(groups[:idx], groups[idx+1:]...)
	at := len(groups)
	for i, group := range groups {
		if group.name == after {
			at = i + 1
			break
		}
	}
	groups = append(groups, kindGroup{})
	copy(groups[at+1:], groups[at:])
	groups[at] = moved
	return groups
}

// setKind shows another resource kind: the watch of the kind left behind stops,
// and its rows stay until the new kind lists.
func (s *State) setKind(name string) {
	if name == s.kind {
		return
	}
	kind, ok := s.kindInfo(name)
	if !ok {
		return
	}
	s.recordNav(s.kind, s.nsValue)
	s.kind = name
	s.markKindChosen(name)
	s.closeDetail()
	s.rows, s.shown, s.rowsDirty = nil, nil, true
	s.rowIdx, s.lastRowIdx, s.selectedID = -1, -1, ""
	s.sortOrder = s.defaultSort()
	s.status = "showing " + name
	// The Helm pages and overview/metrics pages are read on demand rather than
	// watched, so there is no kind to point the watch connection at.
	if s.src != nil && !isNonWatchKind(name) {
		s.src.SetKind(kind.Name)
	}
	if name == kindHelmCharts {
		s.loadRepos(false)
		s.takeOnlyRepo()
	}
}

// markKindChosen leaves one kind of the catalog chosen, the one shown.
func (s *State) markKindChosen(name string) {
	for i := range s.groups {
		group := &s.groups[i]
		group.idx = -1
		for j, kind := range group.kinds {
			if kind.Name == name {
				group.idx = j
			}
		}
		group.last = group.idx
	}
}

// kindInfo finds a kind by name.
func (s *State) kindInfo(name string) (kube.Kind, bool) {
	for _, kind := range s.kinds {
		if kind.Name == name {
			return kind, true
		}
	}
	return kube.Kind{}, false
}

// resourceOf is where the API serves a kind of the catalog: the connection
// knows the kinds its cluster defines, and the shipped ones are in the package
// table a test can read without a cluster.
func (s *State) resourceOf(name string) (schema.GroupVersionResource, bool) {
	if src, ok := s.src.(interface {
		Resource(string) (schema.GroupVersionResource, bool)
	}); ok {
		if resource, found := src.Resource(name); found {
			return resource, true
		}
	}
	return kube.KindResource(name)
}

// kindShown is the kind the table shows now.
func (s *State) kindShown() kube.Kind {
	kind, _ := s.kindInfo(s.kind)
	return kind
}

// clusterScoped reports whether the kind shown lives outside any namespace, as
// nodes do: the namespace filter does not apply to it.
func (s *State) clusterScoped() bool { return s.kindShown().ClusterScoped }

// defaultSort is the order the table starts in for the kind shown.
func (s *State) defaultSort() ui.SortOrder { return defaultSortFor(s.kind) }

// reload fills the context list from load.
func (s *State) reload(load func() ([]kube.Context, string, error)) {
	contexts, current, err := load()
	if err != nil {
		s.contexts, s.contextErr = nil, err.Error()
		s.phase = phaseNoContext
		s.status = "kubeconfig: " + err.Error()
		s.syncContextIndex()
		return
	}
	s.contexts, s.contextErr = contexts, ""
	s.active = current
	if s.active == "" && len(contexts) > 0 {
		s.active = contexts[0].Name
	}
	// Keep the list's choice on the active context, and do not treat that
	// initial choice as a click.
	s.syncContextIndex()
	if len(contexts) == 0 {
		s.phase = phaseNoContext
		s.status = "no contexts in kubeconfig"
		return
	}
	s.status = fmt.Sprintf("%d contexts · not connected yet", len(contexts))
	s.ensureHotbar()
}

// Start connects to the active context. The window shows "connecting" while
// the cluster answers, so a dead API server never freezes it.
func (s *State) Start() {
	if s.contextErr != "" || len(s.contexts) == 0 {
		s.phase = phaseNoContext
		return
	}
	s.connect(s.active)
}

// SetWake hands the state the way to ask the shell for a frame.
func (s *State) SetWake(wake func()) { s.wake = wake }

// SetQuit hands the state the way to end the app, which Ctrl+Q and the tray's
// Quit both take.
func (s *State) SetQuit(quit func()) { s.quit = quit }

// Close drops the connection and cancels the work behind it, after writing the
// settings the window changed last.
func (s *State) Close() {
	s.gen++
	if s.src != nil {
		s.src.Close()
		s.src = nil
	}
	s.closeAllTabs()
	if s.cancel != nil {
		s.cancel()
	}
	s.closeSettings()
}

// connect dials name in the background. A newer connect makes an older one's
// result stale, which the generation says.
func (s *State) connect(name string) {
	s.gen++
	gen := s.gen
	if s.src != nil {
		s.src.Close()
		s.src = nil
	}
	s.disconnected = false
	s.navBack, s.navForward = nil, nil
	s.phase, s.connErr = phaseConnecting, ""
	s.connectingAt = time.Now()
	if s.clusterStatus != nil {
		s.clusterStatus[name] = clusterHealth{phase: phaseConnecting}
	}
	s.syncContextIndex()
	// The metrics of the cluster left behind are not the new one's, and neither
	// is what its own page answered.
	s.forgetMetrics()
	s.invalidateAllServiceRoutes()
	s.sliceAllocBusy = false
	s.sliceAllocGen = 0
	s.invalidateAllDRA()
	s.cluster = clusterMetrics{}
	s.liveMetrics, s.liveAsked, s.liveBusy = model.ClusterMetricsSnapshot{}, time.Time{}, false
	s.promAutoLabel, s.promAutoGen, s.promDiscovering = "", 0, false
	s.syncPrometheusClient()
	// The namespace this context was left on, in the tab the window shows; a
	// namespace the cluster no longer has is dropped when it lists.
	if ns := s.savedNS[name]; ns != "" {
		s.nsValue, s.nsApplied = ns, ns
	} else if defNS := strings.TrimSpace(s.clusterPref(name).DefaultNamespace); defNS != "" {
		s.nsValue, s.nsApplied = defNS, defNS
	}
	// Every tab's rows are another cluster's objects, not this one's.
	for _, v := range s.views {
		v.clearRows()
	}
	// The logs of the cluster left behind are not the new one's logs.
	s.closeAllTabs()
	// Nor are its own resource kinds part of the next cluster's catalog.
	s.kinds = shippedKinds()
	s.groups = kindGroups(s.kinds)
	if _, ok := s.kindInfo(s.kind); !ok {
		s.kind = ""
		s.setKind(kube.KindPods)
	} else {
		s.markKindChosen(s.kind)
	}
	s.status = "connecting to " + s.clusterDisplayName(name) + "…"
	ctx, dial, dialOpts := s.ctx, s.dial, s.dialOpts
	opts := s.connectOptionsFor(name)
	go func() {
		var (
			src Source
			err error
		)
		if dialOpts != nil {
			src, err = dialOpts(ctx, name, opts)
		} else {
			src, err = dial(ctx, name)
		}
		s.results <- dialResult{gen: gen, src: src, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
		// The burst of starting up is over: hand its pages back to the system, so an
		// idle window costs what it shows rather than what it read on the way.
		debug.FreeOSMemory()
	}()
}

// reconnect dials the context shown again, as F5 does: a watch that stopped, a
// list that failed and a laptop that slept all leave a window that looks live
// and reads nothing, and starting the connection over is the way back.
func (s *State) reconnect() {
	if s.active == "" {
		s.status = "no context to reconnect to"
		return
	}
	s.connect(s.active)
	// connect names the context it dials; a reconnect says it is one, so a
	// person who pressed F5 reads that the window heard them.
	s.status = "reconnecting to " + s.active + "…"
}

// applyDial takes what a background dial brought.
func (s *State) applyDial(r dialResult) {
	if r.gen != s.gen {
		// The user moved on to another context while this one connected.
		if r.src != nil {
			r.src.Close()
		}
		return
	}
	if r.err != nil {
		s.phase, s.connErr = phaseError, r.err.Error()
		if s.clusterStatus != nil {
			s.clusterStatus[s.active] = clusterHealth{phase: phaseError, err: r.err.Error()}
		}
		s.status = "connection failed"
		s.logError("connecting to the cluster", r.err)
		return
	}
	s.src = r.src
	s.phase = phaseLive
	if s.clusterStatus != nil {
		s.clusterStatus[s.active] = clusterHealth{phase: phaseLive}
	}
	s.connectedAt = time.Now()
	s.nsWarning = ""
	// A cluster whose credentials may not list namespaces still works: the
	// filter keeps "all namespaces" and the empty state says why (DESIGN §8).
	if nsErr, ok := r.src.(interface{ NamespaceError() string }); ok {
		s.nsWarning = nsErr.NamespaceError()
		if s.nsWarning != "" {
			// The cluster's credentials may not list namespaces: the window
			// keeps working, and the reason it shows goes to the log too.
			crashlog.Errorf("listing namespaces: %s", s.nsWarning)
		}
	}
	s.nsOptions = append([]string{allNamespaces}, s.mergeAccessibleNamespaces(s.active, r.src.Namespaces())...)
	if len(s.clusterPref(s.active).AccessibleNamespaces) > 0 && s.nsWarning != "" {
		s.nsWarning = ""
	}
	// Tabs outlive a change of context: one left watching another cluster's
	// namespace would ask this cluster for objects it cannot list.
	dropped := s.dropForeignNamespaces()
	// The fresh connection watches pods until it is told otherwise.
	if s.kind != kube.KindPods && !isNonWatchKind(s.kind) {
		r.src.SetKind(s.kind)
	}
	// helm answers for the context the window just opened, not for the one the
	// kubeconfig marks current.
	s.connectHelm(s.active)
	s.watchNamespace(true)
	s.status = ""
	if dropped > 0 {
		// The namespace the tab showed is another cluster's: saying so beats a
		// table that quietly switched to every namespace.
		s.status = fmt.Sprintf("%d tab(s) showed a namespace %s does not have: every namespace now", dropped, s.active)
	}
	// The kinds the cluster defines joined its catalog while it answered;
	// they join the window's catalog here, in the same frame as the rows.
	if lister, ok := r.src.(interface{ Kinds() []kube.Kind }); ok {
		s.addKinds(lister.Kinds())
	}
	if s.prom == nil && strings.TrimSpace(s.prometheus) == "" {
		s.startPromDiscovery(false)
	}
}

// dropForeignNamespaces points every tab whose filter names a namespace this
// cluster does not have back at every namespace, and reports how many tabs it
// moved. A tab is the window's, not the context's: the one left in another
// cluster's namespace would ask this cluster for objects it cannot list, which
// is an empty table and a watch that fails, rather than a table.
func (s *State) dropForeignNamespaces() int {
	moved := s.dropForeignIn(s.views)
	// The tabs of the pane the window does not act on are this cluster's too.
	for i := range s.panes {
		if i == s.paneActive {
			continue
		}
		moved += s.dropForeignIn(s.panes[i].views)
	}
	return moved
}

// dropForeignIn points the tabs of one strip whose filter names a namespace
// this cluster does not have back at every namespace, and reports how many it
// moved.
func (s *State) dropForeignIn(views []*viewState) int {
	moved := 0
	for _, v := range views {
		if len(v.nsMulti) > 0 {
			for ns := range v.nsMulti {
				if !slices.Contains(s.nsOptions, ns) {
					delete(v.nsMulti, ns)
					moved++
				}
			}
			switch len(v.nsMulti) {
			case 0:
				v.nsValue, v.nsApplied, v.ns = allNamespaces, allNamespaces, ""
			case 1:
				for ns := range v.nsMulti {
					v.nsValue, v.nsApplied, v.ns = ns, ns, ns
				}
			default:
				v.nsValue, v.nsApplied, v.ns = allNamespaces, allNamespaces, ""
			}
			v.nsMultiVer++
			v.clearRows()
			continue
		}
		if v.nsValue == allNamespaces || v.nsValue == "" || slices.Contains(s.nsOptions, v.nsValue) {
			continue
		}
		// nsApplied is where the rows came from, so the next frame does not
		// treat the change as one the user made and re-point the watch twice.
		v.nsValue, v.nsApplied, v.ns = allNamespaces, allNamespaces, ""
		v.clearRows()
		moved++
	}
	return moved
}

func (s *State) addKinds(kinds []kube.Kind) {
	added := 0
	for _, kind := range kinds {
		if _, ok := s.kindInfo(kind.Name); ok {
			continue
		}
		s.kinds = append(s.kinds, kind)
		added++
		hidden := s.hiddenFor(kind.Name)
		for _, column := range kind.Columns {
			if column.Priority > 0 {
				hidden[column.Key()] = true
			}
		}
		s.hiddenGen++
	}
	if added == 0 {
		return
	}
	s.groups = kindGroups(s.kinds)
	s.markKindChosen(s.kind)
	s.status = fmt.Sprintf("found %d more resource kinds", added)
}

// watchNamespace points the watch at the namespace the filter chose. force
// starts the watch of a fresh connection, whose rows are not yet set.
func (s *State) watchNamespace(force bool) {
	if s.nsValue != s.nsApplied {
		if s.nsValue == allNamespaces || s.nsValue == "" {
			if len(s.nsMulti) <= 1 {
				s.nsMulti = nil
			}
		} else {
			s.nsMulti = map[string]bool{s.nsValue: true}
		}
	}
	ns := s.effectiveWatchNamespace()
	if !force && ns == s.ns {
		s.nsApplied = s.nsValue
		s.nsMultiApplied = s.nsMultiVer
		s.rowsDirty = true
		return
	}
	s.ns = ns
	if s.src != nil {
		s.src.SetNamespace(ns)
	}
	// The rows of the namespace left behind do not belong in the new table.
	s.rows, s.shown, s.rowsDirty = nil, nil, true
	s.rowIdx, s.lastRowIdx, s.selectedID = -1, -1, ""
	s.closeDetail()
	s.nsApplied = s.nsValue
	s.nsMultiApplied = s.nsMultiVer
	// The namespace filter is what the next run opens with.
	s.rememberNamespace()
	// helm lists per namespace, so a tab whose filter changed asks again.
	if s.kind == kindHelm {
		s.loadHelm(false)
	}
}

// flush applies what the background brought: the result of a dial and the rows
// the watch collected. The view is the only writer of the state, so every write
// happens on the main thread, and a storm of watch events costs one rebuild per
// frame rather than one per event (DESIGN §4.2).
func (s *State) flush() {
	for drained := false; !drained; {
		select {
		case r := <-s.results:
			s.applyDial(r)
		default:
			drained = true
		}
	}
	for drained := false; !drained; {
		select {
		case answer := <-s.metricAsk:
			s.applyMetrics(answer)
		default:
			drained = true
		}
	}
	for drained := false; !drained; {
		select {
		case answer := <-s.routeAsk:
			s.applyServiceRoutes(answer)
		default:
			drained = true
		}
	}
	// Allocation answers land before Take, so a Resource Slice table rebuilt
	// from the new index is the one this frame draws.
	for drained := false; !drained; {
		select {
		case answer := <-s.draAsk:
			s.applyDRA(answer)
		default:
			drained = true
		}
	}
	for drained := false; !drained; {
		select {
		case answer := <-s.clusterAsk:
			s.applyClusterMetrics(answer)
		default:
			drained = true
		}
	}
	s.flushPromTests()
	s.flushUpdates()
	s.flushHelm()
	s.flushRollout()
	s.flushLiveMetrics()
	s.flushPhase3()
	// Non-watch pages (Helm, Overview, Metrics, Port Forwarding) read via their
	// own sources rather than the informer watch.
	if s.src != nil && !isNonWatchKind(s.kind) {
		if rows, changed := s.src.Take(); changed {
			s.rows, s.rowsDirty = rows, true
			// A split pane showing the same kind and namespace reads what the
			// window read: both panes then live, one watch behind them.
			s.mirrorRows()
			// A panel left open follows its pod as the cluster changes it.
			s.refreshDetail()
		}
	}
	if s.nsValue != s.nsApplied || s.nsMultiVer != s.nsMultiApplied {
		s.watchNamespace(false)
	}
	s.flushStreams()
	s.flushBatch()
	s.refresh()
	s.resolvePending()
	s.tickMetrics()
	s.tickClusterMetrics()
	s.tickLiveMetrics()
	s.tickServiceRoutes()
	s.tickDRA()
}

// refresh applies the filter and the sort, when either or the rows changed.
func (s *State) refresh() {
	// A Helm tab's rows are the releases read for the namespace its filter
	// chose: helm has no watch, so the table is derived from what the last read
	// brought.
	if s.kind == kindHelm {
		if next := helmRowsOf(s.helmReleases, s.nsValue); helmRowsChanged(s.rows, next) {
			s.rows, s.rowsDirty = next, true
		}
	}
	if s.kind == kindApplications {
		s.syncApplications()
	}
	if !s.rowsDirty && s.query == s.queryApplied && s.sortOrder == s.sortApplied &&
		s.eventType == s.eventTypeApplied && s.eventReason == s.eventReasonApplied &&
		s.statusFilter == s.statusFilterApplied {
		return
	}
	s.queryApplied, s.sortApplied = s.query, s.sortOrder
	s.eventTypeApplied, s.eventReasonApplied = s.eventType, s.eventReason
	s.statusFilterApplied = s.statusFilter

	if s.kind == kube.KindEvents {
		s.reasonOptions = reasonMenu(s.rows)
		if filter := eventReasonFilter(s.eventReason); filter != "" && !slices.Contains(s.reasonOptions, filter) {
			// The rows no longer hold the reason chosen: the page shows every
			// reason again rather than an empty list with no way back.
			s.eventReason = eventReasonAll
			s.eventReasonApplied = eventReasonAll
		}
		s.statusOptions = nil
	} else {
		if s.reasonOptions != nil {
			s.reasonOptions = nil
		}
		s.statusOptions = statusMenu(s.rows)
		if sf := statusFilterValue(s.statusFilter); sf != "" && !slices.Contains(s.statusOptions, sf) {
			s.statusFilter = statusFilterAll
			s.statusFilterApplied = statusFilterAll
		}
	}

	query := strings.ToLower(strings.TrimSpace(s.query))
	eventType, eventReason := s.eventFilters()
	statusWant := statusFilterValue(s.statusFilter)
	shown := s.shown[:0]
	for _, row := range s.rows {
		if len(s.nsMulti) > 1 && !s.nsMulti[row.Namespace] {
			continue
		}
		if query != "" && !matches(row, query) {
			continue
		}
		if eventType != "" && row.Status != eventType {
			continue
		}
		if eventReason != "" && row.Value(model.KeyReason) != eventReason {
			continue
		}
		if statusWant != "" && !strings.EqualFold(row.Status, statusWant) {
			continue
		}
		shown = append(shown, row)
	}
	sort.SliceStable(shown, func(i, j int) bool {
		order := compare(shown[i], shown[j], s.sortOrder.Column)
		if s.sortOrder.Descending {
			return order > 0
		}
		return order < 0
	})
	s.shown = shown
	s.rowsDirty = false
	// A chosen row that the filter or the cluster took away is no longer
	// something a batch could act on.
	s.pruneSelection()

	if s.rowIdx >= len(s.shown) {
		s.rowIdx = len(s.shown) - 1
	}
	if s.rowIdx < -1 {
		s.rowIdx = -1
	}
}

// matches reports whether the row passes the filter: supports plain substrings
// (name, namespace, status, labels) as well as space-separated key=value,
// l:key=value, label:key=value, ns=value, and s:status expressions.
func matches(row model.Row, query string) bool {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return true
	}
	for _, term := range terms {
		if !matchTerm(row, term) {
			return false
		}
	}
	return true
}

func matchTerm(row model.Row, term string) bool {
	switch {
	case strings.HasPrefix(term, "label:"):
		return matchLabelExpr(row.Labels, strings.TrimPrefix(term, "label:"))
	case strings.HasPrefix(term, "l:"):
		return matchLabelExpr(row.Labels, strings.TrimPrefix(term, "l:"))
	case strings.HasPrefix(term, "status:"):
		return strings.Contains(strings.ToLower(row.Status), strings.TrimPrefix(term, "status:"))
	case strings.HasPrefix(term, "s:"):
		return strings.Contains(strings.ToLower(row.Status), strings.TrimPrefix(term, "s:"))
	case strings.HasPrefix(term, "ns="):
		return strings.Contains(strings.ToLower(row.Namespace), strings.TrimPrefix(term, "ns="))
	case strings.HasPrefix(term, "namespace="):
		return strings.Contains(strings.ToLower(row.Namespace), strings.TrimPrefix(term, "namespace="))
	}
	if strings.Contains(term, "=") {
		return matchLabelExpr(row.Labels, term)
	}
	if strings.Contains(strings.ToLower(row.Name), term) ||
		strings.Contains(strings.ToLower(row.Namespace), term) ||
		strings.Contains(strings.ToLower(row.Status), term) {
		return true
	}
	for k, v := range row.Labels {
		if strings.Contains(strings.ToLower(k), term) || strings.Contains(strings.ToLower(v), term) {
			return true
		}
	}
	return false
}

func matchLabelExpr(labels map[string]string, expr string) bool {
	if expr == "" || len(labels) == 0 {
		return false
	}
	key, val, hasEq := strings.Cut(expr, "=")
	for k, v := range labels {
		kl := strings.ToLower(k)
		if key != "" && !strings.Contains(kl, key) {
			continue
		}
		if !hasEq || val == "" {
			return true
		}
		if strings.Contains(strings.ToLower(v), val) {
			return true
		}
	}
	return false
}

func statusMenu(rows []model.Row) []string {
	seen := make(map[string]bool, 8)
	out := make([]string, 1, 9)
	out[0] = statusFilterAll
	for _, r := range rows {
		if r.Status == "" || seen[r.Status] {
			continue
		}
		seen[r.Status] = true
		out = append(out, r.Status)
	}
	sort.Strings(out[1:])
	return out
}

func statusFilterValue(choice string) string {
	if choice == "" || choice == statusFilterAll {
		return ""
	}
	return choice
}

// compare orders two rows by a column's key: counts, shares and durations as
// numbers, age by creation, everything else as text.
func compare(a, b model.Row, key string) int {
	switch key {
	case model.KeyAge, model.KeyLastSeen:
		return a.Created.Compare(b.Created)
	case model.KeyNamespace:
		return strings.Compare(a.Namespace, b.Namespace)
	}
	left, right := a.Value(key), b.Value(key)
	if l, ok := sortValue(left); ok {
		if r, ok := sortValue(right); ok {
			return cmp.Compare(l, r)
		}
	}
	return strings.Compare(left, right)
}

// sortValue reads a cell as a number when it is one: a count, a "ready/total"
// share, or a duration as kubectl writes it. Cells that are not numbers sort as
// text.
func sortValue(cell string) (float64, bool) {
	if n, err := strconv.ParseFloat(cell, 64); err == nil {
		return n, true
	}
	if ready, total, ok := strings.Cut(cell, "/"); ok {
		first, err1 := strconv.ParseFloat(ready, 64)
		second, err2 := strconv.ParseFloat(total, 64)
		if err1 == nil && err2 == nil && second > 0 {
			return first / second, true
		}
	}
	return 0, false
}

// number reads a count cell, zero when it is not one.
func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// activate makes context i the one the window looks at, and connects to it.
func (s *State) activate(i int) {
	if i < 0 || i >= len(s.contexts) {
		return
	}
	if name := s.contexts[i].Name; name != s.active || s.disconnected {
		s.active = name
		s.ensureHotbar()
		// The context the window looks at is what the next run opens.
		s.persist()
		s.connect(name)
	}
}

// selectRow records the chosen row, for the detail panel and the status line.
func (s *State) selectRow() {
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		s.selectedID = ""
		return
	}
	row := s.shown[s.rowIdx]
	s.selectedID = row.ID()
	s.status = fmt.Sprintf("%s · %s", row.Name, row.Status)
}

// namespaceLabel is the filter's choice as the filter bar shows it.
func (s *State) namespaceLabel() string {
	if len(s.nsMulti) > 1 {
		return fmt.Sprintf("%d namespaces", len(s.nsMulti))
	}
	if s.nsValue == allNamespaces {
		return "all namespaces"
	}
	return s.nsValue
}

func (s *State) namespaceDropdownLabel() string {
	if len(s.nsMulti) > 1 {
		return fmt.Sprintf("%d namespaces", len(s.nsMulti))
	}
	if s.nsValue == "" {
		return allNamespaces
	}
	return s.nsValue
}

func (s *State) namespaceTooltip() string {
	if len(s.nsMulti) <= 1 {
		return "Filter by one or more namespaces"
	}
	names := make([]string, 0, len(s.nsMulti))
	for ns := range s.nsMulti {
		names = append(names, ns)
	}
	sort.Strings(names)
	return "Namespaces: " + strings.Join(names, ", ")
}

func (s *State) effectiveWatchNamespace() string {
	if len(s.nsMulti) > 1 {
		return ""
	}
	if len(s.nsMulti) == 1 {
		for ns := range s.nsMulti {
			return ns
		}
	}
	return watchedNamespace(s.nsValue)
}

func (s *State) isNamespaceChecked(ns string) bool {
	if ns == allNamespaces {
		return len(s.nsMulti) == 0 && s.nsValue == allNamespaces
	}
	if len(s.nsMulti) > 0 {
		return s.nsMulti[ns]
	}
	return s.nsValue == ns
}

func (s *State) toggleNamespace(ns string) {
	if ns == allNamespaces {
		s.nsMulti = nil
		s.nsValue = allNamespaces
		s.nsMultiVer++
		s.rowsDirty = true
		s.status = "namespace: " + s.namespaceLabel()
		return
	}
	if s.nsMulti == nil {
		s.nsMulti = map[string]bool{}
		if s.nsValue != "" && s.nsValue != allNamespaces {
			s.nsMulti[s.nsValue] = true
		}
	}
	if s.nsMulti[ns] {
		delete(s.nsMulti, ns)
	} else {
		s.nsMulti[ns] = true
	}
	switch len(s.nsMulti) {
	case 0:
		s.nsMulti = nil
		s.nsValue = allNamespaces
	case 1:
		for only := range s.nsMulti {
			s.nsValue = only
		}
	default:
		s.nsValue = allNamespaces
	}
	s.nsMultiVer++
	s.rowsDirty = true
	s.status = "namespace: " + s.namespaceLabel()
}

func (s *State) namespaceMenu(m *ui.Menu) {
	s.checkItem(m, allNamespaces, s.isNamespaceChecked(allNamespaces), false, func(*ui.Context) {
		s.toggleNamespace(allNamespaces)
	})
	if len(s.nsOptions) <= 1 {
		return
	}
	m.Separator()
	for _, ns := range s.nsOptions[1:] {
		name := ns
		s.checkItem(m, name, s.isNamespaceChecked(name), false, func(*ui.Context) {
			s.toggleNamespace(name)
		})
	}
}

// synced reports whether the watch has listed the pods it watches.
func (s *State) synced() bool {
	// The Helm tab has listed its releases when helm answered, not when a watch
	// synced: it has none.
	if s.kind == kindHelm {
		return s.helmReady
	}
	// Applications has no watch of its own. Once the grouping has run, or the
	// list has had long enough to fail, the bar should not stay on "syncing".
	if s.kind == kindApplications {
		return s.appsListed || (s.src != nil && time.Since(s.connectedAt) >= 5*time.Second)
	}
	return s.src != nil && s.src.Synced()
}

// ── The detail panel ─────────────────────────────────────────────────────

// openDetail reads the chosen object into the panel. A click on another row
// while the panel is open reads that one instead.
func (s *State) openDetail() {
	if s.kind == kindHelm {
		s.openHelmDetail()
		return
	}
	if s.kind == kindApplications {
		s.openApplicationDetail()
		return
	}
	if s.src == nil || s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		return
	}
	row := s.shown[s.rowIdx]
	detail, ok := s.src.Detail(row.Namespace, row.Name)
	if !ok {
		s.status = row.Name + " is gone from the cluster"
		return
	}
	sameObject := s.detail != nil &&
		s.detail.Kind == detail.Kind &&
		s.detail.Namespace == detail.Namespace &&
		s.detail.Name == detail.Name
	s.detail, s.detailOpen = &detail, true
	s.secretRevealed = nil
	s.yaml.Buffer.Reset(detail.YAML)
	if !sameObject {
		s.invalidateServiceRoutes()
		s.invalidateDRADetail()
	}
}

// refreshDetail follows the open object as the watch brings new versions of it,
// and closes the panel when it goes away. The YAML buffer is only reset when
// the object really changed, so a scroll position survives a no-op frame.
func (s *State) refreshDetail() {
	if !s.detailOpen || s.detail == nil || s.src == nil {
		return
	}
	// A release has no watch behind its panel: it changes when helm changes it,
	// and the next read of the releases brings that.
	if s.kind == kindHelm {
		return
	}
	if s.kind == kindApplications {
		s.refreshApplicationDetail()
		return
	}
	detail, ok := s.src.Detail(s.detail.Namespace, s.detail.Name)
	if !ok {
		s.closeDetail()
		return
	}
	if detail.YAML == s.detail.YAML {
		return
	}
	s.detail = &detail
	s.yaml.Buffer.Reset(detail.YAML)
}

// closeDetail hides the panel, and with it the metrics page that was reading.
func (s *State) closeDetail() {
	s.detailOpen, s.detail = false, nil
	s.secretRevealed = nil
	s.detailEventsFor = ""
	s.forgetMetrics()
	s.invalidateServiceRoutes()
	s.invalidateDRADetail()
}

// ── The columns ──────────────────────────────────────────────────────────

// columnDef is a column a kind's table can show.
//
// Priority orders the columns a narrow pane drops: 0 is a column the table
// never hides (the name), 1 is the state a person scans for (status, ready),
// and the larger numbers are the detail that can wait. A pane too narrow for
// every column keeps the low numbers and drops the high ones, rather than
// squeezing all of them until the headers read "R…".
type columnDef struct {
	Key      string
	Title    string
	Width    float32
	MinWidth float32
	Align    ui.Align
	Required bool
	Priority int
}

// nameColumn is the first column every kind has: the object's name, which takes
// the room the fixed columns leave and gives way to them when the detail panel
// takes part of the window.
var nameColumn = columnDef{Key: model.KeyName, Title: "Name", MinWidth: 120, Required: true}

// ageColumn is the age column most kinds end with: what a person reads last
// when a pane is narrow.
var ageColumn = columnDef{Key: model.KeyAge, Title: "Age", Width: 64, Align: ui.End, Priority: 3}

// columnOptionalPriority is where a column a kind the cluster defines calls
// optional goes: behind every one of its own, so a narrow pane drops it first.
const columnOptionalPriority = 100

// columnsByKind lists every column each kind's table can show, in order, with
// the priority a narrow pane drops it by (see columnDef).
var columnsByKind = map[string][]columnDef{
	kube.KindPods: {
		nameColumn,
		{Key: model.KeyReady, Title: "Ready", Width: 64, Priority: 1},
		{Key: model.KeyStatus, Title: "Status", Width: 150, Priority: 1},
		{Key: model.KeyRestarts, Title: "Restarts", Width: 76, Align: ui.End, Priority: 2},
		ageColumn,
		{Key: model.KeyNode, Title: "Node", Width: 160, Priority: 4},
	},
	kube.KindDeployments: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 140, Priority: 1},
		{Key: model.KeyReadyReplicas, Title: "Ready", Width: 70, Priority: 1},
		{Key: model.KeyUpToDate, Title: "Up-to-date", Width: 104, Align: ui.End, Priority: 2},
		{Key: model.KeyAvailable, Title: "Available", Width: 84, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindStatefulSets: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 120, Priority: 1},
		{Key: model.KeyReadyReplicas, Title: "Ready", Width: 70, Priority: 1},
		{Key: model.KeyCurrent, Title: "Current", Width: 80, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindDaemonSets: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 120, Priority: 1},
		{Key: model.KeyDesired, Title: "Desired", Width: 76, Align: ui.End, Priority: 1},
		{Key: model.KeyCurrent, Title: "Current", Width: 76, Align: ui.End, Priority: 2},
		{Key: model.KeyReadyReplicas, Title: "Ready", Width: 70, Priority: 1},
		{Key: model.KeyUpToDate, Title: "Up-to-date", Width: 104, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindReplicaSets: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 120, Priority: 1},
		{Key: model.KeyDesired, Title: "Desired", Width: 76, Align: ui.End, Priority: 1},
		{Key: model.KeyCurrent, Title: "Current", Width: 76, Align: ui.End, Priority: 2},
		{Key: model.KeyReadyReplicas, Title: "Ready", Width: 70, Priority: 1},
		ageColumn,
	},
	kube.KindConfigMaps: {
		nameColumn,
		{Key: model.KeyKeys, Title: "Keys", Width: 76, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindSecrets: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Type", Width: 210, Priority: 1},
		{Key: model.KeyKeys, Title: "Keys", Width: 76, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindHPAs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 100, Priority: 1},
		{Key: model.KeyReference, Title: "Reference", Width: 180, Priority: 1},
		{Key: model.KeyTargets, Title: "Targets", Width: 140, Priority: 2},
		{Key: model.KeyMinMax, Title: "Min/Max", Width: 86, Align: ui.End, Priority: 2},
		{Key: model.KeyReadyReplicas, Title: "Replicas", Width: 86, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindPDBs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: model.KeyMinAvailable, Title: "Min avail", Width: 90, Align: ui.End, Priority: 1},
		{Key: model.KeyMaxUnavail, Title: "Max unavail", Width: 100, Align: ui.End, Priority: 2},
		{Key: model.KeyAllowed, Title: "Allowed", Width: 80, Align: ui.End, Priority: 2},
		ageColumn,
	},
	kube.KindPriorityClasses: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 96, Priority: 1},
		{Key: model.KeyPriority, Title: "Value", Width: 90, Align: ui.End, Priority: 1},
		{Key: model.KeyPreemption, Title: "Preemption", Width: 170, Priority: 2},
		ageColumn,
	},
	kube.KindRuntimeClasses: {
		nameColumn,
		{Key: model.KeyHandler, Title: "Handler", Width: 160, Priority: 1},
		ageColumn,
	},
	kube.KindLeases: {
		nameColumn,
		{Key: model.KeyHolder, Title: "Holder", Width: 240, Priority: 1},
		ageColumn,
	},
	kube.KindMutatingWebhooks: {
		nameColumn,
		{Key: model.KeyWebhooks, Title: "Webhooks", Width: 90, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindValidatingWebhooks: {
		nameColumn,
		{Key: model.KeyWebhooks, Title: "Webhooks", Width: 90, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindResourceQuotas: {
		nameColumn,
		{Key: model.KeyScopes, Title: "Scopes", Width: 220, Priority: 2},
		ageColumn,
	},
	kube.KindLimitRanges: {
		nameColumn,
		ageColumn,
	},
	kube.KindPVCs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 100, Priority: 1},
		{Key: model.KeyVolume, Title: "Volume", Width: 180, Priority: 2},
		{Key: model.KeyCapacity, Title: "Capacity", Width: 88, Align: ui.End, Priority: 1},
		{Key: model.KeyAccessModes, Title: "Access", Width: 84, Priority: 2},
		{Key: model.KeyStorageClass, Title: "StorageClass", Width: 140, Priority: 3},
		ageColumn,
	},
	kube.KindPVs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 100, Priority: 1},
		{Key: model.KeyCapacity, Title: "Capacity", Width: 88, Align: ui.End, Priority: 1},
		{Key: model.KeyAccessModes, Title: "Access", Width: 84, Priority: 2},
		{Key: model.KeyReclaim, Title: "Reclaim", Width: 88, Priority: 3},
		{Key: model.KeyClaim, Title: "Claim", Width: 180, Priority: 2},
		{Key: model.KeyStorageClass, Title: "StorageClass", Width: 130, Priority: 3},
		ageColumn,
	},
	kube.KindStorageClasses: {
		nameColumn,
		{Key: model.KeyProvisioner, Title: "Provisioner", Width: 220, Priority: 1},
		{Key: model.KeyReclaim, Title: "Reclaim", Width: 88, Priority: 2},
		{Key: model.KeyBindingMode, Title: "Binding", Width: 160, Priority: 2},
		ageColumn,
	},
	kube.KindVolumeAttachments: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 100, Priority: 1},
		{Key: model.KeyAttacher, Title: "Attacher", Width: 200, Priority: 1},
		{Key: model.KeyAttached, Title: "Attached", Width: 90, Priority: 2},
		ageColumn,
	},
	kube.KindServiceAccounts: {
		nameColumn,
		{Key: model.KeySecrets, Title: "Secrets", Width: 76, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindRoles: {
		nameColumn,
		{Key: model.KeyRules, Title: "Rules", Width: 76, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindRoleBindings: {
		nameColumn,
		{Key: model.KeyRole, Title: "Role", Width: 180, Priority: 1},
		{Key: model.KeySubjects, Title: "Subjects", Width: 220, Priority: 2},
		ageColumn,
	},
	kube.KindClusterRoles: {
		nameColumn,
		{Key: model.KeyRules, Title: "Rules", Width: 76, Align: ui.End, Priority: 1},
		ageColumn,
	},
	kube.KindClusterRoleBindings: {
		nameColumn,
		{Key: model.KeyRole, Title: "Role", Width: 180, Priority: 1},
		{Key: model.KeySubjects, Title: "Subjects", Width: 220, Priority: 2},
		ageColumn,
	},
	kube.KindNamespaces: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		ageColumn,
	},
	kube.KindJobs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: model.KeyCompletions, Title: "Completions", Width: 100, Priority: 2},
		{Key: model.KeyDuration, Title: "Duration", Width: 90, Align: ui.End, Priority: 3},
		ageColumn,
	},
	kube.KindCronJobs: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: model.KeySchedule, Title: "Schedule", Width: 120, Priority: 2},
		{Key: model.KeySuspend, Title: "Suspend", Width: 80, Priority: 3},
		{Key: model.KeyActive, Title: "Active", Width: 70, Align: ui.End, Priority: 2},
		{Key: model.KeyLastSchedule, Title: "Last schedule", Width: 100, Align: ui.End, Priority: 3},
		ageColumn,
	},
	kube.KindServices: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Type", Width: 110, Priority: 1},
		{Key: model.KeyClusterIP, Title: "Cluster-IP", Width: 130, Priority: 2},
		{Key: model.KeyExternalIP, Title: "External-IP", Width: 130, Priority: 3},
		{Key: model.KeyPorts, Title: "Ports", Width: 190, Priority: 2},
		ageColumn,
	},
	kube.KindIngresses: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Class", Width: 100, Priority: 1},
		{Key: model.KeyHosts, Title: "Hosts", Width: 220, Priority: 2},
		{Key: model.KeyAddress, Title: "Address", Width: 140, Priority: 3},
		ageColumn,
	},
	kube.KindIngressClasses: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 96, Priority: 1},
		{Key: model.KeyController, Title: "Controller", Width: 260, Priority: 1},
		ageColumn,
	},
	kube.KindEndpoints: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 96, Priority: 1},
		{Key: model.KeyEndpoints, Title: "Endpoints", Width: 300, Priority: 1},
		ageColumn,
	},
	kube.KindEndpointSlices: {
		nameColumn,
		{Key: model.KeyAddressType, Title: "AddressType", Width: 110, Priority: 2},
		{Key: model.KeyPorts, Title: "Ports", Width: 110, Priority: 2},
		{Key: model.KeyEndpoints, Title: "Endpoints", Width: 260, Priority: 1},
		ageColumn,
	},
	kube.KindNetworkPolicies: {
		nameColumn,
		{Key: model.KeyPodSelector, Title: "Pod selector", Width: 240, Priority: 1},
		ageColumn,
	},
	kube.KindNodes: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Status", Width: 180, Priority: 1},
		{Key: model.KeyRoles, Title: "Roles", Width: 110, Priority: 2},
		{Key: model.KeyVersion, Title: "Version", Width: 100, Priority: 3},
		{Key: model.KeyInternalIP, Title: "Internal-IP", Width: 120, Priority: 2},
		ageColumn,
	},
	kube.KindEvents: {
		nameColumn,
		{Key: model.KeyStatus, Title: "Type", Width: 84, Priority: 1},
		{Key: model.KeyReason, Title: "Reason", Width: 120, Priority: 2},
		{Key: model.KeyObject, Title: "Object", Width: 170, Priority: 1},
		{Key: model.KeyCount, Title: "Count", Width: 64, Align: ui.End, Priority: 3},
		{Key: model.KeyMessage, Title: "Message", Width: 320, Priority: 2},
		ageColumn,
	},
	// The Helm releases read as `helm list` prints them, with the age column
	// named for what it is there: when the release was last changed.
	kindApplications: {
		{Key: model.KeyName, Title: "Instance", MinWidth: 140, Required: true},
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: appKeyManaged, Title: "Managed by", Width: 120, Priority: 1},
		{Key: model.KeyAppVersion, Title: "Version", Width: 110, Priority: 2},
		{Key: appKeyHealth, Title: "Health", Width: 190, Priority: 1},
		ageColumn,
	},
	kindHelm: {
		nameColumn,
		{Key: model.KeyRevision, Title: "Revision", Width: 76, Align: ui.End, Priority: 1},
		{Key: model.KeyAge, Title: "Updated", Width: 90, Align: ui.End, Priority: 3},
		{Key: model.KeyStatus, Title: "Status", Width: 110, Priority: 1},
		{Key: model.KeyChart, Title: "Chart", Width: 200, Priority: 2},
		{Key: model.KeyAppVersion, Title: "App version", Width: 110, Priority: 2},
	},
}

// columnDefs lists the columns of the kind shown: the ones Kubelens names for
// its own kinds, or the ones the cluster declares for its kinds.
func (s *State) columnDefs() []columnDef {
	if defs, ok := columnsByKind[s.kind]; ok {
		if s.liveMetrics.Available && (s.kind == kube.KindPods || s.kind == kube.KindNodes) {
			out := make([]columnDef, 0, len(defs)+2)
			for _, d := range defs {
				if d.Key == model.KeyAge {
					out = append(out,
						columnDef{Key: model.KeyCPU, Title: "CPU", Width: 76, Align: ui.End, Priority: 2},
						columnDef{Key: model.KeyMemory, Title: "Memory", Width: 84, Align: ui.End, Priority: 2},
					)
				}
				out = append(out, d)
			}
			return out
		}
		return defs
	}
	return s.dynamicColumns()
}

// dynamicColumns is the table of a kind the cluster defines: its name, what it
// declares, and the age every kind ends with.
func (s *State) dynamicColumns() []columnDef {
	kind, ok := s.kindInfo(s.kind)
	if !ok {
		return []columnDef{nameColumn, ageColumn}
	}
	defs := make([]columnDef, 0, len(kind.Columns)+2)
	defs = append(defs, nameColumn)
	for _, column := range kind.Columns {
		switch column.Key() {
		case model.KeyName, model.KeyAge:
			continue
		}
		// A kind the cluster defines says nothing about which of its columns
		// matter most: the ones it declares first are the ones it prints first,
		// so a narrow pane drops them from the end. A column the kind itself
		// calls optional (priority > 0, which kubectl prints only with -o wide)
		// waits behind every column of its own when a pane is narrow.
		priority := 1 + len(defs)/2
		if column.Priority > 0 {
			priority = columnOptionalPriority
		}
		defs = append(defs, columnDef{
			Key:      column.Key(),
			Title:    column.Name,
			Width:    dynamicWidth(column),
			Align:    dynamicAlign(column),
			Priority: priority,
		})
	}
	return append(defs, ageColumn)
}

// dynamicWidth estimates the room a declared column's values take.
func dynamicWidth(column kube.Column) float32 {
	if column.Width > 0 {
		return column.Width
	}
	switch column.Type {
	case kube.ColumnInteger, kube.ColumnNumber:
		return 90
	case kube.ColumnBoolean:
		return 80
	case kube.ColumnDate:
		return 96
	}
	if len(column.Name) > 10 {
		return 170
	}
	return 130
}

// dynamicAlign lines a declared column's values up as its type says.
func dynamicAlign(column kube.Column) ui.Align {
	switch column.Type {
	case kube.ColumnInteger, kube.ColumnNumber:
		return ui.End
	}
	return ui.Start
}

// hiddenFor lists the columns the column menu hid for a kind.
func (s *State) hiddenFor(kind string) map[string]bool {
	if s.hidden == nil {
		s.hidden = map[string]map[string]bool{}
	}
	hidden := s.hidden[kind]
	if hidden == nil {
		hidden = map[string]bool{}
		s.hidden[kind] = hidden
	}
	return hidden
}

// columns are the columns the table shows now: the kind's own, less the ones
// hidden, with the namespace while the watch covers every namespace of a kind
// that has one. A split pane shows only the columns that fit it (fitColumns).
//
// The view asks for them every frame, so the slice is built only when what it
// depends on changes: rebuilding it per frame would make every frame allocate
// a table's worth of columns.
func (s *State) columns() []ui.TableColumn {
	kind, ns, showNS := s.kind, s.ns, s.showNamespaceColumn()
	budget := s.columnBudget()
	if s.tableColumns != nil && s.colCacheKind == kind && s.colCacheNS == ns &&
		s.colCacheShowNS == showNS && s.colCacheGen == s.hiddenGen &&
		s.colCacheBudget == budget {
		return s.tableColumns
	}
	columns := fitColumns(s.columnDefs(), s.hiddenFor(s.kind), showNS, budget)
	s.tableColumns, s.colCacheKind, s.colCacheNS = columns, kind, ns
	s.colCacheShowNS, s.colCacheGen = showNS, s.hiddenGen
	s.colCacheBudget = budget
	return columns
}

// columnBudget is the room the table has for its columns, in DIPs, or 0 before
// the table has been drawn and measured. A split pane, and a window dragged
// narrow, keep the columns that fit rather than every column squeezed until its
// header reads "R…" and its values run past the edge.
func (s *State) columnBudget() int {
	if s.tableWidth <= 0 {
		return 0
	}
	room := s.tableWidth - tableColumnChrome - tableEdgeInset
	if room <= 0 {
		return columnBudgetStep
	}
	// Rounded, so that dragging the divider rebuilds the columns when it
	// matters rather than on every pixel of the drag.
	return int(room/columnBudgetStep) * columnBudgetStep
}

const (
	// columnBudgetStep is how far the divider must move before the columns are
	// chosen again: a few DIPs of drag are not worth rebuilding a table.
	columnBudgetStep = 8
	// tableColumnChrome is what the table takes past its columns: the box that
	// clips the rows and the column of the scroll bar.
	tableColumnChrome = 12
	// tableEdgeInset is the strip the table leaves before the window's edge, so
	// the last column ends inside the window rather than against it: a value
	// flush with the edge reads as a cut one.
	tableEdgeInset = 10
)

// fitColumns chooses the columns a table shows in the room it has. With no
// budget every column of the kind shows, as it did before the window learned to
// split. In a narrow pane the columns that matter most fit first and the rest
// wait, rather than every column shrinking until its header reads "R…" and its
// values run past the pane.
//
// The name is never dropped, whatever else gives way: a table without it says
// nothing about what its rows are.
func fitColumns(defs []columnDef, hidden map[string]bool, showNS bool, budget int) []ui.TableColumn {
	// The namespace column is the table's own, not one of the kind's.
	type candidate struct {
		def      columnDef
		priority int
		order    int
	}
	cands := make([]candidate, 0, len(defs)+1)
	if showNS {
		cands = append(cands, candidate{
			def:      columnDef{Key: model.KeyNamespace, Title: "Namespace", Width: 130},
			priority: 1,
		})
	}
	for _, def := range defs {
		if hidden[def.Key] {
			continue
		}
		cands = append(cands, candidate{def: def, priority: def.Priority, order: len(cands)})
	}
	keep := make([]bool, len(cands))
	used := float32(0)
	if budget <= 0 {
		for i := range keep {
			keep[i] = true
		}
	} else {
		upcoming := make([]int, 0, len(cands))
		for i, cand := range cands {
			if cand.def.Required {
				keep[i] = true
				used += cand.def.MinWidth
				continue
			}
			upcoming = append(upcoming, i)
		}
		sort.SliceStable(upcoming, func(a, b int) bool {
			left, right := cands[upcoming[a]], cands[upcoming[b]]
			if left.priority != right.priority {
				return left.priority < right.priority
			}
			return left.order < right.order
		})
		for _, i := range upcoming {
			width := cands[i].def.Width
			if width <= 0 {
				width = cands[i].def.MinWidth
			}
			if used+width > float32(budget) {
				continue
			}
			keep[i] = true
			used += width
		}
	}
	columns := make([]ui.TableColumn, 0, len(cands))
	for i, cand := range cands {
		if !keep[i] {
			continue
		}
		columns = append(columns, ui.TableColumn{
			Title:    cand.def.Title,
			ID:       cand.def.Key,
			Width:    cand.def.Width,
			MinWidth: cand.def.MinWidth,
			Align:    cand.def.Align,
			Sortable: true,
		})
	}
	if budget > 0 {
		spreadColumns(columns, budget)
	}
	return columns
}

// nameGrowth is how much wider the name column grows before the other columns
// take the rest of the room: a wide window should not leave a name of twenty
// characters floating in a column of six hundred.
const nameGrowth = 200

// spreadColumns gives a table every column of the room it has.
//
// A column without a width makes the table lay its cells out by flex, which lets
// the name take more than the room and pushes the last column past the window's
// edge, so every column is given one here. The name takes the first half of what
// the fixed columns leave, up to nameGrowth; the others share what remains, each
// up to half again its own width. What is still left goes back to the name, which
// is where a table of two columns wants it.
func spreadColumns(columns []ui.TableColumn, budget int) {
	widths := make([]float32, len(columns))
	name := -1
	var total float32
	for i := range columns {
		width := columns[i].Width
		if width <= 0 {
			width = max(columns[i].MinWidth, 16)
		}
		if columns[i].ID == model.KeyName {
			name = i
		}
		widths[i] = width
		total += width
	}
	left := float32(budget) - total
	if left > 0 && name >= 0 {
		grow := min(left*0.5, nameGrowth)
		widths[name] += grow
		left -= grow
	}
	if left > 0 {
		others := len(widths)
		if name >= 0 {
			others--
		}
		if others <= 0 {
			if name >= 0 {
				widths[name] += left
			}
		} else {
			share := left / float32(others)
			var given float32
			for i := range widths {
				if i == name {
					continue
				}
				grow := min(share, widths[i]*0.5)
				widths[i] += grow
				given += grow
			}
			if name >= 0 && left-given > 0 {
				widths[name] += left - given
			}
		}
	}
	for i := range columns {
		columns[i].Width = widths[i]
	}
}

// showNamespaceColumn reports whether the table shows namespaces: a namespaced
// kind seen across every namespace, unless the column menu hid it.
func (s *State) showNamespaceColumn() bool {
	if s.clusterScoped() || s.ns != "" {
		return false
	}
	return !s.hiddenFor(s.kind)[model.KeyNamespace]
}

// toggleColumn shows or hides a column of the kind shown. Hiding the column the
// table is sorted by hands the sort back to the name, so the order stays
// visible.
func (s *State) toggleColumn(key string) {
	hidden := s.hiddenFor(s.kind)
	hidden[key] = !hidden[key]
	s.hiddenGen++
	if hidden[key] && s.sortOrder.Column == key {
		s.sortOrder = s.defaultSort()
	}
	s.persist()
}
