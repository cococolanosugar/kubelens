// Package helm runs the helm command line: the helm a person installed, with
// its repositories and plugins, as a subprocess rather than an SDK linked into
// the window (DESIGN §8.10).
//
// Every command names the kube context it runs against, so a release it lists
// belongs to the cluster the window shows rather than to whatever the kubeconfig
// marks current; a namespaced command names its namespace too. What helm says
// when a command fails is kept word for word: its stderr is usually the whole
// answer, from a chart that is not there to a value of the wrong type.
package helm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	sigyaml "sigs.k8s.io/yaml"
)

// DefaultTimeout bounds a command that does not say how long it may take.
const DefaultTimeout = 60 * time.Second

// Release is one release as `helm list` shows it.
type Release struct {
	Name       string
	Namespace  string
	Revision   int
	Updated    time.Time
	Status     string
	Chart      string
	AppVersion string
}

// ID names the release within a cluster, as a table follows its rows.
func (r Release) ID() string { return r.Namespace + "/" + r.Name }

// Revision is one entry of a release's history.
type Revision struct {
	Revision    int
	Updated     time.Time
	Status      string
	Chart       string
	AppVersion  string
	Description string
}

// UpgradeOptions is what an upgrade asks helm for: a release, the chart to
// render it from, and the values to render it with.
type UpgradeOptions struct {
	Name      string
	Namespace string
	// Chart is a path to a chart directory or a repository reference
	// ("repo/chart"): helm cannot upgrade a release without the chart, and a
	// release does not record where its chart came from.
	Chart string
	// Version picks one version of the chart, empty for the newest: upgrading
	// from a repository is how a release moves to a newer chart.
	Version string
	// Values is the YAML of the values to use. It is the whole set the user
	// supplies: chart defaults fill in whatever it leaves out.
	Values string
	// DryRun renders the upgrade without changing the cluster.
	DryRun  bool
	Timeout time.Duration
}

// Result is what an upgrade answered: what helm said it did, and the manifests
// it rendered, which is what a dry run is for.
type Result struct {
	Description string
	Status      string
	Version     int
	Manifest    string
}

// Error is a helm command that failed, with what helm said about it.
type Error struct {
	Args    []string
	Stderr  string
	Timeout time.Duration
	Err     error
}

// Error says what helm said, or that it never finished.
func (e *Error) Error() string {
	if e.Timeout > 0 {
		return fmt.Sprintf("helm did not finish within %s", e.Timeout)
	}
	if said := strings.TrimSpace(e.Stderr); said != "" {
		return said
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "helm failed"
}

// Unwrap reaches the error the command ended with, for errors.Is.
func (e *Error) Unwrap() error { return e.Err }

// Client runs helm against one kube context.
type Client struct {
	bin     string
	context string
	// run is the way the client runs a command. A test replaces it to script
	// helm's answers; the window leaves it nil and runs the binary.
	run func(ctx context.Context, args ...string) (stdout, stderr string, err error)
}

// New is a client of the helm at bin, asking the cluster of kubeContext.
func New(bin, kubeContext string) *Client {
	return &Client{bin: bin, context: kubeContext}
}

// Bin is the helm this client runs.
func (c *Client) Bin() string { return c.bin }

// Find locates helm: the path a person set in Settings, else the one on PATH,
// else the one mise installs, whose shims a window started from the desktop does
// not have on its PATH. KUBELENS_HELM names one for a run, as a test does.
func Find(override string) (string, error) {
	for _, candidate := range []string{strings.TrimSpace(override), strings.TrimSpace(os.Getenv("KUBELENS_HELM"))} {
		if candidate == "" {
			continue
		}
		if found, err := lookFor(candidate); err == nil {
			return found, nil
		} else if candidate == strings.TrimSpace(override) && override != "" {
			// A path typed in Settings that is not there is the person's own
			// answer to fix, not something to fall back from silently.
			return "", err
		}
	}
	if found, err := exec.LookPath("helm"); err == nil {
		return found, nil
	}
	for _, path := range miseHelms() {
		if fileExists(path) {
			return path, nil
		}
	}
	return "", errors.New("helm was not found: install it (mise use helm) or set its path in Settings")
}

// lookFor resolves a helm path or a command name.
func lookFor(candidate string) (string, error) {
	if fileExists(candidate) {
		return candidate, nil
	}
	if found, err := exec.LookPath(candidate); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("there is no helm at %s", candidate)
}

// miseHelms lists the places mise puts helm, newest layout first.
func miseHelms() []string {
	name := "helm"
	if runtime.GOOS == "windows" {
		name = "helm.exe"
	}
	var paths []string
	add := func(dir string) {
		if dir == "" {
			return
		}
		paths = append(paths, filepath.Join(dir, "shims", name))
		installs := filepath.Join(dir, "installs", "helm")
		if entries, err := os.ReadDir(installs); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					paths = append(paths, filepath.Join(installs, entry.Name(), name))
				}
			}
		}
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		add(filepath.Join(local, "mise"))
	}
	if dir, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(dir, ".local", "share", "mise"))
	}
	if share := os.Getenv("XDG_DATA_HOME"); share != "" {
		add(filepath.Join(share, "mise"))
	}
	return paths
}

