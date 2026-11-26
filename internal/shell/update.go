package shell

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/xushc/kubelens/internal/app"
)

// Updates are the desktop's business: mygo signed the update this build was
// made with, and only this package is allowed to say so (docs/UI.md §4.17).
//
// KUBELENS_UPDATE_URL points one run at another feed — a local server serving
// what `mygo build` wrote, or an internal one — and the signature is still the
// one this build was made with: a source cannot talk it out of that. That is how
// the update path is tested end to end, and how a team without a public feed
// runs its own.
const updateURLEnv = "KUBELENS_UPDATE_URL"

// WireUpdates hands the window the updater, and points this run at another feed
// when the environment names one.
func WireUpdates(state *app.State) {
	if url := strings.TrimSpace(os.Getenv(updateURLEnv)); url != "" {
		mygo.Updater.SetSource(httpSource{base: strings.TrimSuffix(url, "/")})
	}
	state.SetUpdater(appUpdater{})
}

// appUpdater is the updater the window sees.
type appUpdater struct{}

func (appUpdater) Enabled() bool { return mygo.Updater.Enabled() }

func (appUpdater) CurrentVersion() string { return mygo.App.Version() }

func (appUpdater) Check(ctx context.Context) (app.PendingUpdate, error) {
	update, err := mygo.Updater.Check(ctx)
	if err != nil {
		return nil, err
	}
	if update == nil {
		return nil, nil
	}
	return pendingUpdate{update: update}, nil
}

func (appUpdater) Relaunch() { mygo.App.Relaunch() }

// pendingUpdate is a newer version, as the window holds it until the person
// asks for it.
type pendingUpdate struct {
	update *mygo.Update
}

func (p pendingUpdate) Version() string { return p.update.Version }
func (p pendingUpdate) Notes() string   { return p.update.Notes }
func (p pendingUpdate) Date() time.Time { return p.update.Date }

func (p pendingUpdate) Install(ctx context.Context, progress func(downloaded, total int64)) error {
	return p.update.Install(ctx, progress)
}

// httpSource serves the update files a plain HTTP server has: the manifest of
// this platform and, through the URLs it names, the archive and the deltas.
//
// It is what KUBELENS_UPDATE_URL builds: a directory where `mygo build` wrote
// update-<target>.json and the archive it names can be served by anything that
// speaks HTTP, and the app checks it exactly as it checks its own feed.
type httpSource struct {
	base string
}

func (s httpSource) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	url := s.base + "/" + manifestName()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	body, err := getBody(ctx, url)
	if err != nil {
		cancel()
		return nil, err
	}
	return closerWithCancel{ReadCloser: body, cancel: cancel}, nil
}

func (s httpSource) Open(ctx context.Context, link string) (io.ReadCloser, error) {
	// A manifest names its files by the feed it was built for. This source
	// serves the same files, so a URL of another host is taken apart to its
	// file name: a build made for the public feed can be served by a local
	// directory, which is how the update path is tested.
	if parsed, err := url.Parse(link); err == nil && parsed.IsAbs() {
		if base, err := url.Parse(s.base); err != nil || !strings.EqualFold(parsed.Host, base.Host) {
			link = s.base + "/" + path.Base(parsed.Path)
		}
	} else {
		link = s.base + "/" + strings.TrimPrefix(link, "/")
	}
	return getBody(ctx, link)
}

// manifestName is the manifest of a platform, as `mygo build` writes it:
// update-windows-amd64.json on the Windows build.
func manifestName() string {
	return "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
}

// getBody is one GET, with the cluster's machinery left out: this talks to a
// file server, not to an API server.
func getBody(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

// closerWithCancel closes the body and the context that asked for it.
type closerWithCancel struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c closerWithCancel) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

// selfTestUpdate runs the update path the way a person's click on "Download and
// install" runs it, and writes what it found and installed: an installed copy
// is the only thing that can be asked whether it really replaces itself.
func selfTestUpdate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if url := strings.TrimSpace(os.Getenv(updateURLEnv)); url != "" {
		mygo.Updater.SetSource(httpSource{base: strings.TrimSuffix(url, "/")})
	}
	if !mygo.Updater.Enabled() {
		return fmt.Errorf("this copy cannot update itself: the build has no update feed, or its folder is not writable")
	}
	running := mygo.App.Version()
	fmt.Printf("running %s\n", running)
	update, err := mygo.Updater.Check(ctx)
	if err != nil {
		return fmt.Errorf("checking for updates: %w", err)
	}
	if update == nil {
		return fmt.Errorf("no update: %s is the newest version the feed has", running)
	}
	fmt.Printf("found %s\n", update.Version)
	if err := update.Install(ctx, func(downloaded, total int64) {
		if total > 0 && downloaded == total {
			fmt.Printf("downloaded %d bytes\n", downloaded)
		}
	}); err != nil {
		return fmt.Errorf("installing %s: %w", update.Version, err)
	}
	fmt.Printf("installed %s\n", update.Version)
	return nil
}

// selfTestVersion writes the version this binary runs, which is how a test tells
// the copy it installed from the one an update replaced it with.
func selfTestVersion() error {
	fmt.Printf("version %s\n", mygo.App.Version())
	return nil
}
