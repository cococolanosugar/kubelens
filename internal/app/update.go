package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
)

// The update page of the settings, and the work behind it (docs/UI.md §4.17).
// The window never talks to mygo: the shell hands it an Updater, which is the
// only part of the app that knows an update exists. A build without updates
// (a development build, or one installed by a package manager) says so rather
// than offering a button that cannot work.

// PendingUpdate is a newer version the updater found. The window keeps it until
// the person asks for it to be installed; the updater behind it is the shell's.
type PendingUpdate interface {
	Version() string
	Notes() string
	Date() time.Time
	Install(ctx context.Context, progress func(downloaded, total int64)) error
}

// Updater is what the shell can do about new versions of the app.
type Updater interface {
	// Enabled reports whether this copy can replace itself: it was built with
	// an update feed, and whoever installed it left the folder writable.
	Enabled() bool
	// CurrentVersion is the version this copy runs.
	CurrentVersion() string
	// Check asks the feed for a version newer than this one, and answers nil
	// when there is none.
	Check(ctx context.Context) (PendingUpdate, error)
	// Relaunch starts the app again, which is how an installed update runs.
	Relaunch()
}

// The phases the update section shows.
const (
	updateIdle      = ""
	updateChecking  = "checking"
	updateReady     = "ready"     // a newer version is known
	updateFetching  = "fetching"  // downloading and installing it
	updateInstalled = "installed" // it is in place; the next launch runs it
)

// updateCheckResult is what asking the feed brought, from the background.
type updateCheckResult struct {
	gen     int
	pending PendingUpdate
	err     error
	quiet   bool // the check at launch says nothing when there is nothing to say
}

// updateTick is how far the download got.
type updateTick struct {
	gen        int
	downloaded int64
	total      int64
}

// updateInstallResult is the end of installing an update.
type updateInstallResult struct {
	gen   int
	err   error
	notes string
}

// SetUpdater hands the window the shell's updater, and takes the version this
// build is from it: the About and the crash reports say what the binary is.
func (s *State) SetUpdater(u Updater) {
	s.updater = u
	if u == nil {
		return
	}
	if v := u.CurrentVersion(); v != "" {
		s.version = v
	}
}

// buildVersion is the version the window says it runs: what the shell handed it,
// or the constant of a build that had no shell to ask (a test).
func (s *State) buildVersion() string {
	if s.version != "" {
		return s.version
	}
	return BuildVersion
}

// updaterEnabled reports whether this copy can update itself.
func (s *State) updaterEnabled() bool { return s.updater != nil && s.updater.Enabled() }

