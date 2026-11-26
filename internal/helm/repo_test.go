package helm

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestReposParseWhatHelmLists(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		if !hasArgs(args, "repo", "list", "-o", "json") {
			t.Errorf("helm was asked %q, want the repositories as JSON", args)
		}
		return `[{"name":"kubelens-repo","url":"http://127.0.0.1:18099"},{"name":"gloo","url":"https://storage.googleapis.com/gloo"}]`, "", nil
	})
	repos, err := c.Repos(context.Background())
	if err != nil {
		t.Fatalf("Repos: %v", err)
	}
	if len(repos) != 2 || repos[0] != (Repo{Name: "kubelens-repo", URL: "http://127.0.0.1:18099"}) {
		t.Fatalf("repos = %+v, want the two helm listed", repos)
	}
}

func TestReposOfAHelmWithNoneIsEmptyNotAnError(t *testing.T) {
	// helm answers [] for a helm with no repository at all; only its search
	// refuses to run without one. An empty list is what the page must show.
	c := scripted(t, func(args ...string) (string, string, error) { return "[]", "", nil })
	repos, err := c.Repos(context.Background())
	if err != nil || len(repos) != 0 {
		t.Fatalf("Repos of a helm with none = %v, %v, want none and no error", repos, err)
	}
}

func TestAddRepoAsksHelmAndKeepsItsWords(t *testing.T) {
	var asked []string
	c := scripted(t, func(args ...string) (string, string, error) {
		asked = args
		if hasArgs(args, "kubelens-repo", "http://127.0.0.1:18099") == false {
			return "", `Error: looks like "http://127.0.0.1:18099" is not a valid chart repository or cannot be reached`, errors.New("exit status 1")
		}
		return `"kubelens-repo" has been added to your repositories`, "", nil
	})
	said, err := c.AddRepo(context.Background(), " kubelens-repo ", " http://127.0.0.1:18099 ")
	if err != nil {
		t.Fatalf("AddRepo: %v", err)
	}
	if !strings.Contains(said, "has been added") {
		t.Errorf("AddRepo said %q, want helm's answer", said)
	}
	if !hasArgs(asked, "repo", "add", "kubelens-repo", "http://127.0.0.1:18099") {
		t.Errorf("helm was asked %q, want the name and the address", asked)
	}

	_, err = c.AddRepo(context.Background(), "half", "")
	if err == nil {
		t.Fatal("AddRepo with no address answered no error")
	}
}

func TestRemoveRepoAsksHelm(t *testing.T) {
	var asked []string
	c := scripted(t, func(args ...string) (string, string, error) {
		asked = args
		return `"kubelens-repo" has been removed from your repositories`, "", nil
	})
	if _, err := c.RemoveRepo(context.Background(), "kubelens-repo"); err != nil {
		t.Fatalf("RemoveRepo: %v", err)
	}
	if !hasArgs(asked, "repo", "remove", "kubelens-repo") {
		t.Errorf("helm was asked %q, want the repository removed", asked)
	}
}

func TestUpdateReposAsksHelm(t *testing.T) {
	var asked []string
	c := scripted(t, func(args ...string) (string, string, error) {
		asked = args
		return "Update Complete. ⎈Happy Helming!⎈", "", nil
	})
	said, err := c.UpdateRepos(context.Background())
	if err != nil {
		t.Fatalf("UpdateRepos: %v", err)
	}
	if !strings.Contains(said, "Update Complete") {
		t.Errorf("UpdateRepos said %q, want helm's answer", said)
	}
	if !hasArgs(asked, "repo", "update") {
		t.Errorf("helm was asked %q, want the indexes updated", asked)
	}
}

func TestSearchReadsChartsAndTheirNames(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		if !hasArgs(args, "search", "repo", "kubelens-repo", "-o", "json") {
			t.Errorf("helm was asked %q, want a search of the repository", args)
		}
		if hasArgs(args, "--versions") {
			t.Error("a search for the newest version asked for every version")
		}
		return `[{"name":"kubelens-repo/kubelens-probe","version":"0.2.0","app_version":"0.2.0","description":"a probe"}]`, "", nil
	})
	charts, err := c.Search(context.Background(), "kubelens-repo", false)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(charts) != 1 {
		t.Fatalf("got %d charts, want 1", len(charts))
	}
	got := charts[0]
	if got.Name != "kubelens-repo/kubelens-probe" || got.Chart != "kubelens-probe" ||
		got.Version != "0.2.0" || got.AppVersion != "0.2.0" || got.Description != "a probe" {
		t.Errorf("chart = %+v, want helm's entry with its chart name split out", got)
	}
}

func TestSearchForEveryVersionAsksForThem(t *testing.T) {
	var asked []string
	c := scripted(t, func(args ...string) (string, string, error) {
		asked = args
		return `[{"name":"kubelens-repo/kubelens-probe","version":"0.2.0","app_version":"0.2.0"},
		         {"name":"kubelens-repo/kubelens-probe","version":"0.1.0","app_version":"0.1.0"}]`, "", nil
	})
	charts, err := c.Search(context.Background(), "kubelens-repo/kubelens-probe", true)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !hasArgs(asked, "--versions") {
		t.Errorf("helm was asked %q, want every version", asked)
	}
	if len(charts) != 2 || charts[0].Version != "0.2.0" || charts[1].Version != "0.1.0" {
		t.Fatalf("charts = %+v, want both versions newest first", charts)
	}
}

