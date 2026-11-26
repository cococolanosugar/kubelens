package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeUpdate is a newer version a test's updater found: installing it runs the
// progress it is told to and records that it happened.
type fakeUpdate struct {
	version  string
	notes    string
	date     time.Time
	install  error
	progress [][2]int64
	// installed counts the calls to Install, so a test can tell one install
	// from none.
	installed int
}

func (f *fakeUpdate) Version() string { return f.version }
func (f *fakeUpdate) Notes() string   { return f.notes }
func (f *fakeUpdate) Date() time.Time { return f.date }

func (f *fakeUpdate) Install(_ context.Context, progress func(downloaded, total int64)) error {
	f.installed++
	if progress != nil {
		for _, step := range f.progress {
			progress(step[0], step[1])
		}
	}
	return f.install
}

// fakeUpdater is the shell's updater, with answers a test chooses.
type fakeUpdater struct {
	enabled    bool
	current    string
	pending    *fakeUpdate
	checkErr   error
	relaunches int
}

func (f *fakeUpdater) Enabled() bool          { return f.enabled }
func (f *fakeUpdater) CurrentVersion() string { return f.current }
func (f *fakeUpdater) Check(context.Context) (PendingUpdate, error) {
	if f.checkErr != nil {
		return nil, f.checkErr
	}
	if f.pending == nil {
		return nil, nil
	}
	return f.pending, nil
}
func (f *fakeUpdater) Relaunch() { f.relaunches++ }

// waitUpdate waits for the background to answer, and takes the answer the way a
// frame does.
func waitUpdate(t *testing.T, s *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flushUpdates()
		if done() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("the update work did not answer in time")
}

// updateState is a window with the updater of its test.
func updateState(t *testing.T, u Updater) *State {
	t.Helper()
	s := settingsState(t)
	s.SetUpdater(u)
	return s
}

// A check that finds a newer version offers it, and says which one.
func TestACheckThatFindsANewerVersionOffersIt(t *testing.T) {
	up := &fakeUpdater{
		enabled: true,
		current: "1.8.0",
		pending: &fakeUpdate{version: "1.9.0", notes: "## 1.9.0\n\nUpdates, signed.", date: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)},
	}
	s := updateState(t, up)
	if got := s.buildVersion(); got != "1.8.0" {
		t.Fatalf("the window runs %q, want the updater's 1.8.0", got)
	}
	s.CheckForUpdatesNow()
	if s.updatePhase != updateChecking {
		t.Fatalf("the phase after asking is %q, want checking", s.updatePhase)
	}
	waitUpdate(t, s, func() bool { return s.updatePhase != updateChecking })
	if s.updatePhase != updateReady {
		t.Fatalf("the phase is %q, want ready", s.updatePhase)
	}
	if s.updateVersion != "1.9.0" || s.updatePending == nil {
		t.Fatalf("the offer is %q with pending %v, want 1.9.0", s.updateVersion, s.updatePending)
	}
	if !strings.Contains(s.updateNotes, "signed") {
		t.Errorf("the notes are %q, want the release notes", s.updateNotes)
	}
	if !strings.Contains(s.status, "1.9.0") {
		t.Errorf("the status is %q, want it to name the version", s.status)
	}
}

// The newest version needs no offer: the status says so and nothing is pending.
func TestACheckThatFindsNothingSaysItIsTheNewest(t *testing.T) {
	s := updateState(t, &fakeUpdater{enabled: true, current: "1.9.0"})
	s.CheckForUpdatesNow()
	waitUpdate(t, s, func() bool { return s.updatePhase != updateChecking })
	if s.updatePending != nil {
		t.Errorf("nothing is pending, but %v is", s.updatePending)
	}
	if !strings.Contains(s.status, "newest") {
		t.Errorf("the status is %q, want it to say the newest", s.status)
	}
}

