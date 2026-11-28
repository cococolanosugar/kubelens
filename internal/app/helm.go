package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// kindHelm is the sidebar's name for the Helm releases of the cluster. It is a
// kind of the catalog like the others, so a release gets a tab, a table and a
// detail panel; it reaches its rows through helm rather than through a watch,
// which is the one way it differs.
const kindHelm = "Releases"

// helmFreshness is how long the releases a tab read are current: helm has no
// watch, so a tab that comes forward asks again unless it asked a moment ago.
const helmFreshness = 10 * time.Second

// helmReading is what the values tab says while the background reads them.
const helmReading = "# Reading the values of this release…\n"

// helmNoValues is what the values tab says of a release that was given none: it
// runs with the chart's defaults, which is worth saying rather than showing an
// empty page.
const helmNoValues = "# This release was given no values: it runs with the chart's own defaults.\n"

// HelmSource is the helm the window asks: a release's values, its history, the
// changes an upgrade, a rollback and an uninstall make, and the chart
// repositories a new release comes from. A test hands the window one that
// answers from a script.
type HelmSource interface {
	List(ctx context.Context, namespace string) ([]helm.Release, error)
	Values(ctx context.Context, namespace, name string, all bool) (string, error)
	History(ctx context.Context, namespace, name string) ([]helm.Revision, error)
	Upgrade(ctx context.Context, o helm.UpgradeOptions) (helm.Result, error)
	Rollback(ctx context.Context, namespace, name string, revision int) (string, error)
	Uninstall(ctx context.Context, namespace, name string) (string, error)
	Repos(ctx context.Context) ([]helm.Repo, error)
	AddRepo(ctx context.Context, name, url string) (string, error)
	RemoveRepo(ctx context.Context, name string) (string, error)
	UpdateRepos(ctx context.Context) (string, error)
	Search(ctx context.Context, ref string, everyVersion bool) ([]helm.ChartEntry, error)
	Install(ctx context.Context, o helm.InstallOptions) (helm.Result, error)
}

// HelmInspectSource provides optional manifest/notes/chart-preview capabilities.
type HelmInspectSource interface {
	Manifest(ctx context.Context, namespace, name string) (string, error)
	Notes(ctx context.Context, namespace, name string) (string, error)
	ShowValues(ctx context.Context, ref, version string) (string, error)
	ShowReadme(ctx context.Context, ref, version string) (string, error)
}

// The command line client answers the interface above.
var _ HelmSource = (*helm.Client)(nil)

// helmKind is the catalog entry of the Helm releases.
func helmKind() kube.Kind {
	return kube.Kind{Name: kindHelm, KindName: "Helm release", Group: "Helm"}
}

// connectHelm builds the helm of the context the window opened. A helm that is
// not there costs the window its Helm tab, not its connection: the tab says
// where to get one.
func (s *State) connectHelm(contextName string) {
	s.helm, s.helmErr = nil, ""
	s.helmReady, s.helmListErr = false, ""
	s.helmReleases, s.helmListedFor, s.helmAt = nil, "", time.Time{}
	s.helmValues = map[string]string{}
	s.helmManifests = map[string]string{}
	s.helmNotes = map[string]string{}
	if s.helmManifestEd.Buffer != nil {
		s.helmManifestEd.Buffer.Reset("")
	}
	bin, err := helm.Find(s.helmPath)
	if err != nil {
		s.helmErr = err.Error()
		return
	}
	s.helm = helm.New(bin, contextName)
}

// helmBin is where the window's helm is, for the settings page; empty when it
// was not found at all.
func (s *State) helmBin() string {
	if client, ok := s.helm.(*helm.Client); ok {
		return client.Bin()
	}
	return ""
}

// helmListNamespace is the namespace the table asks helm for: the one its filter
// chose, empty for every namespace.
func (s *State) helmListNamespace() string { return watchedNamespace(s.nsValue) }

