package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// The Helm tab, as a person uses it: the releases helm lists, the panel behind a
// release, and the upgrade, rollback and uninstall it offers. The helm of a test
// answers from a script rather than from a binary, so a test states exactly what
// helm said and checks what it was asked.

// fakeHelm is the window's helm: it answers what a test scripts, and records
// what it was asked.
type fakeHelm struct {
	mu           sync.Mutex
	releases     []helm.Release
	values       map[string]string
	history      []helm.Revision
	repos        []helm.Repo
	charts       map[string][]helm.ChartEntry
	listNames    []string
	upgrades     []helm.UpgradeOptions
	installs     []helm.InstallOptions
	searches     []string
	rolled       []int
	uninstalled  []string
	addedRepos   []string
	removedRepos []string
	updates      int
	listErr      error
	valuesErr    error
	historyErr   error
	upgradeErr   error
	rollbackErr  error
	uninstallErr error
	reposErr     error
	searchErr    error
	installErr   error
	addErr       error
	removeErr    error
	updateErr    error
	manifest     string
}

// Repos answers the repositories helm knows.
func (f *fakeHelm) Repos(context.Context) ([]helm.Repo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reposErr != nil {
		return nil, f.reposErr
	}
	return append([]helm.Repo(nil), f.repos...), nil
}

// AddRepo records a repository added.
func (f *fakeHelm) AddRepo(_ context.Context, name, url string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.addErr != nil {
		return "", f.addErr
	}
	f.addedRepos = append(f.addedRepos, name+" "+url)
	f.repos = append(f.repos, helm.Repo{Name: name, URL: url})
	return `"` + name + `" has been added to your repositories`, nil
}

// RemoveRepo records a repository removed.
func (f *fakeHelm) RemoveRepo(_ context.Context, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.removeErr != nil {
		return "", f.removeErr
	}
	f.removedRepos = append(f.removedRepos, name)
	kept := f.repos[:0]
	for _, repo := range f.repos {
		if repo.Name != name {
			kept = append(kept, repo)
		}
	}
	f.repos = kept
	return `"` + name + `" has been removed from your repositories`, nil
}

// UpdateRepos counts an index update.
func (f *fakeHelm) UpdateRepos(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return "", f.updateErr
	}
	f.updates++
	return "Update Complete. ⎈Happy Helming!⎈", nil
}

// Search answers the charts a reference offers, from the scripted map.
func (f *fakeHelm) Search(_ context.Context, ref string, everyVersion bool) ([]helm.ChartEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searches = append(f.searches, ref)
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	charts := f.charts[ref]
	out := make([]helm.ChartEntry, 0, len(charts))
	for _, chart := range charts {
		if !everyVersion {
			continue
		}
		out = append(out, chart)
	}
	if everyVersion {
		return out, nil
	}
	// Without --versions helm answers the newest version of each chart.
	seen := map[string]bool{}
	for _, chart := range charts {
		if seen[chart.Chart] {
			continue
		}
		seen[chart.Chart] = true
		out = append(out, chart)
	}
	return out, nil
}

// Install answers what an install would do, and records the ask.
func (f *fakeHelm) Install(_ context.Context, o helm.InstallOptions) (helm.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.installs = append(f.installs, o)
	if f.installErr != nil {
		return helm.Result{}, f.installErr
	}
	if !o.DryRun {
		return helm.Result{Description: "Install complete"}, nil
	}
	manifest := f.manifest
	if manifest == "" {
		manifest = "---\nkind: ConfigMap\n"
	}
	return helm.Result{Description: "Dry run complete", Status: "pending-install", Version: 1, Manifest: manifest}, nil
}

func (f *fakeHelm) installCalls() []helm.InstallOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]helm.InstallOptions(nil), f.installs...)
}

func (f *fakeHelm) searched() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.searches...)
}

func (f *fakeHelm) addedRepositories() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.addedRepos...)
}