func TestSearchOfNothingIsEmpty(t *testing.T) {
	// helm answers [] for a chart a repository does not have, and that is not
	// an error: the page says the search found nothing.
	c := scripted(t, func(args ...string) (string, string, error) { return "[]", "", nil })
	charts, err := c.Search(context.Background(), "kubelens-repo/nope", false)
	if err != nil || len(charts) != 0 {
		t.Fatalf("Search of nothing = %v, %v, want none and no error", charts, err)
	}
}

func TestSearchWithoutARepositoryKeepsHelmsWords(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		return "", "Error: no repositories configured", errors.New("exit status 1")
	})
	_, err := c.Search(context.Background(), "kubelens-repo", false)
	if err == nil || err.Error() != "Error: no repositories configured" {
		t.Fatalf("error = %v, want helm's own words", err)
	}
}

func TestInstallRendersAndNamesTheVersion(t *testing.T) {
	var asked []string
	c := scripted(t, func(args ...string) (string, string, error) {
		asked = args
		return `{"name":"probe","info":{"description":"Dry run complete","status":"pending-install"},"version":1,"manifest":"---\nkind: ConfigMap\n"}`, "", nil
	})
	result, err := c.Install(context.Background(), InstallOptions{
		Name: "probe", Namespace: "kubelens-test", Chart: "kubelens-repo/kubelens-probe",
		Version: "0.2.0", Values: "color: green\n", DryRun: true,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if result.Description != "Dry run complete" || result.Version != 1 || !strings.Contains(result.Manifest, "ConfigMap") {
		t.Errorf("result = %+v, want what helm rendered", result)
	}
	for _, want := range [][]string{
		{"install", "probe", "kubelens-repo/kubelens-probe"},
		{"-n", "kubelens-test"},
		{"--version", "0.2.0"},
		{"--dry-run=server"},
		{"-o", "json"},
		{"--kube-context", "docker-desktop"},
	} {
		if !hasArgs(asked, want...) {
			t.Errorf("helm was asked %q, want %q", asked, want)
		}
	}
	if !hasArgs(asked, "--timeout") {
		t.Errorf("helm was asked %q, want a timeout it cannot wait past", asked)
	}
}

func TestInstallRefusesAnIncompleteRelease(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		t.Fatal("helm ran for an install that names no release")
		return "", "", nil
	})
	for _, o := range []InstallOptions{
		{Namespace: "ns", Chart: "repo/chart"},
		{Name: "probe", Namespace: "ns"},
		{Name: "probe", Chart: "repo/chart"},
	} {
		if _, err := c.Install(context.Background(), o); err == nil {
			t.Errorf("Install(%+v) answered no error", o)
		}
	}
}

func TestInstallKeepsWhatHelmSaidOfAFailedInstall(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		return "", `Error: INSTALLATION FAILED: namespaces "nope" not found`, errors.New("exit status 1")
	})
	_, err := c.Install(context.Background(), InstallOptions{Name: "probe", Namespace: "nope", Chart: "repo/chart"})
	if err == nil || !strings.Contains(err.Error(), `namespaces "nope" not found`) {
		t.Fatalf("error = %v, want helm's own words", err)
	}
}

func TestChartNameOfARelease(t *testing.T) {
	for _, tc := range []struct{ chart, want string }{
		{"kubelens-probe-0.2.0", "kubelens-probe"},
		{"cert-manager-1.14.0", "cert-manager"},
		{"zadig-5.0.0", "zadig"},
		{"probe", "probe"},
		{"my-chart-1.0.0-rc.1", "my-chart"},
		{"kubelens-probe", "kubelens-probe"},
	} {
		if got := ChartNameOf(tc.chart); got != tc.want {
			t.Errorf("ChartNameOf(%q) = %q, want %q", tc.chart, got, tc.want)
		}
	}
}

func TestInstallWritesTheValuesHelmIsGiven(t *testing.T) {
	c := New("helm", "docker-desktop")
	c.run = func(_ context.Context, args ...string) (string, string, error) {
		path := ""
		for i, arg := range args {
			if arg == "-f" && i+1 < len(args) {
				path = args[i+1]
			}
		}
		if path == "" {
			t.Error("helm was asked to install without values")
			return "", "", nil
		}
		values, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("reading the values helm was given: %v", err)
		}
		if string(values) != "color: green\n" {
			t.Errorf("values = %q, want what the page holds", values)
		}
		return `{"info":{"description":"Dry run complete"},"version":1}`, "", nil
	}
	if _, err := c.Install(context.Background(), InstallOptions{
		Name: "probe", Namespace: "kubelens-test", Chart: "repo/chart", Values: "color: green\n",
	}); err != nil {
		t.Fatalf("Install: %v", err)
	}
}