// loadHelm reads the releases of the namespace the tab shows. It runs in the
// background, and a tab that comes forward asks again unless its rows are a
// moment old.
func (s *State) loadHelm(force bool) {
	if s.helm == nil || s.helmLoading {
		return
	}
	namespace := s.helmListNamespace()
	if !force && s.helmReady && s.helmListedFor == namespace && time.Since(s.helmAt) < helmFreshness {
		return
	}
	s.helmLoading = true
	source, gen, ctx := s.helm, s.gen, s.ctx
	go func() {
		releases, err := source.List(ctx, namespace)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmListed, id: namespace, releases: releases, err: err}
		s.wakeUp()
	}()
}

// askValues reads what a release was given, in the background: the panel shows
// the values, and the upgrade page starts from them.
func (s *State) askValues(release helm.Release) {
	source := s.helm
	if source == nil {
		return
	}
	gen, ctx := s.gen, s.ctx
	go func() {
		values, err := source.Values(ctx, release.Namespace, release.Name, false)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmValued, id: release.ID(), values: values, err: err}
		s.wakeUp()
	}()
	if inspect, ok := source.(HelmInspectSource); ok {
		go func() {
			manifest, err := inspect.Manifest(ctx, release.Namespace, release.Name)
			s.helmAnswers <- helmAnswer{gen: gen, kind: helmManifestRead, id: release.ID(), values: manifest, err: err}
			s.wakeUp()
		}()
		go func() {
			notes, err := inspect.Notes(ctx, release.Namespace, release.Name)
			s.helmAnswers <- helmAnswer{gen: gen, kind: helmNotesRead, id: release.ID(), values: notes, err: err}
			s.wakeUp()
		}()
	}
}

// helmAnswer is what the background brought: a list of releases, the values of
// one, its history, the repositories helm knows, the charts of one, or what a
// change did.
type helmAnswer struct {
	gen       int
	kind      helmAnswerKind
	id        string
	note      string
	said      string
	releases  []helm.Release
	revisions []helm.Revision
	values    string
	repos     []helm.Repo
	charts    []helm.ChartEntry
	result    helm.Result
	err       error
}

// helmAnswerKind says which question an answer belongs to.
type helmAnswerKind int

const (
	helmListed helmAnswerKind = iota
	helmValued
	helmHistoryRead
	helmChecked
	helmUpgraded
	helmRolledBack
	helmUninstalled
	helmReposRead
	helmRepoAdded
	helmRepoRemoved
	helmRepoUpdated
	helmInstallChartsRead
	helmInstallVersionsRead
	helmUpgradeVersionsRead
	helmInstallChecked
	helmInstalled
	helmManifestRead
	helmNotesRead
	helmChartValuesRead
	helmChartReadmeRead
)