// Installing runs the progress the updater reports, and ends asking for a
// restart rather than claiming the running window is new.
func TestInstallingTakesTheProgressAndAsksForARestart(t *testing.T) {
	pending := &fakeUpdate{version: "1.9.0", progress: [][2]int64{{25, 100}, {75, 100}, {100, 100}}}
	s := updateState(t, &fakeUpdater{enabled: true, current: "1.8.0", pending: pending})
	s.CheckForUpdatesNow()
	waitUpdate(t, s, func() bool { return s.updatePhase == updateReady })
	s.installUpdate()
	if s.updatePhase != updateFetching {
		t.Fatalf("the phase after asking to install is %q, want fetching", s.updatePhase)
	}
	waitUpdate(t, s, func() bool { return s.updatePhase != updateFetching })
	if s.updatePhase != updateInstalled {
		t.Fatalf("the phase is %q, want installed", s.updatePhase)
	}
	if s.updatePct != 1 {
		t.Errorf("the progress is %v, want 1", s.updatePct)
	}
	if !strings.Contains(s.status, "restart") {
		t.Errorf("the status is %q, want it to ask for a restart", s.status)
	}
	if pending.installed != 1 {
		t.Errorf("Install ran %d times, want one", pending.installed)
	}
}

// An install the shell refuses keeps the offer, and says what the shell said.
func TestAnInstallThatFailsKeepsTheOfferAndSaysWhy(t *testing.T) {
	pending := &fakeUpdate{version: "1.9.0", install: errors.New("the signature is not the one this build was made with")}
	s := updateState(t, &fakeUpdater{enabled: true, current: "1.8.0", pending: pending})
	s.CheckForUpdatesNow()
	waitUpdate(t, s, func() bool { return s.updatePhase == updateReady })
	s.installUpdate()
	waitUpdate(t, s, func() bool { return s.updatePhase != updateFetching })
	if s.updatePhase != updateReady {
		t.Fatalf("the phase is %q, want ready: the offer stays", s.updatePhase)
	}
	if !strings.Contains(s.updateErr, "signature") {
		t.Errorf("the error is %q, want the updater's words", s.updateErr)
	}
}

// A build that cannot replace itself says so instead of offering a button that
// would fail.
func TestABuildThatCannotUpdateSaysSo(t *testing.T) {
	s := updateState(t, &fakeUpdater{enabled: false, current: "1.8.0"})
	s.CheckForUpdatesNow()
	if s.updatePhase != updateIdle {
		t.Errorf("the phase is %q, want idle", s.updatePhase)
	}
	if !strings.Contains(s.updateErr, "cannot update itself") {
		t.Errorf("the error is %q, want it to explain the copy cannot update", s.updateErr)
	}
}

// A check at launch keeps its failures to itself: the status line belongs to the
// cluster until a person asks.
func TestTheCheckAtLaunchLeavesTheStatusToTheCluster(t *testing.T) {
	s := updateState(t, &fakeUpdater{enabled: true, current: "1.8.0", checkErr: errors.New("no such host")})
	s.status = "live · prod · Pods"
	s.StartUpdateCheck()
	waitUpdate(t, s, func() bool { return s.updatePhase != updateChecking })
	if s.status != "live · prod · Pods" {
		t.Errorf("the status is %q, want the cluster's", s.status)
	}
	if !strings.Contains(s.updateErr, "no such host") {
		t.Errorf("the page's error is %q, want the reason", s.updateErr)
	}
}

// Installed needs an offer first: nothing is downloaded for a check that never
// found a version.
func TestInstallingNeedsAnOffer(t *testing.T) {
	s := updateState(t, &fakeUpdater{enabled: true, current: "1.8.0"})
	s.installUpdate()
	if s.updatePhase != updateIdle {
		t.Errorf("the phase is %q, want idle", s.updatePhase)
	}
}

// Restarting writes what the window keeps before the process ends, and asks the
// app for the restart that runs the installed version.
func TestRestartingWritesTheSettingsFirst(t *testing.T) {
	up := &fakeUpdater{enabled: true, current: "1.8.0"}
	s := updateState(t, up)
	kept := keepSettings(s)
	s.restartForUpdate()
	if len(*kept) == 0 {
		t.Error("the settings were not written before the restart")
	}
	if up.relaunches != 1 {
		t.Errorf("the app was asked to relaunch %d times, want one", up.relaunches)
	}
}
