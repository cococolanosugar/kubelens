package helm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Repo is one chart repository as `helm repo list` shows it: the name a chart
// reference starts with, and where its index lives.
type Repo struct {
	Name string
	URL  string
}

// ChartEntry is one chart a repository offers at one version, as
// `helm search repo` lists it. Name is the reference to install it by
// ("repo/chart"), while Chart is the chart's own name.
type ChartEntry struct {
	Name        string
	Chart       string
	Version     string
	AppVersion  string
	Description string
}

// InstallOptions is a new release: where its chart comes from, which version of
// it, and the values to render it with.
type InstallOptions struct {
	Name      string
	Namespace string
	// Chart is a repository reference ("repo/chart") or a path to a chart
	// directory: what helm is given to install.
	Chart string
	// Version picks one version of the chart, empty for the newest.
	Version string
	// Values is the YAML of the values to render with. Empty means the chart's
	// own defaults, which is a release given no values rather than an error.
	Values string
	// DryRun renders the release and lets the cluster validate it without
	// installing anything, which is what the window shows before a write.
	DryRun  bool
	Timeout time.Duration
}

// Repos reads the chart repositories helm knows.
func (c *Client) Repos(ctx context.Context) ([]Repo, error) {
	out, err := c.runCommand(ctx, 20*time.Second, "repo", "list", "-o", "json")
	if err != nil {
		return nil, err
	}
	// A helm with no repository at all answers an empty list, not an error:
	// helm's own `search` is the command that refuses to run without one.
	if said := strings.TrimSpace(out); said == "" {
		return nil, nil
	}
	var listed []listedRepo
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		return nil, fmt.Errorf("helm repo list answered something that is not a list of repositories: %w", err)
	}
	repos := make([]Repo, 0, len(listed))
	for _, r := range listed {
		repos = append(repos, Repo{Name: r.Name, URL: r.URL})
	}
	return repos, nil
}

// AddRepo adds a chart repository. helm validates the address by reading its
// index, so a repository that is not there fails here, in helm's own words.
func (c *Client) AddRepo(ctx context.Context, name, url string) (string, error) {
	name, url = strings.TrimSpace(name), strings.TrimSpace(url)
	if name == "" || url == "" {
		return "", errors.New("a repository needs a name and an address")
	}
	out, err := c.runCommand(ctx, 90*time.Second, "repo", "add", name, url)
	if err != nil {
		return out, err
	}
	return strings.TrimSpace(out), nil
}

// RemoveRepo forgets a chart repository.
func (c *Client) RemoveRepo(ctx context.Context, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("a repository needs a name")
	}
	out, err := c.runCommand(ctx, 30*time.Second, "repo", "remove", name)
	if err != nil {
		return out, err
	}
	return strings.TrimSpace(out), nil
}

// UpdateRepos refreshes every repository's index, which is a download of each
// index and so gets the longest bound of the repository commands.
func (c *Client) UpdateRepos(ctx context.Context) (string, error) {
	out, err := c.runCommand(ctx, 3*time.Minute, "repo", "update")
	if err != nil {
		return out, err
	}
	return strings.TrimSpace(out), nil
}

// Search lists the charts a repository reference offers: the newest version of
// each chart, or with everyVersion, every version of each.
func (c *Client) Search(ctx context.Context, ref string, everyVersion bool) ([]ChartEntry, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errors.New("a search needs a repository or a repository reference")
	}
	args := []string{"search", "repo", ref, "-o", "json"}
	if everyVersion {
		args = append(args, "--versions")
	}
	out, err := c.runCommand(ctx, 60*time.Second, args...)
	if err != nil {
		return nil, err
	}
	if said := strings.TrimSpace(out); said == "" {
		return nil, nil
	}
	var listed []listedChart
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		return nil, fmt.Errorf("helm search answered something that is not a list of charts: %w", err)
	}
	entries := make([]ChartEntry, 0, len(listed))
	for _, chart := range listed {
		entries = append(entries, ChartEntry{
			Name:        chart.Name,
			Chart:       chartName(chart.Name),
			Version:     chart.Version,
			AppVersion:  chart.AppVersion,
			Description: chart.Description,
		})
	}
	return entries, nil
}

// Install creates a release from chart, and changes the cluster unless this is
// a dry run.
func (c *Client) Install(ctx context.Context, o InstallOptions) (Result, error) {
	name, chart := strings.TrimSpace(o.Name), strings.TrimSpace(o.Chart)
	if name == "" {
		return Result{}, errors.New("an install needs a name for the release")
	}
	if chart == "" {
		return Result{}, errors.New("an install needs a chart: a repository reference, or a path to a chart directory")
	}
	namespace := strings.TrimSpace(o.Namespace)
	if namespace == "" {
		return Result{}, errors.New("an install needs a namespace")
	}
	dir, err := os.MkdirTemp("", "kubelens-install-")
	if err != nil {
		return Result{}, fmt.Errorf("making a directory for the values: %w", err)
	}
	defer os.RemoveAll(dir)
	values := o.Values
	if strings.TrimSpace(values) == "" {
		values = "{}\n"
	}
	path := filepath.Join(dir, "values.yaml")
	if err := os.WriteFile(path, []byte(values), 0o600); err != nil {
		return Result{}, fmt.Errorf("writing the values: %w", err)
	}
	args := []string{"install", name, chart, "-n", namespace, "-f", path, "-o", "json"}
	if version := strings.TrimSpace(o.Version); version != "" {
		args = append(args, "--version", version)
	}
	if o.DryRun {
		args = append(args, "--dry-run=server")
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	args = append(args, "--timeout", helmDuration(timeout))
	out, err := c.runCommand(ctx, timeout+30*time.Second, append(args, c.contextFlags()...)...)
	if err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(out) == "" {
		return Result{}, errors.New("helm answered nothing")
	}
	var answer upgradedRelease
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		return Result{}, fmt.Errorf("helm install answered something that is not a release: %w", err)
	}
	return Result{
		Description: answer.Info.Description,
		Status:      answer.Info.Status,
		Version:     answer.Version,
		Manifest:    answer.Manifest,
	}, nil
}

// chartName is the chart part of a search's name: helm lists "repo/chart".
func chartName(listed string) string {
	if i := strings.LastIndexByte(listed, '/'); i >= 0 {
		return listed[i+1:]
	}
	return listed
}

// ChartNameOf is the chart a release's chart field names: helm records
// "name-version", as in "kubelens-probe-0.2.0".
func ChartNameOf(chart string) string {
	chart = strings.TrimSpace(chart)
	// The version is the last dash-separated run that starts with a digit:
	// chart names carry dashes of their own ("cert-manager-1.14.0").
	for i := strings.LastIndexByte(chart, '-'); i > 0; i = strings.LastIndexByte(chart[:i], '-') {
		if next := chart[i+1:]; next != "" && next[0] >= '0' && next[0] <= '9' {
			return chart[:i]
		}
	}
	return chart
}

// helmDuration is a duration as helm's own --timeout flag writes it.
func helmDuration(d time.Duration) string {
	seconds := int(d / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return strconv.Itoa(seconds) + "s"
}

// The wire shapes of helm's repository and search JSON.

type listedRepo struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type listedChart struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	AppVersion  string `json:"app_version"`
	Description string `json:"description"`
}