// applyHelmAnswer takes what the background brought for the helm of this window.
func (s *State) applyHelmAnswer(a helmAnswer) {
	if a.gen != s.gen {
		return
	}
	switch a.kind {
	case helmListed:
		s.helmLoading = false
		s.helmListedFor, s.helmAt = a.id, time.Now()
		if a.err != nil {
			s.helmListErr = a.err.Error()
			s.logError("listing helm releases", a.err)
			return
		}
		s.helmListErr = ""
		s.helmReady = true
		s.helmReleases = a.releases
		s.forgetHelmValues(a.releases)
		s.rowsDirty = true
		// The filter changed while this list was in flight: what came back is
		// another namespace's releases, so the tab asks again.
		if s.kind == kindHelm && s.helmListedFor != s.helmListNamespace() {
			s.loadHelm(false)
		}

	case helmValued:
		if a.err != nil {
			s.helmValues[a.id] = "Could not read the values: " + a.err.Error() + "\n"
			s.logError("reading the values of "+a.id, a.err)
		} else {
			s.helmValues[a.id] = a.values
		}
		text := s.helmValues[a.id]
		if strings.TrimSpace(text) == "" {
			text = helmNoValues
		}
		if s.detailOpen && s.detail != nil && s.detail.Namespace+"/"+s.detail.Name == a.id {
			s.detail.YAML = text
			s.yaml.Buffer.Reset(text)
		}
		// The upgrade page that asked for them starts from them, unless a
		// person has already typed over the page.
		if s.upgradeOpen && s.upgradeTarget.ID() == a.id && !s.upgradeValues.Buffer.Modified() {
			s.upgradeValues.Buffer.Reset(a.values)
		}

	case helmHistoryRead:
		if a.id != s.historyTarget.ID() {
			return
		}
		s.historyLoading = false
		if a.err != nil {
			s.historyErr = a.err.Error()
			s.logError("reading the history of "+a.id, a.err)
			return
		}
		s.historyErr, s.historyRevs = "", a.revisions

	case helmChecked:
		s.upgradeChecking = false
		if a.id != s.upgradeTarget.ID() {
			return
		}
		if a.err != nil {
			s.upgradeErr, s.upgradePassed, s.upgradeText = a.err.Error(), false, ""
			s.logError("checking an upgrade of "+a.id, a.err)
			return
		}
		s.upgradeErr, s.upgradePassed = "", true
		s.upgradeChecked, s.upgradeResult = a.said, a.result

	case helmUpgraded:
		s.upgradeBusy = false
		if a.err != nil {
			s.upgradeErr = a.err.Error()
			s.logError("upgrading "+a.id, a.err)
			return
		}
		name := s.upgradeTarget.Name
		s.closeUpgrade()
		s.status = "upgraded " + name
		s.loadHelm(true)

	case helmRolledBack:
		s.historyBusy = false
		if a.err != nil {
			s.historyErr = a.err.Error()
			s.logError("rolling "+a.id+" back", a.err)
			return
		}
		s.closeHistory()
		s.status = a.note
		s.loadHelm(true)

	case helmUninstalled:
		if a.err != nil {
			s.actionErr = a.err.Error()
			s.logError("uninstalling "+a.id, a.err)
			return
		}
		s.closeDialog()
		s.status = a.note
		s.loadHelm(true)

	case helmReposRead:
		s.helmReposBusy = false
		if a.err != nil {
			s.helmReposErr = a.err.Error()
			s.logError("reading the chart repositories", a.err)
			return
		}
		s.helmReposErr, s.helmReposReady = "", true
		s.helmReposAt = time.Now()
		s.helmRepos = a.repos
		s.keepRepoChoices()

	case helmRepoAdded, helmRepoRemoved, helmRepoUpdated:
		s.applyRepoChanged(a)

	case helmInstallChartsRead, helmInstallVersionsRead, helmUpgradeVersionsRead:
		s.applyCharts(a)

	case helmInstallChecked:
		s.installChecking = false
		if a.err != nil {
			s.installErr, s.installChecked = a.err.Error(), ""
			s.logError("checking an install", a.err)
			return
		}
		s.installErr, s.installChecked, s.installResult = "", a.said, a.result

	case helmInstalled:
		s.applyInstalled(a)

	case helmManifestRead:
		if s.helmManifests == nil {
			s.helmManifests = map[string]string{}
		}
		text := a.values
		if a.err != nil {
			text = "# Could not read manifest: " + a.err.Error() + "\n"
		}
		s.helmManifests[a.id] = text
		if s.detailOpen && s.detail != nil && s.detail.Kind == "Helm release" && s.detail.Namespace+"/"+s.detail.Name == a.id {
			if a.err == nil {
				s.detail.Links = helmManifestLinks(text)
			}
			if s.helmManifestEd.Buffer != nil {
				s.helmManifestEd.Buffer.Reset(text)
			}
		}

	case helmNotesRead:
		if s.helmNotes == nil {
			s.helmNotes = map[string]string{}
		}
		if a.err == nil {
			s.helmNotes[a.id] = a.values
			if s.detailOpen && s.detail != nil && s.detail.Kind == "Helm release" && s.detail.Namespace+"/"+s.detail.Name == a.id {
				s.detail.ReleaseNotes = a.values
			}
		}

	case helmChartValuesRead:
		s.installPreviewing = false
		if a.err != nil {
			s.installErr = a.err.Error()
			return
		}
		if s.installOpen && s.installValues.Buffer != nil {
			s.installValues.Buffer.Reset(a.values)
			s.status = "loaded default chart values"
		}

	case helmChartReadmeRead:
		s.installPreviewing = false
		if a.err != nil {
			s.installErr = a.err.Error()
			return
		}
		if s.installOpen {
			s.installReadme = a.values
		}
	}
}

