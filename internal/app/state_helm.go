package app

import (
	"time"

	"github.com/egoist/mygo/ui/editor"

	"github.com/xushc/kubelens/internal/helm"
)

// stateHelm is the Helm partition of State: release list, repos, install /
// upgrade / history pages, and the answer channel. Embedded so s.helm,
// s.helmAnswers, and the page fields stay promoted.
//
// Answers are drained by flushHelm in helm.go. chartsQuery filters the charts
// page, not the sidebar catalog.
type stateHelm struct {
	// chartsQuery filters the Helm charts page, not the sidebar catalog.
	chartsQuery string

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
	repoConfirm    string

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

	upgradeVersion   string
	upgradeRepo      string
	upgradeVersions  []helm.ChartEntry
	upgradePickErr   string
	upgradeSearching bool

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

	historyOpen     bool
	historyTarget   helm.Release
	historyRevs     []helm.Revision
	historyErr      string
	historyLoading  bool
	historyRollback bool
	historyConfirm  int
	historyBusy     bool
}
