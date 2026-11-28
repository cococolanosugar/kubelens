package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/helm"
)

// Installing a release from a chart repository, and managing the repositories
// it comes from: what the pages ask helm, and what they show of its answers.

// helmRepos are the repositories the fake helm knows: one, so a page that needs
// one takes it without a choice.
func helmRepos() []helm.Repo {
	return []helm.Repo{{Name: "kubelens-repo", URL: "http://127.0.0.1:18099"}}
}

// helmCharts are the charts the fake repository offers: one chart, two versions.
func helmCharts() map[string][]helm.ChartEntry {
	return map[string][]helm.ChartEntry{
		"kubelens-repo": {
			{Name: "kubelens-repo/kubelens-probe", Chart: "kubelens-probe", Version: "0.2.0", AppVersion: "0.2.0"},
		},
		"kubelens-repo/kubelens-probe": {
			{Name: "kubelens-repo/kubelens-probe", Chart: "kubelens-probe", Version: "0.2.0", AppVersion: "0.2.0"},
			{Name: "kubelens-repo/kubelens-probe", Chart: "kubelens-probe", Version: "0.1.0", AppVersion: "0.1.0"},
		},
		"kubelens-repo/web": {
			{Name: "kubelens-repo/web", Chart: "web", Version: "1.3.0", AppVersion: "1.3.0"},
			{Name: "kubelens-repo/web", Chart: "web", Version: "1.2.0", AppVersion: "1.2.0"},
		},
	}
}

// repoHelm is a window whose helm knows one repository with one chart.
func repoHelm(t *testing.T) (*State, *fakeHelm) {
	t.Helper()
	s, fake := helmState(t)
	fake.repos = helmRepos()
	fake.charts = helmCharts()
	return s, fake
}

// waitFlushed flushes what the background brought until done answers true.
func waitFlushed(t *testing.T, s *State, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%s did not happen", what)
}

func TestReposPageListsWhatHelmKnows(t *testing.T) {
	s, _ := repoHelm(t)
	s.openRepos()
	if !s.reposOpen {
		t.Fatal("the repositories page did not open")
	}
	waitFlushed(t, s, "the repositories", func() bool { return s.helmReposReady })
	if len(s.helmRepos) != 1 || s.helmRepos[0].Name != "kubelens-repo" {
		t.Fatalf("repos = %+v, want the one helm knows", s.helmRepos)
	}
}

func TestAddingARepositoryAsksHelmAndReadsTheListAgain(t *testing.T) {
	s, fake := repoHelm(t)
	s.openRepos()
	waitFlushed(t, s, "the repositories", func() bool { return s.helmReposReady })

	s.repoNewName, s.repoNewURL = "bitnami", "https://charts.example.com"
	s.addRepo()
	waitFlushed(t, s, "the added repository", func() bool {
		return !s.repoBusy && len(s.helmRepos) == 2
	})
	if got, want := fake.addedRepositories(), []string{"bitnami https://charts.example.com"}; len(got) != 1 || got[0] != want[0] {
		t.Errorf("helm was asked to add %v, want %v", got, want)
	}
	if s.repoNewName != "" || s.repoNewURL != "" {
		t.Errorf("the form still holds %q %q, want it cleared", s.repoNewName, s.repoNewURL)
	}
	if !strings.Contains(s.repoNote, "has been added") {
		t.Errorf("the page says %q, want helm's answer", s.repoNote)
	}
}

func TestRemovingARepositoryAsksFirst(t *testing.T) {
	s, fake := repoHelm(t)
	s.openRepos()
	waitFlushed(t, s, "the repositories", func() bool { return s.helmReposReady })

	// Choosing Remove… asks; nothing is removed until the page is answered.
	s.repoConfirm = "kubelens-repo"
	if got := fake.removedRepositories(); len(got) != 0 {
		t.Fatalf("helm removed %v before the question was answered", got)
	}
	s.removeRepo()
	waitFlushed(t, s, "the removal", func() bool { return !s.repoBusy && len(s.helmRepos) == 0 })
	if got := fake.removedRepositories(); len(got) != 1 || got[0] != "kubelens-repo" {
		t.Errorf("helm was asked to remove %v, want kubelens-repo", got)
	}
	if s.repoConfirm != "" {
		t.Errorf("the page still asks about %q after the removal", s.repoConfirm)
	}
}

func TestUpdatingTheIndexesAsksHelm(t *testing.T) {
	s, fake := repoHelm(t)
	s.openRepos()
	waitFlushed(t, s, "the repositories", func() bool { return s.helmReposReady })
	s.updateRepos()
	waitFlushed(t, s, "the update", func() bool { return !s.repoBusy })
	if fake.updatesDone() != 1 {
		t.Errorf("helm updated %d times, want once", fake.updatesDone())
	}
}