func helmManifestLinks(manifest string) []model.Link {
	resources := helm.ParseManifestResources(manifest)
	links := make([]model.Link, 0, len(resources))
	for _, r := range resources {
		links = append(links, model.Link{
			Label:     r.Kind,
			Kind:      r.Kind,
			Namespace: r.Namespace,
			Name:      r.Name,
		})
	}
	return links
}

// flushHelm takes the answers of the helm questions the window asked.
func (s *State) flushHelm() {
	for drained := false; !drained; {
		select {
		case a := <-s.helmAnswers:
			s.applyHelmAnswer(a)
		default:
			drained = true
		}
	}
}

// forgetHelmValues drops the values of releases the cluster no longer has.
func (s *State) forgetHelmValues(releases []helm.Release) {
	if len(s.helmValues) == 0 {
		return
	}
	kept := make(map[string]bool, len(releases))
	for _, release := range releases {
		kept[release.ID()] = true
	}
	for id := range s.helmValues {
		if !kept[id] {
			delete(s.helmValues, id)
		}
	}
}

// helmRowsOf lists the rows a namespace filter keeps of the releases read.
func helmRowsOf(releases []helm.Release, nsValue string) []model.Row {
	rows := make([]model.Row, 0, len(releases))
	for _, release := range releases {
		if nsValue != allNamespaces && release.Namespace != nsValue {
			continue
		}
		rows = append(rows, helmRowOf(release))
	}
	return rows
}

// helmSchema is the cells of a release's row: its age, then what the release
// says of itself.
var helmSchema = model.NewSchema(model.KeyAge, model.KeyRevision, model.KeyChart, model.KeyAppVersion)

// helmRowOf is one release as its table shows it.
func helmRowOf(release helm.Release) model.Row {
	return model.NewRow(helmSchema, release.Namespace, release.Name, release.Status, release.Updated,
		helmAge(release.Updated),
		strconv.Itoa(release.Revision),
		release.Chart,
		release.AppVersion,
	)
}

// helmRowsChanged reports whether the rows of a Helm tab differ from the ones it
// shows: a release changes out of band, and no watch tells the tab.
func helmRowsChanged(old, next []model.Row) bool {
	if len(old) != len(next) {
		return true
	}
	for i := range old {
		if old[i].ID() != next[i].ID() || old[i].Status != next[i].Status ||
			old[i].Value(model.KeyRevision) != next[i].Value(model.KeyRevision) ||
			old[i].Value(model.KeyChart) != next[i].Value(model.KeyChart) ||
			old[i].Value(model.KeyAppVersion) != next[i].Value(model.KeyAppVersion) {
			return true
		}
	}
	return false
}

// helmAge is how long ago a release was changed, in the units a table has room
// for.
func helmAge(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	since := time.Since(at)
	if since < 0 {
		since = 0
	}
	switch {
	case since < time.Minute:
		return strconv.Itoa(int(since.Seconds())) + "s"
	case since < time.Hour:
		return strconv.Itoa(int(since.Minutes())) + "m"
	case since < 24*time.Hour:
		return strconv.Itoa(int(since.Hours())) + "h"
	case since < 365*24*time.Hour:
		return strconv.Itoa(int(since.Hours()/24)) + "d"
	default:
		return strconv.Itoa(int(since.Hours()/24/365)) + "y"
	}
}

// releaseOf finds the release a row shows.
func (s *State) releaseOf(row model.Row) (helm.Release, bool) {
	for _, release := range s.helmReleases {
		if release.Namespace == row.Namespace && release.Name == row.Name {
			return release, true
		}
	}
	return helm.Release{}, false
}