func (f *fakeHelm) removedRepositories() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.removedRepos...)
}

func (f *fakeHelm) updatesDone() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.updates
}

func (f *fakeHelm) List(_ context.Context, namespace string) ([]helm.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listNames = append(f.listNames, namespace)
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]helm.Release, 0, len(f.releases))
	for _, release := range f.releases {
		if namespace != "" && release.Namespace != namespace {
			continue
		}
		out = append(out, release)
	}
	return out, nil
}

func (f *fakeHelm) Values(_ context.Context, namespace, name string, _ bool) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.valuesErr != nil {
		return "", f.valuesErr
	}
	return f.values[namespace+"/"+name], nil
}

func (f *fakeHelm) History(context.Context, string, string) ([]helm.Revision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	return append([]helm.Revision(nil), f.history...), nil
}

func (f *fakeHelm) Upgrade(_ context.Context, o helm.UpgradeOptions) (helm.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upgrades = append(f.upgrades, o)
	if f.upgradeErr != nil {
		return helm.Result{}, f.upgradeErr
	}
	if !o.DryRun {
		return helm.Result{Description: "Upgrade complete"}, nil
	}
	manifest := f.manifest
	if manifest == "" {
		manifest = "---\nkind: ConfigMap\n---\nkind: Service\n"
	}
	return helm.Result{Description: "Dry run complete", Status: "pending-upgrade", Version: 3, Manifest: manifest}, nil
}

func (f *fakeHelm) Rollback(_ context.Context, _, _ string, revision int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rollbackErr != nil {
		return "", f.rollbackErr
	}
	f.rolled = append(f.rolled, revision)
	return "Rollback complete", nil
}

func (f *fakeHelm) Uninstall(_ context.Context, namespace, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.uninstallErr != nil {
		return "", f.uninstallErr
	}
	f.uninstalled = append(f.uninstalled, namespace+"/"+name)
	return `release "` + name + `" uninstalled`, nil
}

func (f *fakeHelm) listedNamespaces() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.listNames...)
}

func (f *fakeHelm) upgradeCalls() []helm.UpgradeOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]helm.UpgradeOptions(nil), f.upgrades...)
}

func (f *fakeHelm) rolledRevisions() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.rolled...)
}

func (f *fakeHelm) uninstalledReleases() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.uninstalled...)
}

// testReleases are the releases the fake cluster has: one healthy and one that
// failed, in two namespaces.
func testReleases() []helm.Release {
	return []helm.Release{
		{Name: "web", Namespace: "kubelens-test", Revision: 2, Updated: time.Now().Add(-time.Hour),
			Status: "deployed", Chart: "web-1.2.0", AppVersion: "1.2.0"},
		{Name: "broken", Namespace: "default", Revision: 1, Updated: time.Now().Add(-2 * time.Hour),
			Status: "failed", Chart: "broken-0.1.0", AppVersion: "0.1.0"},
	}
}

// testHistory is the history of the healthy release.
func testHistory() []helm.Revision {
	now := time.Now()
	return []helm.Revision{
		{Revision: 1, Updated: now.Add(-2 * time.Hour), Status: "superseded", Chart: "web-1.1.0", AppVersion: "1.1.0", Description: "Install complete"},
		{Revision: 2, Updated: now.Add(-time.Hour), Status: "deployed", Chart: "web-1.2.0", AppVersion: "1.2.0", Description: "Upgrade complete"},
	}
}

// helmState is a live window whose Helm tab asks a fake helm.
func helmState(t *testing.T) (*State, *fakeHelm) {
	t.Helper()
	s, _ := testState(t)
	fake := &fakeHelm{
		releases: testReleases(),
		values:   map[string]string{"kubelens-test/web": "color: blue\nreplicas: 2\n"},
		history:  testHistory(),
	}
	s.helm = fake
	s.helmErr = ""
	s.helmReady = false
	return s, fake
}

