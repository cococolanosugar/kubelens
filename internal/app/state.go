// Package app holds the state of the main window and the views that show it.
package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// PodRow is one row of the workloads table. M0 fills these with fixed data;
// M1 replaces them with rows from the informer cache.
type PodRow struct {
	Name     string
	Ready    string
	Status   string
	Restarts string
	Age      string
	Node     string
}

// State is everything the main window shows: its view is a function of it.
type State struct {
	contexts   []kube.Context
	active     string // the context the window is looking at
	contextErr string

	contextList ui.ListState
	contextIdx  int
	lastContext int

	pods    []PodRow
	podList ui.ListState
	podIdx  int

	status string
}

// New reads the kubeconfig and returns the state of the main window.
func New() *State { return newState(kube.LoadContexts) }

// newState is New with its kubeconfig source injected, so tests need no
// cluster and no kubeconfig.
func newState(load func() ([]kube.Context, string, error)) *State {
	s := &State{pods: placeholderPods()}
	s.contextList.Selected = &s.contextIdx
	s.podList.Selected = &s.podIdx
	s.reload(load)
	return s
}

// reload fills the context list from load.
func (s *State) reload(load func() ([]kube.Context, string, error)) {
	contexts, current, err := load()
	if err != nil {
		s.contexts, s.contextErr = nil, err.Error()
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
	s.status = fmt.Sprintf("%d contexts · %d pods (placeholder data)", len(contexts), len(s.pods))
}

// activate makes context i the one the window looks at.
func (s *State) activate(i int) {
	if i < 0 || i >= len(s.contexts) {
		return
	}
	s.active = s.contexts[i].Name
	s.status = "active context: " + s.active + " (M0: not connected yet)"
}

// selectPod records the chosen workload row.
func (s *State) selectPod() {
	if s.podIdx < 0 || s.podIdx >= len(s.pods) {
		return
	}
	p := s.pods[s.podIdx]
	s.status = fmt.Sprintf("pod %s · %s · %s", p.Name, p.Status, p.Node)
}

// placeholderPods is the fixed workload data M0 shows.
func placeholderPods() []PodRow {
	return []PodRow{
		{"api-7d9f2c-2kx", "2/2", "Running", "0", "2d", "worker-1"},
		{"api-7d9f2c-9xq", "1/2", "CrashLoopBackOff", "7", "3m", "worker-3"},
		{"worker-5c8f7b-4mn", "1/1", "Running", "0", "5d", "worker-2"},
		{"worker-5c8f7b-8pt", "1/1", "Running", "0", "5d", "worker-1"},
		{"metrics-agent-k2x9", "1/1", "Running", "1", "12h", "worker-2"},
		{"ingress-nginx-7bc", "1/1", "Running", "0", "9d", "worker-3"},
		{"cron-backup-28913", "0/1", "Completed", "0", "1h", "worker-1"},
		{"load-test-6f2d", "0/1", "Pending", "0", "40s", "<none>"},
	}
}