// openHelmDetail reads a release into the panel: what the row holds, and the
// values it was given, which the background reads.
func (s *State) openHelmDetail() {
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		return
	}
	row := s.shown[s.rowIdx]
	release, ok := s.releaseOf(row)
	if !ok {
		s.status = row.Name + " is gone from the cluster"
		return
	}
	values := s.helmValues[release.ID()]
	if strings.TrimSpace(values) == "" && !s.helmValuesKnown(release.ID()) {
		values = helmReading
		s.askValues(release)
	} else if strings.TrimSpace(values) == "" {
		values = helmNoValues
	}
	manifest := ""
	if s.helmManifests != nil {
		manifest = s.helmManifests[release.ID()]
	}
	notes := ""
	if s.helmNotes != nil {
		notes = s.helmNotes[release.ID()]
	}
	detail := model.Detail{
		Kind:         "Helm release",
		Namespace:    release.Namespace,
		Name:         release.Name,
		Status:       release.Status,
		Age:          helmAge(release.Updated),
		Created:      release.Updated,
		ReleaseNotes: notes,
		Links:        helmManifestLinks(manifest),
		Fields: []model.Label{
			{Name: "Chart", Value: release.Chart},
			{Name: "Revision", Value: strconv.Itoa(release.Revision)},
			{Name: "App version", Value: release.AppVersion},
			{Name: "Status", Value: release.Status},
			{Name: "Updated", Value: release.Updated.Format("2006-01-02 15:04:05")},
			{Name: "Namespace", Value: release.Namespace},
		},
		YAML: values,
	}
	s.detail, s.detailOpen = &detail, true
	s.detailTab = 0
	s.yaml.Buffer.Reset(values)
	if s.helmManifestEd.Buffer != nil {
		if manifest == "" {
			s.helmManifestEd.Buffer.Reset("# Reading rendered manifest…\n")
		} else {
			s.helmManifestEd.Buffer.Reset(manifest)
		}
	}
}

// helmValuesKnown reports whether the values of a release were read, even if
// they are empty: a release given none is not one still being read.
func (s *State) helmValuesKnown(id string) bool {
	_, ok := s.helmValues[id]
	return ok
}

// ── The upgrade page ─────────────────────────────────────────────────────

// openUpgrade opens the upgrade page on a release: the values it was given in
// the editor, and the chart to render them from.
func (s *State) openUpgrade(release helm.Release) {
	if s.helm == nil {
		s.status = "helm is not available"
		return
	}
	if s.modalOpen || s.editing || s.diffOpen || s.applyBusy {
		s.status = "finish the change this window shows first"
		return
	}
	s.upgradeTarget = release
	// helm does not record where a release's chart came from, so the page names
	// the chart itself, and a repository is one way to name it.
	s.upgradeChart = ""
	s.upgradeVersion = ""
	s.upgradeRepo = ""
	s.upgradeVersions, s.upgradePickErr = nil, ""
	s.upgradeSearching = false
	s.upgradeValues = editor.State{Label: "values.yaml"}
	s.upgradeValues.Buffer = editor.NewBuffer("")
	s.upgradeValues.Buffer.SetLanguage(editor.LanguageFor("values.yaml"))
	if values, ok := s.helmValues[release.ID()]; ok {
		s.upgradeValues.Buffer.Reset(values)
	} else {
		s.askValues(release)
	}
	s.upgradeText, s.upgradeErr, s.upgradeChecked, s.upgradeResult = "", "", "", helm.Result{}
	s.upgradePassed, s.upgradeChecking, s.upgradeBusy = false, false, false
	s.upgradeDiffOpen = false
	s.upgradeOpen = true
	s.loadRepos(false)
	// A helm whose one repository is already known needs no read to take it.
	s.takeOnlyRepo()
}