// Version answers which helm this is, as `helm version --short` puts it.
func (c *Client) Version(ctx context.Context) (string, error) {
	out, err := c.runCommand(ctx, 15*time.Second, "version", "--short")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// List reads the releases of one namespace, or of every namespace when
// namespace is empty.
func (c *Client) List(ctx context.Context, namespace string) ([]Release, error) {
	args := []string{"list", "-o", "json", "--all"}
	if namespace == "" {
		args = append(args, "--all-namespaces")
	} else {
		args = append(args, "-n", namespace)
	}
	out, err := c.runCommand(ctx, 30*time.Second, append(args, c.contextFlags()...)...)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	var listed []listedRelease
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		return nil, fmt.Errorf("helm list answered something that is not a list of releases: %w", err)
	}
	releases := make([]Release, 0, len(listed))
	for _, r := range listed {
		revision, _ := strconv.Atoi(r.Revision)
		releases = append(releases, Release{
			Name:       r.Name,
			Namespace:  r.Namespace,
			Revision:   revision,
			Updated:    listTime(r.Updated),
			Status:     r.Status,
			Chart:      r.Chart,
			AppVersion: r.AppVersion,
		})
	}
	return releases, nil
}

// History reads the revisions of a release, oldest first.
func (c *Client) History(ctx context.Context, namespace, name string) ([]Revision, error) {
	args := append([]string{"history", name, "-n", namespace, "-o", "json"}, c.contextFlags()...)
	out, err := c.runCommand(ctx, 30*time.Second, args...)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	var listed []historyRevision
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		return nil, fmt.Errorf("helm history answered something that is not a list of revisions: %w", err)
	}
	revisions := make([]Revision, 0, len(listed))
	for _, r := range listed {
		revisions = append(revisions, Revision{
			Revision:    r.Revision,
			Updated:     stampTime(r.Updated),
			Status:      r.Status,
			Chart:       r.Chart,
			AppVersion:  r.AppVersion,
			Description: r.Description,
		})
	}
	return revisions, nil
}

// Values reads the values of a release as YAML: the ones a person supplied, or
// with all, the ones it really runs with.
func (c *Client) Values(ctx context.Context, namespace, name string, all bool) (string, error) {
	args := []string{"get", "values", name, "-n", namespace, "-o", "yaml"}
	if all {
		args = append(args, "--all")
	}
	out, err := c.runCommand(ctx, 30*time.Second, append(args, c.contextFlags()...)...)
	if err != nil {
		return "", err
	}
	if said := strings.TrimSpace(out); said == "" || said == "null" {
		return "", nil
	}
	return out, nil
}

