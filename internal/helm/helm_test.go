package helm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// scripted is a client whose helm answers from a function rather than from a
// binary, so a test can state exactly what helm says and check what it was asked.
func scripted(t *testing.T, answer func(args ...string) (string, string, error)) *Client {
	t.Helper()
	c := New("helm", "docker-desktop")
	c.run = func(_ context.Context, args ...string) (string, string, error) {
		return answer(args...)
	}
	return c
}

// hasArgs reports whether the command holds every wanted flag, in order.
func hasArgs(args []string, wanted ...string) bool {
	joined := " " + strings.Join(args, " ") + " "
	return strings.Contains(joined, " "+strings.Join(wanted, " ")+" ")
}

func TestListParsesWhatHelmPrints(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		return `[{"name":"zadig","namespace":"zadig","revision":"3","updated":"2026-11-08 01:36:28.7879124 +0800 CST","status":"deployed","chart":"zadig-5.0.0","app_version":"5.0.0"},
		         {"name":"probe","namespace":"kubelens-test","revision":"1","updated":"2026-11-26 08:07:08.2291917 +0800 CST","status":"failed","chart":"probe-0.1.0","app_version":""}]`, "", nil
	})
	releases, err := c.List(context.Background(), "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(releases) != 2 {
		t.Fatalf("got %d releases, want 2", len(releases))
	}
	first := releases[0]
	if first.Name != "zadig" || first.Namespace != "zadig" || first.Revision != 3 || first.Status != "deployed" ||
		first.Chart != "zadig-5.0.0" || first.AppVersion != "5.0.0" {
		t.Errorf("first release = %+v, want the fields helm listed", first)
	}
	if first.Updated.IsZero() || first.Updated.Year() != 2026 {
		t.Errorf("Updated = %v, want the time helm printed", first.Updated)
	}
	if got, want := releases[1].ID(), "kubelens-test/probe"; got != want {
		t.Errorf("ID() = %q, want %q", got, want)
	}
}

func TestListAsksTheContextAndTheNamespace(t *testing.T) {
	var asked []string
	c := scripted(t, func(args ...string) (string, string, error) {
		asked = args
		return "[]", "", nil
	})
	if _, err := c.List(context.Background(), "kubelens-test"); err != nil {
		t.Fatalf("List: %v", err)
	}
	if !hasArgs(asked, "--kube-context", "docker-desktop") {
		t.Errorf("helm was asked %q, want the kube context named", asked)
	}
	if !hasArgs(asked, "-n", "kubelens-test") || hasArgs(asked, "--all-namespaces") {
		t.Errorf("helm was asked %q, want one namespace", asked)
	}

	if _, err := c.List(context.Background(), ""); err != nil {
		t.Fatalf("List: %v", err)
	}
	if !hasArgs(asked, "--all-namespaces") || !hasArgs(asked, "--kube-context", "docker-desktop") {
		t.Errorf("helm was asked %q, want every namespace", asked)
	}
	if !hasArgs(asked, "-o", "json") {
		t.Errorf("helm was asked %q, want JSON", asked)
	}
}

func TestListKeepsWhatHelmSaid(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		return "", `Error: release: not found`, errors.New("exit status 1")
	})
	_, err := c.List(context.Background(), "")
	if err == nil {
		t.Fatal("List of a failing helm answered no error")
	}
	if got := err.Error(); got != `Error: release: not found` {
		t.Errorf("error = %q, want helm's own words", got)
	}
	var helmErr *Error
	if !errors.As(err, &helmErr) || helmErr.Args == nil {
		t.Errorf("error is %T, want the command it ran", err)
	}
}

func TestListRefusesAnswersThatAreNotReleases(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		return "NAME\tNAMESPACE\n", "", nil
	})
	if _, err := c.List(context.Background(), ""); err == nil {
		t.Fatal("a table where JSON was asked answered no error")
	}
}

func TestHistoryParsesRevisions(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		if !hasArgs(args, "history", "probe") || !hasArgs(args, "-o", "json") {
			t.Errorf("helm was asked %q, want the history of probe as JSON", args)
		}
		return `[{"revision":1,"updated":"2026-11-26T08:07:08.2291917+08:00","status":"deployed","chart":"probe-0.1.0","app_version":"1.0","description":"Install complete"},
		         {"revision":2,"updated":"2026-11-26T08:10:00+08:00","status":"superseded","chart":"probe-0.1.0","app_version":"1.0","description":"Upgrade complete"}]`, "", nil
	})
	revisions, err := c.History(context.Background(), "kubelens-test", "probe")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(revisions) != 2 {
		t.Fatalf("got %d revisions, want 2", len(revisions))
	}
	if revisions[1].Revision != 2 || revisions[1].Description != "Upgrade complete" || revisions[1].Updated.IsZero() {
		t.Errorf("second revision = %+v, want the revision helm listed", revisions[1])
	}
}

func TestValuesTreatsNullAsNone(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		if !hasArgs(args, "get", "values", "probe") || !hasArgs(args, "-o", "yaml") {
			t.Errorf("helm was asked %q, want the values as YAML", args)
		}
		return "null\n", "", nil
	})
	got, err := c.Values(context.Background(), "kubelens-test", "probe", false)
	if err != nil {
		t.Fatalf("Values: %v", err)
	}
	if got != "" {
		t.Errorf("Values = %q, want nothing for a release with no user values", got)
	}
}