// closeUpgrade drops the page without upgrading.
func (s *State) closeUpgrade() {
	s.upgradeOpen, s.upgradeChecking, s.upgradeBusy = false, false, false
	s.upgradeText, s.upgradeErr, s.upgradeChecked = "", "", ""
	s.upgradeDiffOpen = false
	s.upgradeResult, s.upgradePassed = helm.Result{}, false
	s.upgradeTarget = helm.Release{}
	s.upgradeVersion, s.upgradeRepo = "", ""
	s.upgradeVersions, s.upgradePickErr = nil, ""
	s.upgradeSearching = false
}

// upgradeValuesNow is the values the editor holds.
func (s *State) upgradeValuesNow() string {
	if s.upgradeValues.Buffer == nil {
		return ""
	}
	return s.upgradeValues.Buffer.String()
}

// upgradeSignature is what the page holds: the chart it renders, the version of
// it, and the values. A check is about this and no other.
func (s *State) upgradeSignature() string {
	return strings.Join([]string{
		strings.TrimSpace(s.upgradeChart),
		strings.TrimSpace(s.upgradeVersion),
		s.upgradeValuesNow(),
	}, "\x00")
}

// upgradeReady reports whether the page may write: a check passed on the chart,
// the version and the values the page holds now. An upgrade the cluster has not
// rendered is an upgrade nobody read.
func (s *State) upgradeReady() bool {
	return s.helm != nil && s.upgradeOpen && s.upgradePassed &&
		!s.upgradeChecking && !s.upgradeBusy &&
		strings.TrimSpace(s.upgradeChart) != "" &&
		s.upgradeChecked != "" && s.upgradeChecked == s.upgradeSignature()
}

// checkUpgrade renders the upgrade in the background: a dry run against the
// cluster, which validates the objects without writing them.
func (s *State) checkUpgrade() {
	source := s.helm
	if source == nil {
		s.upgradeErr = "helm is not available"
		return
	}
	chart := strings.TrimSpace(s.upgradeChart)
	if chart == "" {
		s.upgradeErr = "name the chart to render: a path to a chart directory, or a repository reference"
		return
	}
	target, values := s.upgradeTarget, s.upgradeValuesNow()
	signature, version := s.upgradeSignature(), strings.TrimSpace(s.upgradeVersion)
	s.upgradeChecking, s.upgradePassed = true, false
	s.upgradeErr, s.upgradeText = "", ""
	gen, ctx := s.gen, s.ctx
	go func() {
		result, err := source.Upgrade(ctx, helm.UpgradeOptions{
			Name: target.Name, Namespace: target.Namespace, Chart: chart, Version: version, Values: values, DryRun: true,
		})
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmChecked, id: target.ID(), result: result, said: signature, err: err}
		s.wakeUp()
	}()
}

// runUpgrade writes the upgrade the page checked.
func (s *State) runUpgrade() {
	if !s.upgradeReady() {
		return
	}
	source := s.helm
	target, chart := s.upgradeTarget, strings.TrimSpace(s.upgradeChart)
	version, values := strings.TrimSpace(s.upgradeVersion), s.upgradeValuesNow()
	s.upgradeBusy, s.upgradeErr = true, ""
	gen, ctx := s.gen, s.ctx
	go func() {
		_, err := source.Upgrade(ctx, helm.UpgradeOptions{
			Name: target.Name, Namespace: target.Namespace, Chart: chart, Version: version, Values: values,
		})
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmUpgraded, id: target.ID(), err: err}
		s.wakeUp()
	}()
}

// ── The history page ─────────────────────────────────────────────────────

// openHistory opens a release's history. Opened to roll back, every revision
// offers to take the release back to it.
func (s *State) openHistory(release helm.Release, rollback bool) {
	source := s.helm
	if source == nil {
		s.status = "helm is not available"
		return
	}
	s.historyTarget = release
	s.historyRollback = rollback
	s.historyRevs, s.historyErr, s.historyConfirm = nil, "", 0
	s.historyLoading, s.historyBusy = true, false
	s.historyOpen = true
	gen, ctx := s.gen, s.ctx
	go func() {
		revisions, err := source.History(ctx, release.Namespace, release.Name)
		s.helmAnswers <- helmAnswer{gen: gen, kind: helmHistoryRead, id: release.ID(), revisions: revisions, err: err}
		s.wakeUp()
	}()
}