// checkForUpdates asks the feed for a newer version in the background. quiet is
// the check at launch: a failure of that one is written to the log and the
// status line stays out of it, because a window that has just opened owes the
// person the cluster, not a feed it cannot reach.
func (s *State) checkForUpdates(quiet bool) {
	if s.updateBusy() {
		if !quiet {
			s.status = "an update check is already running"
		}
		return
	}
	if !s.updaterEnabled() {
		if !quiet {
			s.updatePhase = updateIdle
			s.updateErr = "this copy cannot update itself: a development build, or one installed by a package manager"
		}
		return
	}
	s.updatePhase, s.updateErr, s.updatePct = updateChecking, "", 0
	ctx, gen := s.ctx, s.gen
	go func() {
		result := updateCheckResult{gen: gen, quiet: quiet}
		pending, err := s.updater.Check(ctx)
		result.pending, result.err = pending, err
		select {
		case s.updateChecks <- result:
		default:
		}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// StartUpdateCheck is the check of a window that has just come up.
func (s *State) StartUpdateCheck() { s.checkForUpdates(true) }

// CheckForUpdatesNow is what the page's button runs.
func (s *State) CheckForUpdatesNow() { s.checkForUpdates(false) }

// installUpdate downloads the version the last check found and puts it in place.
// progress comes from the background; the dialog stays responsive and the status
// line says how far it got.
func (s *State) installUpdate() {
	if s.updatePending == nil || s.updater == nil {
		return
	}
	if s.updateBusy() {
		return
	}
	s.updatePhase, s.updateErr, s.updatePct = updateFetching, "", 0
	pending, ctx, gen := s.updatePending, s.ctx, s.gen
	notes := pending.Notes()
	go func() {
		var lastTick time.Time
		err := pending.Install(ctx, func(downloaded, total int64) {
			// A delta makes the download small and the progress jumpy: what
			// matters is that a frame does not come per read.
			if time.Since(lastTick) < 50*time.Millisecond {
				return
			}
			lastTick = time.Now()
			select {
			case s.updateTicks <- updateTick{gen: gen, downloaded: downloaded, total: total}:
			default:
			}
			if wake := s.wake; wake != nil {
				wake()
			}
		})
		select {
		case s.updateInstalls <- updateInstallResult{gen: gen, err: err, notes: notes}:
		default:
		}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// restartForUpdate starts the app again on the version just installed. Settings
// are written first: the restart ends this process.
func (s *State) restartForUpdate() {
	if s.updater == nil {
		return
	}
	s.persist()
	s.updater.Relaunch()
}

// updateBusy reports whether a check or an install is running.
func (s *State) updateBusy() bool {
	return s.updatePhase == updateChecking || s.updatePhase == updateFetching
}

// flushUpdates takes what the background found out about updates: once per
// frame, as the other answers of a background are.
func (s *State) flushUpdates() {
	for drained := false; !drained; {
		select {
		case r := <-s.updateChecks:
			s.applyUpdateCheck(r)
		default:
			drained = true
		}
	}
	for drained := false; !drained; {
		select {
		case t := <-s.updateTicks:
			s.applyUpdateTick(t)
		default:
			drained = true
		}
	}
	for drained := false; !drained; {
		select {
		case r := <-s.updateInstalls:
			s.applyUpdateInstall(r)
		default:
			drained = true
		}
	}
}

// applyUpdateCheck takes what asking the feed brought.
func (s *State) applyUpdateCheck(r updateCheckResult) {
	if r.gen != s.gen {
		return
	}
	s.updatePhase = updateIdle
	s.updateCheckedAt = time.Now()
	if r.err != nil {
		s.updateErr = r.err.Error()
		crashlog.Errorf("checking for updates: %v", r.err)
		if !r.quiet {
			// A check at launch leaves the status line to the cluster: only a
			// person who asked is owed the reason a feed said nothing.
			s.status = "checking for updates: " + r.err.Error()
		}
		return
	}
	s.updateErr = ""
	if r.pending == nil {
		s.updatePending = nil
		s.updateVersion = ""
		s.status = "Kubelens " + s.buildVersion() + " is the newest version"
		return
	}
	s.updatePending = r.pending
	s.updateVersion = r.pending.Version()
	s.updateNotes = r.pending.Notes()
	s.updatePhase = updateReady
	s.status = "Kubelens " + s.updateVersion + " is available"
}

// applyUpdateTick takes how far the download got.
func (s *State) applyUpdateTick(t updateTick) {
	if t.gen != s.gen || s.updatePhase != updateFetching {
		return
	}
	if t.total > 0 {
		s.updatePct = float64(t.downloaded) / float64(t.total)
		if s.updatePct > 1 {
			s.updatePct = 1
		}
	}
}

// applyUpdateInstall takes the end of installing an update.
func (s *State) applyUpdateInstall(r updateInstallResult) {
	if r.gen != s.gen {
		return
	}
	if r.err != nil {
		s.updatePhase = updateReady
		s.updateErr = r.err.Error()
		crashlog.Errorf("installing the update: %v", r.err)
		return
	}
	s.updatePhase = updateInstalled
	s.updatePct = 1
	s.status = "Kubelens " + s.updateVersion + " is installed: restart to run it"
}

// updatesSection is the UPDATES part of the settings page.
func (s *State) updatesSection(c *ui.Context) {
	t := c.Theme()
	s.pageSection(c, "UPDATES")
	ui.Text(c, "Kubelens can install a newer version itself, once what it downloads is signed with the key it was built with. "+
		"Nothing about the cluster is involved.").
		FontSize(11).TextColor(t.TextMuted).MaxWidth(480)
	s.pageField(c, "This version", s.buildVersion())

	if !s.updaterEnabled() {
		ui.Text(c, "This copy cannot update itself: it is a development build, or a package manager installed it. "+
			"Install the newer installer by hand.").
			FontSize(11).TextColor(t.TextMuted).MaxWidth(480)
		return
	}

	busy := s.updateBusy()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		check := ui.Button(c, "Check for updates…")
		if busy {
			check.Disabled(true)
		}
		if check.Clicked() {
			s.CheckForUpdatesNow()
		}
		switch s.updatePhase {
		case updateChecking:
			ui.Text(c, "asking the update feed…").FontSize(11).TextColor(t.TextMuted)
		case updateReady:
			if ui.PrimaryButton(c, "Download and install "+s.updateVersion).Clicked() {
				s.installUpdate()
			}
		case updateFetching:
			ui.Text(c, fmt.Sprintf("downloading… %d%%", int(s.updatePct*100))).FontSize(11).TextColor(t.TextMuted)
		case updateInstalled:
			if ui.PrimaryButton(c, "Restart to run "+s.updateVersion).Clicked() {
				s.restartForUpdate()
			}
		}
	})
	if s.updatePhase == updateFetching {
		ui.Progress(c, s.updatePct).Width(460)
	}
	if s.updateErr != "" {
		ui.Text(c, s.updateErr).FontSize(11).TextColor(t.Danger).MaxWidth(480)
	}
	if !s.updateCheckedAt.IsZero() && s.updatePhase == updateIdle {
		s.pageField(c, "Last check", s.updateCheckedAt.Format("2006-01-02 15:04"))
	}
	if s.updatePhase == updateReady && strings.TrimSpace(s.updateNotes) != "" {
		ui.Text(c, "Release notes").FontSize(12).Bold()
		ui.Scroll(c).MaxHeight(160).Children(func() {
			ui.Text(c, s.updateNotes).FontSize(11).MaxWidth(460)
		})
	}
}