func TestUpgradeWritesTheValuesAndAsksForADryRun(t *testing.T) {
	var values string
	var askedForDryRun bool
	c := scripted(t, func(args ...string) (string, string, error) {
		if !hasArgs(args, "upgrade", "probe", "./chart", "-n", "kubelens-test") {
			t.Errorf("helm was asked %q, want an upgrade of probe from ./chart", args)
		}
		if !hasArgs(args, "--kube-context", "docker-desktop") {
			t.Errorf("helm was asked %q, want the kube context named", args)
		}
		askedForDryRun = hasArgs(args, "--dry-run=server")
		// The -f path is where the values were written, and it is gone once
		// the call returns: read it now.
		for i, arg := range args {
			if arg == "-f" && i+1 < len(args) {
				data, err := os.ReadFile(args[i+1])
				if err != nil {
					t.Fatalf("reading the values file: %v", err)
				}
				values = string(data)
			}
		}
		return `{"info":{"description":"Dry run complete","status":"pending-upgrade"},"version":2,"manifest":"---\nkind: ConfigMap\n"}`,
			"", nil
	})
	result, err := c.Upgrade(context.Background(), UpgradeOptions{
		Name: "probe", Namespace: "kubelens-test", Chart: "./chart",
		Values: "color: green\n", DryRun: true,
	})
	if err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	if !askedForDryRun {
		t.Error("the dry run was not asked for")
	}
	if values != "color: green\n" {
		t.Errorf("helm was given values %q, want what the editor holds", values)
	}
	if result.Description != "Dry run complete" || result.Version != 2 || !strings.Contains(result.Manifest, "ConfigMap") {
		t.Errorf("result = %+v, want what the dry run rendered", result)
	}

	// The real upgrade is the same command without the dry run.
	if _, err := c.Upgrade(context.Background(), UpgradeOptions{
		Name: "probe", Namespace: "kubelens-test", Chart: "./chart", Values: "{}\n",
	}); err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	if askedForDryRun {
		t.Error("a real upgrade asked for a dry run")
	}
}

func TestUpgradeWithoutAChartSaysWhy(t *testing.T) {
	c := scripted(t, func(args ...string) (string, string, error) {
		t.Fatal("helm was run without a chart")
		return "", "", nil
	})
	_, err := c.Upgrade(context.Background(), UpgradeOptions{Name: "probe", Namespace: "ns"})
	if err == nil || !strings.Contains(err.Error(), "chart") {
		t.Errorf("err = %v, want one that names the missing chart", err)
	}
}

func TestRollbackAndUninstallNameTheRelease(t *testing.T) {
	var asked []string
	c := scripted(t, func(args ...string) (string, string, error) {
		asked = append([]string{}, args...)
		return "ok", "", nil
	})
	if _, err := c.Rollback(context.Background(), "ns", "probe", 3); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !hasArgs(asked, "rollback", "probe", "3", "-n", "ns", "--kube-context", "docker-desktop") {
		t.Errorf("helm was asked %q, want a rollback of probe to 3", asked)
	}
	if _, err := c.Uninstall(context.Background(), "ns", "probe"); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if !hasArgs(asked, "uninstall", "probe", "-n", "ns", "--kube-context", "docker-desktop") {
		t.Errorf("helm was asked %q, want an uninstall of probe", asked)
	}
}

func TestTimeoutSaysItNeverFinished(t *testing.T) {
	e := &Error{Args: []string{"list"}, Timeout: 90 * time.Second}
	if got := e.Error(); !strings.Contains(got, "1m30s") {
		t.Errorf("error = %q, want the timeout it hit", got)
	}
}

func TestFindUsesThePathItIsGiven(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "helm")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	found, err := Find(bin)
	if err != nil {
		t.Fatalf("Find(%q): %v", bin, err)
	}
	if found != bin {
		t.Errorf("Find = %q, want %q", found, bin)
	}

	if _, err := Find(filepath.Join(dir, "not-there")); err == nil || !strings.Contains(err.Error(), "not-there") {
		t.Errorf("Find of a missing path = %v, want an error naming it", err)
	}

	t.Setenv("KUBELENS_HELM", bin)
	if found, err := Find(""); err != nil || found != bin {
		t.Errorf("Find with KUBELENS_HELM = %q, %v, want %q", found, err, bin)
	}
}

// TestExecRunsAWrappedHelm proves the client really starts a helm and keeps what
// it wrote: the seam above cannot catch a broken command line.
func TestExecRunsAWrappedHelm(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the wrapper is a Windows batch file")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "fake helm.cmd")
	// The fake answers list with one release, and prints its arguments so the
	// test can check they arrived whole; a space in the path is on purpose.
	body := "@echo off\r\n" +
		"if \"%1\"==\"list\" (\r\n" +
		"  echo [{\"name\":\"probe\",\"namespace\":\"ns\",\"revision\":\"2\",\"updated\":\"2026-11-26 08:07:08.2291917 +0800 CST\",\"status\":\"deployed\",\"chart\":\"probe-0.1.0\",\"app_version\":\"1.0\"}]\r\n" +
		"  exit /b 0\r\n" +
		")\r\n" +
		"echo refused %* 1>&2\r\n" +
		"exit /b 1\r\n"
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(script, "docker-desktop")
	releases, err := c.List(context.Background(), "ns")
	if err != nil {
		t.Fatalf("List through a wrapper: %v", err)
	}
	if len(releases) != 1 || releases[0].Name != "probe" || releases[0].Revision != 2 {
		t.Fatalf("releases = %+v, want the one the wrapper printed", releases)
	}
	if _, err := c.Uninstall(context.Background(), "ns", "probe"); err == nil {
		t.Fatal("a refusing helm answered no error")
	} else if !strings.Contains(err.Error(), "refused") {
		t.Errorf("error = %q, want what the wrapper wrote to stderr", err)
	}
}
