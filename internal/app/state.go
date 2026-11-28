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

	"github.com/xushc/kubelens/internal/crashlog"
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

	// Cluster Hotbar (state_hotbar.go), resource catalog (state_catalog.go),
	// Helm pages (state_helm.go), bottom dock (state_dock.go), and
	// create/YAML edit (state_edit.go). Embedded so the fields stay promoted.
	stateHotbar
	stateCatalog
	stateHelm
	stateDock
	stateEdit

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

	// focusFilter asks the next frame to put the keyboard in the filter field,
	// which Ctrl+F sets. Catalog focus lives on stateCatalog.
	focusFilter bool

	// Cluster Overview dashboard filters (node scope & primary time-series metric).
	overviewScope  string
	overviewMetric int

	actions chan actionResult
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
	s.themeChoice, s.darkChoice, s.followSystem = themeLight, themeDark, true
	s.views, s.tabIdx = newViews(), 0
	s.viewState = s.views[0]
	s.splitPct, s.lastSplitPct = 50, 50
	s.pendingPane = -1
	s.paneRowSeen = [2]int{-1, -1}
	s.wireMenus(s.views[0])
	s.discovered = make(chan discoveredKinds, 4)
	s.initKinds()
	s.loader = load
	s.reload(load)
	return s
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
	if capsOf(s.kind).HelmRelease {
		s.loadHelm(false)
	}
}

// flushDials takes connection results. applyDial installs catalog kinds that
// arrived with the dial; flushCatalog drains a discovery answer of its own.
func (s *State) flushDials() {
	for drained := false; !drained; {
		select {
		case r := <-s.results:
			s.applyDial(r)
		default:
			drained = true
		}
	}
}

// flush applies what the background brought: the result of a dial and the rows
// the watch collected. The view is the only writer of the state, so every write
// happens on the main thread, and a storm of watch events costs one rebuild per
// frame rather than one per event (DESIGN §4.2).
//
// Domain drains: Hotbar has no channel; Catalog → flushCatalog; Helm →
// flushHelm; Dock streams → flushStreams; YAML apply → flushApplies.
func (s *State) flush() {
	s.flushDials()
	s.flushCatalog()
	s.flushDetailAsks()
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
	s.flushActions()
	s.flushApplies()
	s.takeDialogResults()
	s.flushBatch()
	s.refresh()
	s.resolvePending()
	s.tickMetrics()
	s.tickClusterMetrics()
	s.tickLiveMetrics()
	s.tickServiceRoutes()
	s.tickDRA()
}

// flushDetailAsks drains detail-panel background answers (object metrics,
// Service routes, DRA joins, cluster metrics) before Take rebuilds tables.
func (s *State) flushDetailAsks() {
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
}

// refresh applies the filter and the sort, when either or the rows changed.
func (s *State) refresh() {
	// A Helm tab's rows are the releases read for the namespace its filter
	// chose: helm has no watch, so the table is derived from what the last read
	// brought.
	if capsOf(s.kind).HelmRelease {
		if next := helmRowsOf(s.helmReleases, s.nsValue); helmRowsChanged(s.rows, next) {
			s.rows, s.rowsDirty = next, true
		}
	}
	if capsOf(s.kind).AppAggregate {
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
	if capsOf(s.kind).HelmRelease {
		return s.helmReady
	}
	// Applications has no watch of its own. Once the grouping has run, or the
	// list has had long enough to fail, the bar should not stay on "syncing".
	if capsOf(s.kind).AppAggregate {
		return s.appsListed || (s.src != nil && time.Since(s.connectedAt) >= 5*time.Second)
	}
	return s.src != nil && s.src.Synced()
}

// ── The detail panel ─────────────────────────────────────────────────────

// openDetail reads the chosen object into the panel. A click on another row
// while the panel is open reads that one instead.
func (s *State) openDetail() {
	if capsOf(s.kind).HelmRelease {
		s.openHelmDetail()
		return
	}
	if capsOf(s.kind).AppAggregate {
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
	if capsOf(s.kind).HelmRelease {
		return
	}
	if capsOf(s.kind).AppAggregate {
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