// openHelm shows the Helm tab and waits for helm to answer.
func openHelm(t *testing.T, s *State) {
	t.Helper()
	s.openView(kindHelm, allNamespaces)
	waitHelmListed(t, s)
}

// waitHelmListed flushes what the background brought until helm listed.
func waitHelmListed(t *testing.T, s *State) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		s.refresh()
		if s.helmReady && !s.helmLoading {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("helm did not list: ready %v loading %v error %q", s.helmReady, s.helmLoading, s.helmListErr)
}

// waitState flushes until done, so a test waits for what the background brings
// rather than for a duration.
func waitState(t *testing.T, s *State, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		s.refresh()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// chooseRelease chooses the row of a release and answers what the table holds
// for it.
func chooseRelease(t *testing.T, s *State, name string) helm.Release {
	t.Helper()
	for i, row := range s.shown {
		if row.Name != name {
			continue
		}
		s.chooseRow(i)
		release, ok := s.releaseOf(row)
		if !ok {
			t.Fatalf("the table's row %q is not one of the releases read", name)
		}
		return release
	}
	t.Fatalf("no release %q in the table: %v", name, releaseNames(s.shown))
	return helm.Release{}
}

func releaseNames(rows []model.Row) []string {
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	return names
}

func TestHelmTabListsTheReleases(t *testing.T) {
	s, fake := helmState(t)
	openHelm(t, s)

	if s.kind != kindHelm {
		t.Fatalf("the tab shows %q, want the Helm releases", s.kind)
	}
	if got, want := len(s.shown), 2; got != want {
		t.Fatalf("the table shows %d releases, want %d", got, want)
	}
	// The table starts by name, and carries helm's columns.
	first := s.shown[0]
	if first.Name != "broken" || first.Status != "failed" {
		t.Errorf("first row = %q %q, want the failed release by name", first.Name, first.Status)
	}
	if got, want := first.Value(model.KeyChart), "broken-0.1.0"; got != want {
		t.Errorf("chart cell = %q, want %q", got, want)
	}
	if got, want := first.Value(model.KeyRevision), "1"; got != want {
		t.Errorf("revision cell = %q, want %q", got, want)
	}
	if got, want := first.Value(model.KeyAppVersion), "0.1.0"; got != want {
		t.Errorf("app version cell = %q, want %q", got, want)
	}
	// Every namespace was asked for once.
	if got := fake.listedNamespaces(); len(got) != 1 || got[0] != "" {
		t.Errorf("helm was asked for namespaces %q, want every namespace once", got)
	}
	if got, want := s.tabLabel(s.viewState), "Releases · all namespaces"; got != want {
		t.Errorf("tab label = %q, want %q", got, want)
	}
	// The releases are not the watch's rows: a frame must not write another
	// kind's objects over them.
	for i := 0; i < 3; i++ {
		s.flush()
		s.refresh()
	}
	if got := releaseNames(s.rows); !slices.Equal(got, []string{"web", "broken"}) {
		t.Errorf("rows = %v, want the releases after frames", got)
	}
}

func TestHelmRowsFollowTheNamespaceFilter(t *testing.T) {
	s, fake := helmState(t)
	openHelm(t, s)
	helmTab := s.tabIdx

	// A tab of its own for one namespace, as the catalog opens it: helm is asked
	// for that namespace, and the table shows only what it answered.
	s.openView(kindHelm, "default")
	waitState(t, s, "the namespace's releases", func() bool {
		return s.helmListedFor == "default" && len(s.shown) == 1 && s.shown[0].Name == "broken"
	})
	if got := releaseNames(s.shown); !slices.Equal(got, []string{"broken"}) {
		t.Errorf("rows = %v, want the one release in default", got)
	}
	names := fake.listedNamespaces()
	if names[len(names)-1] != "default" {
		t.Errorf("helm was asked for namespaces %q, want default last", names)
	}
	// Back on the tab that shows every namespace: helm is asked for them again.
	s.selectView(helmTab)
	waitState(t, s, "every namespace again", func() bool {
		return s.helmListedFor == "" && len(s.shown) == 2
	})
}

func TestHelmListErrorIsShownAndKept(t *testing.T) {
	t.Setenv("KUBELENS_LOGS", t.TempDir())
	s, fake := helmState(t)
	fake.listErr = errors.New("Error: Kubernetes cluster unreachable: dial tcp 127.0.0.1:52327: connect: connection refused")
	s.openView(kindHelm, allNamespaces)
	waitState(t, s, "helm's refusal", func() bool { return !s.helmLoading })

	if !strings.Contains(s.helmListErr, "cluster unreachable") {
		t.Errorf("the window kept %q, want what helm said", s.helmListErr)
	}
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	for _, want := range []string{"helm could not list the releases", "Kubernetes cluster unreachable"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
}

func TestHelmTabSaysWhereToGetHelm(t *testing.T) {
	s, _ := testState(t)
	s.helm, s.helmErr = nil, "helm was not found: install it (mise use helm) or set its path in Settings"
	s.openView(kindHelm, allNamespaces)

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	for _, want := range []string{"Helm is not available", "Settings…", "Try again"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
}

func TestHelmTabSaysWhenThereAreNoReleases(t *testing.T) {
	s, fake := helmState(t)
	fake.releases = nil
	openHelm(t, s)

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("No Helm releases here") {
		t.Errorf("the empty tab does not say it is empty; texts %q", tt.Texts())
	}
}

func TestHelmDetailShowsTheValuesOfTheRelease(t *testing.T) {
	s, _ := helmState(t)
	openHelm(t, s)
	chooseRelease(t, s, "web")
	s.openDetail()

	if s.detail == nil || s.detail.Kind != "Helm release" || s.detail.Name != "web" {
		t.Fatalf("panel = %+v, want the release's detail", s.detail)
	}
	if !s.detailOpen {
		t.Fatal("the panel did not open")
	}
	waitState(t, s, "the release's values", func() bool {
		return strings.Contains(s.yaml.Buffer.String(), "color: blue")
	})
	fields := map[string]string{}
	for _, field := range s.detail.Fields {
		fields[field.Name] = field.Value
	}
	if fields["Chart"] != "web-1.2.0" || fields["Revision"] != "2" || fields["App version"] != "1.2.0" {
		t.Errorf("fields = %v, want the release's chart, revision and app version", fields)
	}
}

func TestUpgradeNeedsADryRunOfTheValuesItWrites(t *testing.T) {
	s, fake := helmState(t)
	openHelm(t, s)
	release := chooseRelease(t, s, "web")
	s.openDetail()
	s.openUpgrade(release)

	if !s.upgradeOpen {
		t.Fatal("the upgrade page did not open")
	}
	s.upgradeChart = "./chart"
	if s.upgradeReady() {
		t.Error("the page offers to write before the cluster rendered anything")
	}
	s.runUpgrade()
	if calls := fake.upgradeCalls(); len(calls) != 0 {
		t.Fatalf("helm was asked to upgrade before a check: %+v", calls)
	}

	// The values arrive from the release, and the check renders them.
	waitState(t, s, "the release's values", func() bool { return !s.upgradeValues.Buffer.Modified() && s.upgradeValues.Buffer.Len() > 0 })
	s.checkUpgrade()
	waitState(t, s, "the dry run", func() bool { return !s.upgradeChecking })
	if s.upgradeErr != "" {
		t.Fatalf("the dry run failed: %s", s.upgradeErr)
	}
	if !s.upgradePassed {
		t.Fatal("the dry run passed but the page does not know it")
	}
	if !s.upgradeReady() {
		t.Fatal("the page does not offer to write what it checked")
	}
	if !strings.Contains(s.upgradeResult.Manifest, "ConfigMap") {
		t.Errorf("the dry run rendered %q, want the manifests", s.upgradeResult.Manifest)
	}

	calls := fake.upgradeCalls()
	if len(calls) != 1 || !calls[0].DryRun || calls[0].Chart != "./chart" || calls[0].Namespace != "kubelens-test" {
		t.Fatalf("helm was asked %+v, want one dry run of ./chart in the release's namespace", calls)
	}
	if !strings.Contains(calls[0].Values, "color: blue") {
		t.Errorf("the dry run was given %q, want the values edited", calls[0].Values)
	}

	// Values changed after the check are not what was checked.
	s.upgradeValues.Buffer.Reset("color: red\n")
	if s.upgradeReady() {
		t.Fatal("the page offers to write values the cluster has not rendered")
	}
	s.upgradeValues.Buffer.Reset(calls[0].Values)

	s.runUpgrade()
	waitState(t, s, "the upgrade", func() bool { return !s.upgradeOpen && !s.upgradeBusy })
	calls = fake.upgradeCalls()
	last := calls[len(calls)-1]
	if last.DryRun {
		t.Error("the write was a dry run")
	}
	if !strings.Contains(s.status, "upgraded web") {
		t.Errorf("status = %q, want it to say what happened", s.status)
	}
	// The table reads the releases again after a change.
	waitHelmListed(t, s)
}

func TestUpgradeSaysWhyItCannotRender(t *testing.T) {
	s, fake := helmState(t)
	openHelm(t, s)
	release := chooseRelease(t, s, "web")
	s.openUpgrade(release)

	s.upgradeChart = "  "
	s.checkUpgrade()
	if !strings.Contains(s.upgradeErr, "chart") {
		t.Errorf("error = %q, want one that names the missing chart", s.upgradeErr)
	}
	if len(fake.upgradeCalls()) != 0 {
		t.Error("helm was run without a chart")
	}

	// A cluster that refuses the render keeps its words, and the page stays.
	s.upgradeChart = "./chart"
	fake.upgradeErr = errors.New(`Error: values don't meet the specifications of the schema(s) in the following chart(s):
kubelens-probe:
- (root): Additional property color is not allowed`)
	s.checkUpgrade()
	waitState(t, s, "the refusal", func() bool { return !s.upgradeChecking })
	if !strings.Contains(s.upgradeErr, "Additional property color") {
		t.Errorf("error = %q, want helm's own words", s.upgradeErr)
	}
	if s.upgradePassed || s.upgradeReady() {
		t.Error("a refused render left the page offering to write")
	}
	if !s.upgradeOpen {
		t.Error("the page closed on a refusal")
	}
}

func TestRollbackWantsTheRevisionConfirmed(t *testing.T) {
	s, fake := helmState(t)
	openHelm(t, s)
	release := chooseRelease(t, s, "web")

	s.openHistory(release, true)
	waitState(t, s, "the history", func() bool { return !s.historyLoading })
	if got, want := len(s.historyRevs), 2; got != want {
		t.Fatalf("history holds %d revisions, want %d", got, want)
	}

	// A revision is not rolled back to before it is confirmed.
	s.runRollback(1)
	if got := fake.rolledRevisions(); len(got) != 0 {
		t.Fatalf("helm rolled back without a confirmation: %v", got)
	}
	s.historyConfirm = 1
	s.runRollback(1)
	waitState(t, s, "the rollback", func() bool { return !s.historyOpen && !s.historyBusy })
	if got, want := fake.rolledRevisions(), []int{1}; !slices.Equal(got, want) {
		t.Errorf("helm rolled back to %v, want %v", got, want)
	}
	if !strings.Contains(s.status, "back to revision 1") {
		t.Errorf("status = %q, want it to say what happened", s.status)
	}
}

func TestUninstallWantsTheReleaseNameTyped(t *testing.T) {
	s, fake := helmState(t)
	openHelm(t, s)
	release := chooseRelease(t, s, "web")
	s.openDetail()
	_ = release

	s.askUninstall()
	if s.confirm != confirmHelmUninstall || !s.modalOpen {
		t.Fatalf("dialog %v open %v, want an uninstall question", s.confirm, s.modalOpen)
	}
	s.typed = "wbe"
	s.runUninstall()
	if s.actionErr == "" {
		t.Fatal("a mistyped name went through")
	}
	if got := fake.uninstalledReleases(); len(got) != 0 {
		t.Fatalf("helm uninstalled without the name typed: %v", got)
	}

	s.typed = "web"
	s.runUninstall()
	waitState(t, s, "the uninstall", func() bool { return !s.modalOpen })
	if got, want := fake.uninstalledReleases(), []string{"kubelens-test/web"}; !slices.Equal(got, want) {
		t.Errorf("helm uninstalled %v, want %v", got, want)
	}
	if !strings.Contains(s.status, "uninstalled web") {
		t.Errorf("status = %q, want it to say what happened", s.status)
	}
}

func TestHelmRowMenuOffersWhatAReleaseNeeds(t *testing.T) {
	s, _ := helmState(t)
	openHelm(t, s)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()

	if err := tt.RightClick("web"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, want := range []string{"Upgrade…", "Rollback…", "History", "Get values", "Copy", "Uninstall…"} {
		if !slices.Contains(menu, want) {
			t.Errorf("the release's menu has no %q: %v", want, menu)
		}
	}
	for _, unwanted := range []string{"Edit YAML…", "Delete…", "Scale…", "Restart…"} {
		if slices.Contains(menu, unwanted) {
			t.Errorf("the release's menu offers %q, which is not helm's: %v", unwanted, menu)
		}
	}
}

func TestUpgradePageShowsWhatTheDryRunRendered(t *testing.T) {
	s, fake := helmState(t)
	openHelm(t, s)
	release := chooseRelease(t, s, "web")
	s.openUpgrade(release)
	s.upgradeChart = "./chart"
	waitState(t, s, "the values", func() bool { return s.upgradeValues.Buffer.Len() > 0 })
	s.checkUpgrade()
	waitState(t, s, "the dry run", func() bool { return s.upgradePassed })
	_ = fake

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	for _, want := range []string{"Upgrade web", "Check (dry run)", "Upgrade", "Cancel",
		"The dry run rendered 2 objects: Dry run complete"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
}

func TestHistoryPageListsTheRevisions(t *testing.T) {
	s, _ := helmState(t)
	openHelm(t, s)
	release := chooseRelease(t, s, "web")
	s.openHistory(release, true)
	waitState(t, s, "the history", func() bool { return !s.historyLoading })

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	for _, want := range []string{"History · web", "r1", "r2", "Roll back…", "Install complete", "Upgrade complete"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}

	// Choosing a revision asks before taking the release back.
	if err := tt.Click("Roll back…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.historyConfirm == 0 {
		t.Fatal("choosing a revision did not ask to confirm it")
	}
	if !tt.HasText("Roll web back to revision " + itoa(s.historyConfirm) + "?") {
		t.Errorf("the page does not ask about the revision; texts %q", tt.Texts())
	}
}

// itoa is strconv.Itoa for the assertions above, kept short.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func TestHelmTabKeepsItsKindWhenTabsSwitch(t *testing.T) {
	s, _ := helmState(t)
	openHelm(t, s)
	pods := s.tabIdx

	// Another tab for the pods, then back: the Helm tab still shows its releases
	// and the watch did not write over them.
	s.openView(kube.KindPods, allNamespaces)
	waitState(t, s, "the pod tab", func() bool { return s.kind == kube.KindPods })
	s.selectView(pods)
	waitState(t, s, "the helm tab", func() bool { return s.kind == kindHelm })
	if got := releaseNames(s.shown); len(got) != 2 && !slices.Equal(got, []string{"web", "broken"}) {
		t.Errorf("rows after coming back = %v, want the releases", got)
	}
}