// closeHistory drops the page.
func (s *State) closeHistory() {
	s.historyOpen, s.historyLoading, s.historyBusy = false, false, false
	s.historyRevs, s.historyErr, s.historyConfirm = nil, "", 0
	s.historyTarget = helm.Release{}
}

// runRollback puts the release back to a revision.
func (s *State) runRollback(revision int) {
	source := s.helm
	if source == nil || !s.historyOpen || s.historyConfirm != revision {
		return
	}
	target := s.historyTarget
	s.historyBusy, s.historyErr = true, ""
	gen, ctx := s.gen, s.ctx
	go func() {
		_, err := source.Rollback(ctx, target.Namespace, target.Name, revision)
		s.helmAnswers <- helmAnswer{
			gen: gen, kind: helmRolledBack, id: target.ID(), err: err,
			note: "rolled " + target.Name + " back to revision " + strconv.Itoa(revision),
		}
		s.wakeUp()
	}()
}

// ── Uninstall ────────────────────────────────────────────────────────────

// askUninstall asks before uninstalling the release the panel shows, and wants
// its name typed, as deleting an object does.
func (s *State) askUninstall() {
	detail := s.detail
	if detail == nil {
		return
	}
	s.target = actionTarget{Kind: "Helm release", Namespace: detail.Namespace, Name: detail.Name}
	s.typed, s.actionErr = "", ""
	s.confirm, s.modalOpen = confirmHelmUninstall, true
}

// runUninstall removes the release once its name is typed.
func (s *State) runUninstall() {
	if s.typed != s.target.Name {
		s.actionErr = "type " + s.target.Name + " to confirm the uninstall"
		return
	}
	source := s.helm
	if source == nil {
		s.actionErr = "helm is not available"
		return
	}
	target := s.target
	s.actionErr = ""
	gen, ctx := s.gen, s.ctx
	go func() {
		_, err := source.Uninstall(ctx, target.Namespace, target.Name)
		s.helmAnswers <- helmAnswer{
			gen: gen, kind: helmUninstalled, id: target.Namespace + "/" + target.Name, err: err,
			note: "uninstalled " + target.Name,
		}
		s.wakeUp()
	}()
}

// ── The menu ─────────────────────────────────────────────────────────────

// helmMenu is a release's menu: what can be done with it, in the words helm uses.
func (s *State) helmMenu(m *ui.Menu, row int) {
	r := s.shown[row]
	release, found := s.releaseOf(r)
	off := !found || s.helm == nil || s.phase != phaseLive
	s.menuItem(m, "Upgrade…", off, 0, 0, func(c *ui.Context) { s.openUpgrade(release) })
	s.menuItem(m, "Rollback…", off, 0, 0, func(c *ui.Context) { s.openHistory(release, true) })
	s.menuItem(m, "History", off, 0, 0, func(c *ui.Context) { s.openHistory(release, false) })
	s.menuItem(m, "Get values", !found, 0, 0, func(c *ui.Context) {
		s.chooseRow(row)
		s.openHelmDetail()
	})
	m.Submenu("Copy", func(m *ui.Menu) {
		s.menuItem(m, "Name", false, 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Name)
			s.status = "copied " + r.Name
		})
		s.menuItem(m, "Namespace", r.Namespace == "", 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Namespace)
			s.status = "copied " + r.Namespace
		})
		s.menuItem(m, "Chart", r.Value(model.KeyChart) == "", 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Value(model.KeyChart))
			s.status = "copied " + r.Value(model.KeyChart)
		})
	})
	m.Separator()
	uninstall := m.Item("Uninstall…")
	uninstall.Danger()
	if off {
		uninstall.Disabled(true)
	} else if uninstall.Chosen() {
		s.later(func(c *ui.Context) {
			s.openRow(row)
			s.askUninstall()
		})
	}
}

// wakeUp asks the shell for a frame after a background answer.
func (s *State) wakeUp() {
	if s.wake != nil {
		s.wake()
	}
}