func TestTheInstallPageTakesTheOnlyRepositoryAndItsChart(t *testing.T) {
	s, fake := repoHelm(t)
	s.openInstall()
	if !s.installOpen {
		t.Fatal("the install page did not open")
	}
	waitFlushed(t, s, "the chart and its versions", func() bool {
		return s.installRepo == "kubelens-repo" && len(s.installCharts) == 1 && len(s.installVersions) == 2
	})
	if s.installChart != "kubelens-probe" {
		t.Errorf("chart = %q, want the only one the repository has", s.installChart)
	}
	if s.installVersion != "0.2.0" {
		t.Errorf("version = %q, want the newest helm listed", s.installVersion)
	}
	if !slicesHas(fake.searched(), "kubelens-repo") || !slicesHas(fake.searched(), "kubelens-repo/kubelens-probe") {
		t.Errorf("helm was asked for %v, want the charts and then their versions", fake.searched())
	}
}

func TestInstallingWritesOnlyWhatWasChecked(t *testing.T) {
	s, fake := repoHelm(t)
	s.openInstall()
	waitFlushed(t, s, "the chart and its versions", func() bool { return len(s.installVersions) == 2 })

	s.installName, s.installNamespace = "probe", "kubelens-test"
	s.installValues.Buffer.Reset("color: green\n")
	if s.installReady() {
		t.Fatal("the page may write before anything was checked")
	}
	s.checkInstall()
	waitFlushed(t, s, "the dry run", func() bool { return s.installChecked != "" })
	if !s.installReady() {
		t.Fatalf("the page may not write after a check: %q %q", s.installErr, s.installChecked)
	}
	if s.installResult.Manifest == "" {
		t.Error("the dry run rendered no manifest")
	}

	// The values changed since the check: what it read is not what would be
	// written, so the write waits for another check.
	s.installValues.Buffer.Reset("color: blue\n")
	if s.installReady() {
		t.Fatal("the page may write values it never checked")
	}
	s.checkInstall()
	waitFlushed(t, s, "the second dry run", func() bool { return s.installChecked == s.installSignature() })
	s.runInstall()
	waitFlushed(t, s, "the install", func() bool { return !s.installOpen })

	calls := fake.installCalls()
	if len(calls) != 3 {
		t.Fatalf("helm was asked to install %d times, want two checks and a write", len(calls))
	}
	last := calls[len(calls)-1]
	if last.DryRun {
		t.Error("the last install was a dry run, want the write")
	}
	if last.Name != "probe" || last.Namespace != "kubelens-test" ||
		last.Chart != "kubelens-repo/kubelens-probe" || last.Version != "0.2.0" {
		t.Errorf("helm was asked %+v, want the release the page holds", last)
	}
	if !strings.Contains(last.Values, "color: blue") {
		t.Errorf("helm was asked to install values %q, want the checked ones", last.Values)
	}
	if calls[0].Values != "color: green\n" {
		t.Errorf("the first check read %q, want the values at that moment", calls[0].Values)
	}
}

func TestInstallKeepsWhatHelmSaysOfAFailedCheck(t *testing.T) {
	s, fake := repoHelm(t)
	s.openInstall()
	waitFlushed(t, s, "the chart", func() bool { return len(s.installVersions) == 2 })
	fake.mu.Lock()
	fake.installErr = errors.New(`Error: INSTALLATION FAILED: values don't meet the specifications of the schema(s) in the chart`)
	fake.mu.Unlock()

	s.installName, s.installNamespace = "probe", "kubelens-test"
	s.checkInstall()
	waitFlushed(t, s, "the failed check", func() bool { return !s.installChecking })
	if !strings.Contains(s.installErr, "values don't meet the specifications") {
		t.Errorf("the page says %q, want helm's own words", s.installErr)
	}
	if s.installReady() {
		t.Error("the page may write after a check the cluster refused")
	}
}

func TestTheInstallPageSaysWhenThereIsNoRepository(t *testing.T) {
	s, fake := helmState(t)
	fake.repos = nil
	s.openInstall()
	waitFlushed(t, s, "the empty list", func() bool { return s.helmReposReady })
	if s.installRepo != "" || len(s.installCharts) != 0 {
		t.Fatalf("the page chose %q with no repository to choose", s.installRepo)
	}
	if len(fake.searched()) != 0 {
		t.Errorf("helm was searched %v with no repository", fake.searched())
	}
}