// Manifest reads the rendered Kubernetes manifests for a release (`helm get manifest`).
func (c *Client) Manifest(ctx context.Context, namespace, name string) (string, error) {
	args := append([]string{"get", "manifest", name, "-n", namespace}, c.contextFlags()...)
	return c.runCommand(ctx, 30*time.Second, args...)
}

// Notes reads the release notes for a release (`helm get notes`).
func (c *Client) Notes(ctx context.Context, namespace, name string) (string, error) {
	args := append([]string{"get", "notes", name, "-n", namespace}, c.contextFlags()...)
	out, err := c.runCommand(ctx, 30*time.Second, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// ShowValues reads a chart's default values.yaml (`helm show values`).
func (c *Client) ShowValues(ctx context.Context, ref, version string) (string, error) {
	args := []string{"show", "values", ref}
	if v := strings.TrimSpace(version); v != "" {
		args = append(args, "--version", v)
	}
	return c.runCommand(ctx, 30*time.Second, args...)
}

// ShowReadme reads a chart's README.md (`helm show readme`).
func (c *Client) ShowReadme(ctx context.Context, ref, version string) (string, error) {
	args := []string{"show", "readme", ref}
	if v := strings.TrimSpace(version); v != "" {
		args = append(args, "--version", v)
	}
	out, err := c.runCommand(ctx, 30*time.Second, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// ManifestResource identifies a Kubernetes object rendered inside a Helm manifest.
type ManifestResource struct {
	APIVersion string
	Kind       string
	Namespace  string
	Name       string
}

// ParseManifestResources extracts top-level Kubernetes object identities from a
// multi-document Helm manifest YAML string.
func ParseManifestResources(manifest string) []ManifestResource {
	docs := strings.Split(manifest, "\n---")
	seen := map[string]bool{}
	out := make([]ManifestResource, 0, len(docs))
	for _, doc := range docs {
		doc = strings.TrimSpace(doc)
		doc = strings.TrimPrefix(doc, "---")
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}
		var obj struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Metadata   struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
		}
		if err := sigyaml.Unmarshal([]byte(doc), &obj); err != nil {
			continue
		}
		if obj.Kind == "" || obj.Metadata.Name == "" {
			continue
		}
		key := obj.Kind + "/" + obj.Metadata.Namespace + "/" + obj.Metadata.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ManifestResource{
			APIVersion: obj.APIVersion,
			Kind:       obj.Kind,
			Namespace:  obj.Metadata.Namespace,
			Name:       obj.Metadata.Name,
		})
	}
	return out
}

// Upgrade renders the release with chart and values, and changes the cluster
// unless this is a dry run.
func (c *Client) Upgrade(ctx context.Context, o UpgradeOptions) (Result, error) {
	if strings.TrimSpace(o.Name) == "" {
		return Result{}, errors.New("an upgrade needs a release")
	}
	chart := strings.TrimSpace(o.Chart)
	if chart == "" {
		return Result{}, errors.New("an upgrade needs a chart: a path to a chart directory, or a repository reference")
	}
	dir, err := os.MkdirTemp("", "kubelens-values-")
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
	args := []string{"upgrade", o.Name, chart, "-n", o.Namespace, "-f", path, "-o", "json"}
	if version := strings.TrimSpace(o.Version); version != "" {
		args = append(args, "--version", version)
	}
	if o.DryRun {
		// A server dry run renders the chart and lets the cluster validate the
		// objects without writing them, so what the window shows before the
		// write is what the write would do.
		args = append(args, "--dry-run=server")
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	out, err := c.runCommand(ctx, timeout, append(args, c.contextFlags()...)...)
	if err != nil {
		return Result{}, err
	}
	if !o.DryRun {
		// A real upgrade prints the table helm shows a person; the window says
		// what it did itself, so the answer only needs to have happened.
		return Result{Description: strings.TrimSpace(out)}, nil
	}
	if strings.TrimSpace(out) == "" {
		return Result{}, errors.New("helm's dry run said nothing")
	}
	var answer upgradedRelease
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		return Result{}, fmt.Errorf("helm's dry run answered something that is not a release: %w", err)
	}
	return Result{
		Description: answer.Info.Description,
		Status:      answer.Info.Status,
		Version:     answer.Version,
		Manifest:    answer.Manifest,
	}, nil
}

// Rollback puts a release back to one of its revisions.
func (c *Client) Rollback(ctx context.Context, namespace, name string, revision int) (string, error) {
	args := append([]string{"rollback", name, strconv.Itoa(revision), "-n", namespace}, c.contextFlags()...)
	out, err := c.runCommand(ctx, 2*time.Minute, args...)
	if err != nil {
		return out, err
	}
	return strings.TrimSpace(out), nil
}

// Uninstall removes a release and the objects it created.
func (c *Client) Uninstall(ctx context.Context, namespace, name string) (string, error) {
	args := append([]string{"uninstall", name, "-n", namespace}, c.contextFlags()...)
	out, err := c.runCommand(ctx, 2*time.Minute, args...)
	if err != nil {
		return out, err
	}
	return strings.TrimSpace(out), nil
}

// contextFlags names the cluster every command runs against.
func (c *Client) contextFlags() []string {
	if c.context == "" {
		return nil
	}
	return []string{"--kube-context", c.context}
}

// runCommand runs helm, bounded by timeout, and returns what it wrote to stdout.
// A failure keeps helm's stderr, which is the answer to show a person.
func (c *Client) runCommand(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	if c.run != nil {
		out, stderr, err := c.run(ctx, args...)
		if err != nil {
			return out, &Error{Args: args, Stderr: stderr, Err: err}
		}
		return out, nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := command(c.bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return stdout.String(), &Error{Args: args, Timeout: timeout, Err: err}
		}
		return stdout.String(), &Error{Args: args, Stderr: stderr.String(), Err: err}
	}
	return stdout.String(), nil
}

// command builds the command for bin. A .cmd or .bat wrapper cannot be started
// directly on Windows, so cmd.exe runs it, with the wrapper as its own argument
// so a path with spaces arrives whole; a wrapper is how a person points the
// window at a helm of their own. Elsewhere, and for an executable, the binary is
// started as it is.
func command(bin string, args ...string) *exec.Cmd {
	cmd := exec.Command(bin, args...)
	if runtime.GOOS == "windows" {
		switch strings.ToLower(filepath.Ext(bin)) {
		case ".cmd", ".bat":
			cmd = exec.Command("cmd.exe", append([]string{"/c", bin}, args...)...)
		}
	}
	cmd.Env = os.Environ()
	return cmd
}

// The wire shapes of helm's JSON, which name fields differently from Go.

type listedRelease struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Revision   string `json:"revision"`
	Updated    string `json:"updated"`
	Status     string `json:"status"`
	Chart      string `json:"chart"`
	AppVersion string `json:"app_version"`
}

type historyRevision struct {
	Revision    int    `json:"revision"`
	Updated     string `json:"updated"`
	Status      string `json:"status"`
	Chart       string `json:"chart"`
	AppVersion  string `json:"app_version"`
	Description string `json:"description"`
}

type upgradedRelease struct {
	Info struct {
		Description string `json:"description"`
		Status      string `json:"status"`
	} `json:"info"`
	Version  int    `json:"version"`
	Manifest string `json:"manifest"`
}

// listTime reads the time `helm list` prints, which is Go's default time layout
// without the zone name it ends with.
func listTime(text string) time.Time {
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
		time.RFC3339Nano,
	} {
		if at, err := time.Parse(layout, text); err == nil {
			return at
		}
	}
	return time.Time{}
}

// stampTime reads the time a history entry carries, which helm writes in
// RFC 3339.
func stampTime(text string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if at, err := time.Parse(layout, text); err == nil {
			return at
		}
	}
	return time.Time{}
}

// fileExists reports whether path is a file.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
