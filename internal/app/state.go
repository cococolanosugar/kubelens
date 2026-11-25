// Package app holds the state of the main window and the views that show it.
package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// allNamespaces is the filter choice that watches every namespace.
const allNamespaces = "All namespaces"

// phase is how the window stands with its cluster.
type phase int

const (
	phaseConnecting phase = iota
	phaseLive
	phaseError
	phaseNoContext
)

// Source is the live data behind the window: the real one watches a cluster
// through client-go, tests use a fake.
type Source interface {
	// Take returns the rows to show and whether anything changed since the
	// last call.
	Take() ([]model.Row, bool)
	// SetNamespace narrows the watch to one namespace, or every namespace
	// when ns is empty.
	SetNamespace(ns string)
	// Namespaces lists the namespaces the watch may choose from.
	Namespaces() []string
	// Synced reports whether the watch has listed what it watches: until it
	// has, an empty table means "not yet".
	Synced() bool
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

// State is everything the main window shows: its view is a function of it.
// Only the main thread writes it: background work reports through results,
// which the view takes once per frame.
type State struct {
	contexts   []kube.Context
	active     string // the context the window is looking at
	contextErr string

	contextList ui.ListState
	contextIdx  int
	lastContext int

	// The connection, dialled in the background so the window never blocks.
	ctx       context.Context
	cancel    context.CancelFunc
	dial      Fetcher
	wake      func() // asks for a frame; set by the shell
	results   chan dialResult
	gen       int
	src       Source
	phase     phase
	connErr   string
	nsWarning string
	// connectedAt is when the cluster answered, so the window can tell a
	// cluster that is still listing from one that never will.
	connectedAt time.Time

	// The namespace filter and what the watch is pointed at.
	nsOptions []string
	nsValue   string // the filter's choice, as the select shows it
	nsApplied string // the choice the watch was last pointed at
	ns        string // the namespace watched, empty for all

	// The rows and the table showing them.
	rows         []model.Row // every row the watch holds
	shown        []model.Row // rows after the filter and the sort
	rowsDirty    bool
	query        string
	queryApplied string
	sortOrder    ui.SortOrder // the table header writes the sort here
	sortApplied  ui.SortOrder

	podList    ui.ListState
	podIdx     int
	lastPodIdx int
	selectedID string

	status string
}

// New reads the kubeconfig and returns the state of the main window.
func New() *State {
	s := newState(kube.LoadContexts, dialCluster)
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx, s.cancel = ctx, cancel
	return s
}

// dialCluster opens a context through client-go.
func dialCluster(ctx context.Context, name string) (Source, error) {
	conn, err := kube.Connect(ctx, name)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// newState is New with its kubeconfig source and its cluster dialler injected,
// so tests need no kubeconfig and no cluster.
func newState(load func() ([]kube.Context, string, error), dial Fetcher) *State {
	s := &State{
		ctx:       context.Background(),
		dial:      dial,
		results:   make(chan dialResult, 4),
		nsOptions: []string{allNamespaces},
		nsValue:   allNamespaces,
		sortOrder: ui.SortOrder{Column: model.KeyName},
	}
	s.contextList.Selected = &s.contextIdx
	s.podList.Selected = &s.podIdx
	s.podList.Sort = &s.sortOrder
	// Rows come and go as pods do: the list follows the row it chose by ID.
	s.podList.Key = func(row int) any {
		if row < 0 || row >= len(s.shown) {
			return nil
		}
		return s.shown[row].ID()
	}
	s.reload(load)
	return s
}

// reload fills the context list from load.
func (s *State) reload(load func() ([]kube.Context, string, error)) {
	contexts, current, err := load()
	if err != nil {
		s.contexts, s.contextErr = nil, err.Error()
		s.phase = phaseNoContext
		s.status = "kubeconfig: " + err.Error()
		return
	}
	s.contexts, s.contextErr = contexts, ""
	s.active = current
	if s.active == "" && len(contexts) > 0 {
		s.active = contexts[0].Name
	}
	// Keep the list's choice on the active context, and do not treat that
	// initial choice as a click.
	for i, ctx := range contexts {
		if ctx.Name == s.active {
			s.contextIdx, s.lastContext = i, i
			break
		}
	}
	if len(contexts) == 0 {
		s.phase = phaseNoContext
		s.status = "no contexts in kubeconfig"
		return
	}
	s.status = fmt.Sprintf("%d contexts · not connected yet", len(contexts))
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

// Close drops the connection and cancels the work behind it.
func (s *State) Close() {
	s.gen++
	if s.src != nil {
		s.src.Close()
		s.src = nil
	}
	if s.cancel != nil {
		s.cancel()
	}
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
	s.phase, s.connErr = phaseConnecting, ""
	s.rows, s.shown, s.rowsDirty = nil, nil, true
	s.podIdx, s.lastPodIdx, s.selectedID = -1, -1, ""
	s.status = "connecting to " + name + "…"
	ctx, dial := s.ctx, s.dial
	go func() {
		src, err := dial(ctx, name)
		s.results <- dialResult{gen: gen, src: src, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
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
		s.status = "connection failed"
		return
	}
	s.src = r.src
	s.phase = phaseLive
	s.connectedAt = time.Now()
	s.nsWarning = ""
	// A cluster whose credentials may not list namespaces still works: the
	// filter keeps "all namespaces" and the empty state says why (DESIGN §8).
	if nsErr, ok := r.src.(interface{ NamespaceError() string }); ok {
		s.nsWarning = nsErr.NamespaceError()
	}
	s.nsOptions = append([]string{allNamespaces}, r.src.Namespaces()...)
	if !slices.Contains(s.nsOptions, s.nsValue) {
		s.nsValue = allNamespaces
	}
	s.watchNamespace(true)
	s.status = ""
}

// watchNamespace points the watch at the namespace the filter chose. force
// starts the watch of a fresh connection, whose rows are not yet set.
func (s *State) watchNamespace(force bool) {
	ns := ""
	if s.nsValue != allNamespaces {
		ns = s.nsValue
	}
	if !force && ns == s.ns {
		s.nsApplied = s.nsValue
		return
	}
	s.ns = ns
	if s.src != nil {
		s.src.SetNamespace(ns)
	}
	// The rows of the namespace left behind do not belong in the new table.
	s.rows, s.shown, s.rowsDirty = nil, nil, true
	s.podIdx, s.lastPodIdx, s.selectedID = -1, -1, ""
	s.nsApplied = s.nsValue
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
	if s.src != nil {
		if rows, changed := s.src.Take(); changed {
			s.rows, s.rowsDirty = rows, true
		}
	}
	if s.nsValue != s.nsApplied {
		s.watchNamespace(false)
	}
	s.refresh()
}

// refresh applies the filter and the sort, when either or the rows changed.
func (s *State) refresh() {
	if !s.rowsDirty && s.query == s.queryApplied && s.sortOrder == s.sortApplied {
		return
	}
	s.queryApplied, s.sortApplied = s.query, s.sortOrder

	query := strings.ToLower(strings.TrimSpace(s.query))
	shown := s.shown[:0]
	for _, row := range s.rows {
		if query != "" && !matches(row, query) {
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

	if s.podIdx >= len(s.shown) {
		s.podIdx = len(s.shown) - 1
	}
	if s.podIdx < -1 {
		s.podIdx = -1
	}
}

// matches reports whether the row passes the filter: its name or the namespace
// it sits in contains the query, as Lens filters.
func matches(row model.Row, query string) bool {
	return strings.Contains(strings.ToLower(row.Name), query) ||
		strings.Contains(strings.ToLower(row.Namespace), query)
}

// compare orders two rows by a column's key: counts as numbers, age by
// creation, names and states as text.
func compare(a, b model.Row, key string) int {
	switch key {
	case model.KeyRestarts:
		return cmp.Compare(number(a.Value(key)), number(b.Value(key)))
	case model.KeyAge:
		return a.Created.Compare(b.Created)
	case model.KeyNamespace:
		return strings.Compare(a.Namespace, b.Namespace)
	case model.KeyStatus:
		return strings.Compare(a.Status, b.Status)
	case model.KeyReady:
		return cmp.Compare(readyRatio(a), readyRatio(b))
	default:
		return strings.Compare(a.Name, b.Name)
	}
}

// number reads a count cell, zero when it is not one.
func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// readyRatio reads a "ready/total" cell as the share of containers that run.
func readyRatio(row model.Row) float64 {
	ready, total, ok := strings.Cut(row.Value(model.KeyReady), "/")
	if !ok {
		return 0
	}
	all := number(total)
	if all == 0 {
		return 0
	}
	return float64(number(ready)) / float64(all)
}

// activate makes context i the one the window looks at, and connects to it.
func (s *State) activate(i int) {
	if i < 0 || i >= len(s.contexts) {
		return
	}
	if name := s.contexts[i].Name; name != s.active {
		s.active = name
		s.connect(name)
	}
}

// selectRow records the chosen row, for the detail panel and the status line.
func (s *State) selectRow() {
	if s.podIdx < 0 || s.podIdx >= len(s.shown) {
		s.selectedID = ""
		return
	}
	row := s.shown[s.podIdx]
	s.selectedID = row.ID()
	s.status = fmt.Sprintf("%s · %s", row.Name, row.Status)
}

// namespaceLabel is the filter's choice as the filter bar shows it.
func (s *State) namespaceLabel() string {
	if s.nsValue == allNamespaces {
		return "all namespaces"
	}
	return s.nsValue
}

// synced reports whether the watch has listed the pods it watches.
func (s *State) synced() bool { return s.src != nil && s.src.Synced() }