func TestUpgradePicksAVersionFromARepository(t *testing.T) {
	s, fake := repoHelm(t)
	openHelm(t, s)
	release := helm.Release{Name: "web", Namespace: "kubelens-test", Revision: 2, Status: "deployed", Chart: "web-1.2.0"}
	s.openUpgrade(release)
	waitFlushed(t, s, "the versions of web", func() bool {
		return s.upgradeRepo == "kubelens-repo" && len(s.upgradeVersions) == 2
	})
	if got, want := s.upgradeChartRef(), "kubelens-repo/web"; got != want {
		t.Fatalf("chart reference = %q, want %q", got, want)
	}

	s.upgradeVersion = "1.3.0"
	s.useUpgradeVersion()
	if s.upgradeChart != "kubelens-repo/web" {
		t.Errorf("chart = %q, want the repository's reference", s.upgradeChart)
	}
	if s.upgradePassed {
		t.Error("choosing a version left the page marked as checked")
	}
	s.checkUpgrade()
	waitFlushed(t, s, "the upgrade check", func() bool { return s.upgradePassed })

	calls := fake.upgradeCalls()
	if len(calls) == 0 {
		t.Fatal("helm was never asked about the upgrade")
	}
	last := calls[len(calls)-1]
	if last.Version != "1.3.0" || last.Chart != "kubelens-repo/web" {
		t.Errorf("helm was asked %+v, want the version chosen", last)
	}
}

func TestPickingAChartRepositoryThatHasNoSuchChartSaysSo(t *testing.T) {
	s, _ := repoHelm(t)
	openHelm(t, s)
	release := helm.Release{Name: "gone", Namespace: "kubelens-test", Revision: 1, Status: "deployed", Chart: "gone-1.0.0"}
	s.openUpgrade(release)
	waitFlushed(t, s, "the empty search", func() bool {
		return s.upgradeRepo == "kubelens-repo" && !s.upgradeSearching
	})
	if !strings.Contains(s.upgradePickErr, "has no gone") {
		t.Errorf("the page says %q, want that the repository has no such chart", s.upgradePickErr)
	}
}

// slicesHas reports whether a slice holds want.
func slicesHas(have []string, want string) bool {
	for _, got := range have {
		if got == want {
			return true
		}
	}
	return false
}

func TestTheHelmToolbarOpensTheInstallPageAndTheRepositories(t *testing.T) {
	s, _ := repoHelm(t)
	openHelm(t, s)
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("Repos"); err != nil {
		t.Fatal(err)
	}
	if !s.reposOpen {
		t.Fatalf("the Repos button did not open the page; status %q", s.status)
	}
	s.closeRepos()
	tt = ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	if !s.installOpen {
		t.Fatalf("the Install button did not open the page; status %q", s.status)
	}
}

func TestTheRepositoriesPageDrawsWhatHelmKnows(t *testing.T) {
	s, _ := repoHelm(t)
	s.openRepos()
	waitFlushed(t, s, "the repositories", func() bool { return s.helmReposReady })
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	for _, want := range []string{"Chart repositories", "kubelens-repo", "http://127.0.0.1:18099", "Update the indexes"} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
}

func TestTheInstallPageDrawsTheReleaseItWouldMake(t *testing.T) {
	s, _ := repoHelm(t)
	s.openInstall()
	waitFlushed(t, s, "the chart and its versions", func() bool { return len(s.installVersions) == 2 })
	s.installName, s.installNamespace = "probe", "kubelens-test"
	s.checkInstall()
	waitFlushed(t, s, "the dry run", func() bool { return s.installChecked != "" })

	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame()
	for _, want := range []string{
		"Install a release", "Release name", "kubelens-repo", "kubelens-probe",
		"helm installs kubelens-repo/kubelens-probe at 0.2.0",
		"Check (dry run)", "Install", "The dry run rendered 1 object: Dry run complete",
	} {
		if !tt.HasText(want) {
			t.Errorf("the page has no %q; texts %q", want, tt.Texts())
		}
	}
}

func TestHelmChartsPageListsReposAndLaunchesInstall(t *testing.T) {
	s, _ := repoHelm(t)
	s.openView(kindHelmCharts, allNamespaces)
	waitFlushed(t, s, "charts list", func() bool { return s.helmReposReady && len(s.installCharts) == 1 })

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Helm Charts", "kubelens-repo", "kubelens-probe", "v0.2.0", "Install"} {
		if !tt.HasText(want) {
			t.Errorf("helm charts page missing %q; texts %q", want, tt.Texts())
		}
	}

	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	if !s.installOpen || s.installChart != "kubelens-probe" {
		t.Errorf("Install button did not prefill chart: open=%v chart=%q", s.installOpen, s.installChart)
	}
}
