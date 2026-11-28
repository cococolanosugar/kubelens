package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/helm"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// kindApplications is the Lens Applications page: one row per application
// instance, grouped from recommended labels, directly under Overview.
const kindApplications = "Applications"

// Recommended-label keys. Lens treats an application as the resources that
// share app.kubernetes.io/instance; Helm writes that label as the release name
// and app.kubernetes.io/managed-by=Helm. See
// https://docs.lenshq.io/k8slens/using-lens/applications/ and
// https://kubernetes.io/docs/concepts/overview/working-with-objects/common-labels/
const (
	labelAppName     = "app.kubernetes.io/name"
	labelAppInstance = "app.kubernetes.io/instance"
	labelAppVersion  = "app.kubernetes.io/version"
	labelManagedBy   = "app.kubernetes.io/managed-by"
	labelHelmChart   = "helm.sh/chart"
)

const (
	appKeyManaged = "managedby"
	appKeyHealth  = "health"
)

// applicationSchema is the cells of an application row past the name the table
// already shows: age, who manages it, the version, and a health summary.
var applicationSchema = model.NewSchema(model.KeyAge, appKeyManaged, model.KeyAppVersion, appKeyHealth)

// appKindSpec is one kind Applications reads while it groups instances.
// workload counts toward the health summary; pod is a pod rather than a
// controller.
type appKindSpec struct {
	sidebar  string
	api      string
	workload bool
	pod      bool
}

var applicationKindSpecs = []appKindSpec{
	{kube.KindDeployments, "Deployment", true, false},
	{kube.KindStatefulSets, "StatefulSet", true, false},
	{kube.KindDaemonSets, "DaemonSet", true, false},
	{kube.KindJobs, "Job", true, false},
	{kube.KindCronJobs, "CronJob", true, false},
	{kube.KindReplicaSets, "ReplicaSet", false, false},
	{kube.KindPods, "Pod", false, true},
	{kube.KindServices, "Service", false, false},
}

// applicationWarmKinds are the watches this page keeps open. The pool holds
// six and never evicts the watch the window last showed, so warming more than
// five would start and stop informers on every frame. Jobs, CronJobs, and
// ReplicaSets are still grouped when a watch for them is already open.
var applicationWarmKinds = []string{
	kube.KindPods,
	kube.KindDeployments,
	kube.KindStatefulSets,
	kube.KindDaemonSets,
	kube.KindServices,
}

// appMember is one object that belongs to an application instance.
type appMember struct {
	SidebarKind string
	APIKind     string
	Namespace   string
	Name        string
	Status      string
}

// appInstance is one application Lens would list: a namespace plus the
// instance label (or the name label, when a chart set only that).
type appInstance struct {
	Instance    string
	AppName     string
	Namespace   string
	ManagedBy   string
	Version     string
	Status      string
	Health      string
	PodsReady   int
	PodsTotal   int
	Workloads   int
	WorkloadsOK int
	Created     time.Time
	Members     []appMember
	// HelmStatus is the helm release status when this instance came from a
	// release the Helm page already read and no workload has rolled up a
	// status of its own.
	HelmStatus string
}

// ID is the row id: namespace and instance, which is also the map key.
func (a appInstance) ID() string { return a.Namespace + "/" + a.Instance }

// applicationsKind is the catalog entry. It sits in the Cluster group so the
// navigator shows it as a top-level item, and it is not cluster-scoped: the
// namespace filter narrows which instances are listed, as Lens does.
func applicationsKind() kube.Kind {
	return kube.Kind{
		Name:     kindApplications,
		KindName: "Application",
		Group:    kube.GroupCluster,
	}
}

// offersCreate reports whether the page can make an object from a template.
// An application is a group of objects, not one of them.
func (s *State) offersCreate() bool {
	return s.kind != kindHelm && s.kind != kindApplications
}

// syncApplications rebuilds the application table from the watches it keeps
// warm. It runs on the main thread with the other per-frame refresh work.
// The inactive half of a split does not warm: doing so every frame would pin
// its watches and push the pane the window is using out of the pool.
func (s *State) syncApplications() {
	if s.kind != kindApplications || s.src == nil || s.phase != phaseLive {
		return
	}
	if s.split && s.drawing != s.paneActive {
		return
	}
	ns := s.ns
	syncOf, reports := applicationSyncOf(s.src)
	anySynced := !reports
	watchChanged := s.apps == nil || s.appsNS != ns
	for _, kind := range applicationWarmKinds {
		s.src.Warm(kind, ns)
	}
	byKind := make(map[string][]model.Row, len(applicationKindSpecs))
	for _, spec := range applicationKindSpecs {
		rows, changed := s.src.TakeOf(spec.sidebar, ns)
		if changed {
			watchChanged = true
		}
		if reports && syncOf(spec.sidebar, ns) {
			anySynced = true
		}
		byKind[spec.sidebar] = rows
	}
	helmSig := helmReleaseSig(s.helmReleases)
	if helmSig != s.appsHelmSig {
		watchChanged = true
	}
	if !anySynced {
		if s.appsNS != ns || s.appsListed {
			s.apps = nil
			s.appsListed = false
			s.appsNS = ns
			s.rows, s.rowsDirty = nil, true
		}
		return
	}
	if !watchChanged && s.appsListed && s.appsHelmSig == helmSig {
		return
	}
	found := discoverApplications(byKind, ns, s.helmReleases)
	rows := applicationRows(found)
	next := make(map[string]appInstance, len(found))
	for _, app := range found {
		next[app.ID()] = app
	}
	s.apps = next
	s.appsListed = true
	s.appsNS = ns
	s.appsHelmSig = helmSig
	if applicationsRowsChanged(s.rows, rows) {
		s.rows, s.rowsDirty = rows, true
	}
	s.refreshApplicationDetail()
}

// applicationSyncOf is how a connection tells the page a watch has listed.
// A test double that does not implement it is treated as already listed.
func applicationSyncOf(src Source) (func(kind, namespace string) bool, bool) {
	type syncer interface {
		SyncedOf(kind, namespace string) bool
	}
	if s, ok := src.(syncer); ok {
		return s.SyncedOf, true
	}
	return nil, false
}

func helmReleaseSig(releases []helm.Release) string {
	if len(releases) == 0 {
		return ""
	}
	var b strings.Builder
	for _, release := range releases {
		b.WriteString(release.Namespace)
		b.WriteByte('/')
		b.WriteString(release.Name)
		b.WriteByte('=')
		b.WriteString(release.Status)
		b.WriteByte('@')
		b.WriteString(release.AppVersion)
		b.WriteByte(';')
	}
	return b.String()
}

// discoverApplications groups labeled objects, and helm releases the window
// has already read, into application instances. namespace empty keeps every
// namespace. Objects without app.kubernetes.io/instance or
// app.kubernetes.io/name are not an application: Lens does not invent one
// from a private app= label.
func discoverApplications(byKind map[string][]model.Row, namespace string, releases []helm.Release) []appInstance {
	type acc struct {
		inst     appInstance
		names    map[string]int
		versions map[string]int
		managers map[string]int
		pending  int
		failed   int
	}
	order := make([]string, 0)
	group := map[string]*acc{}
	ensure := func(ns, instance string) *acc {
		key := ns + "\x00" + instance
		if a, ok := group[key]; ok {
			return a
		}
		a := &acc{
			inst:     appInstance{Instance: instance, Namespace: ns},
			names:    map[string]int{},
			versions: map[string]int{},
			managers: map[string]int{},
		}
		group[key] = a
		order = append(order, key)
		return a
	}
	for _, spec := range applicationKindSpecs {
		for _, row := range byKind[spec.sidebar] {
			if row.Name == "" || (namespace != "" && row.Namespace != namespace) {
				continue
			}
			instance, ok := instanceOf(row.Labels)
			if !ok {
				continue
			}
			a := ensure(row.Namespace, instance)
			if !row.Created.IsZero() && (a.inst.Created.IsZero() || row.Created.Before(a.inst.Created)) {
				a.inst.Created = row.Created
			}
			if name := strings.TrimSpace(row.Labels[labelAppName]); name != "" {
				a.names[name]++
			}
			if version := strings.TrimSpace(row.Labels[labelAppVersion]); version != "" {
				a.versions[version]++
			}
			if manager := managerOf(row.Labels); manager != "" {
				a.managers[manager]++
			}
			a.inst.Members = append(a.inst.Members, appMember{
				SidebarKind: spec.sidebar,
				APIKind:     spec.api,
				Namespace:   row.Namespace,
				Name:        row.Name,
				Status:      row.Status,
			})
			switch {
			case spec.pod && podHealthy(row.Status):
				a.inst.PodsReady++
				a.inst.PodsTotal++
			case spec.pod && (podPending(row.Status) || row.Status == ""):
				a.inst.PodsTotal++
				a.pending++
			case spec.pod:
				a.inst.PodsTotal++
				a.failed++
			case spec.workload:
				a.inst.Workloads++
				if controllerHealthy(row.Status) {
					a.inst.WorkloadsOK++
				}
			}
		}
	}
	for _, release := range releases {
		if release.Name == "" || (namespace != "" && release.Namespace != namespace) {
			continue
		}
		a := ensure(release.Namespace, release.Name)
		a.managers["Helm"]++
		a.inst.HelmStatus = release.Status
		if release.AppVersion != "" {
			a.versions[release.AppVersion]++
		}
		if len(a.inst.Members) == 0 && !release.Updated.IsZero() {
			a.inst.Created = release.Updated
		}
	}
	out := make([]appInstance, 0, len(order))
	for _, key := range order {
		a := group[key]
		a.inst.AppName = majority(a.names)
		a.inst.Version = majority(a.versions)
		a.inst.ManagedBy = managedByOf(a.managers)
		a.inst.Status = rollupAppStatus(a.failed, a.pending, a.inst.PodsTotal, a.inst.Workloads, a.inst.WorkloadsOK, a.inst.HelmStatus)
		a.inst.Health = healthSummary(a.inst.PodsReady, a.inst.PodsTotal, a.inst.WorkloadsOK, a.inst.Workloads)
		sort.SliceStable(a.inst.Members, func(i, j int) bool {
			left, right := a.inst.Members[i], a.inst.Members[j]
			if memberRank(left.SidebarKind) != memberRank(right.SidebarKind) {
				return memberRank(left.SidebarKind) < memberRank(right.SidebarKind)
			}
			return left.Name < right.Name
		})
		out = append(out, a.inst)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Instance < out[j].Instance
	})
	return out
}

func instanceOf(labels map[string]string) (string, bool) {
	if len(labels) == 0 {
		return "", false
	}
	if instance := strings.TrimSpace(labels[labelAppInstance]); instance != "" {
		return instance, true
	}
	if name := strings.TrimSpace(labels[labelAppName]); name != "" {
		return name, true
	}
	return "", false
}

func managerOf(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	if managed := strings.TrimSpace(labels[labelManagedBy]); managed != "" {
		if strings.EqualFold(managed, "helm") {
			return "Helm"
		}
		return managed
	}
	if strings.TrimSpace(labels[labelHelmChart]) != "" {
		return "Helm"
	}
	return ""
}

func managedByOf(counts map[string]int) string {
	if counts["Helm"] > 0 {
		return "Helm"
	}
	if best := majority(counts); best != "" {
		return best
	}
	return "Labels"
}

func majority(counts map[string]int) string {
	best, n := "", 0
	for value, count := range counts {
		if count > n || (count == n && (best == "" || value < best)) {
			best, n = value, count
		}
	}
	return best
}

func memberRank(kind string) int {
	switch kind {
	case kube.KindDeployments:
		return 0
	case kube.KindStatefulSets:
		return 1
	case kube.KindDaemonSets:
		return 2
	case kube.KindJobs:
		return 3
	case kube.KindCronJobs:
		return 4
	case kube.KindReplicaSets:
		return 5
	case kube.KindPods:
		return 6
	case kube.KindServices:
		return 7
	default:
		return 9
	}
}

func podHealthy(status string) bool {
	switch status {
	case "Running", "Succeeded", "Completed":
		return true
	default:
		return false
	}
}

func podPending(status string) bool {
	switch status {
	case "Pending", "ContainerCreating", "PodInitializing":
		return true
	default:
		return false
	}
}

func controllerHealthy(status string) bool {
	switch status {
	case "Available", "Ready", "Active", "Running", "Complete", "Completed", "Succeeded", "Idle", "Suspended":
		return true
	default:
		return false
	}
}

func rollupAppStatus(failed, pending, pods, workloads, workloadsOK int, helmStatus string) string {
	if failed > 0 {
		return "Failed"
	}
	if pending > 0 || workloadsOK < workloads {
		return "Pending"
	}
	if pods == 0 && workloads == 0 {
		return helmAppStatus(helmStatus)
	}
	return "Running"
}

func helmAppStatus(status string) string {
	switch strings.ToLower(status) {
	case "deployed":
		return "Running"
	case "failed":
		return "Failed"
	case "pending-install", "pending-upgrade", "pending-rollback", "uninstalling":
		return "Pending"
	case "":
		return "Unknown"
	default:
		return status
	}
}

func healthSummary(ready, pods, workloadsOK, workloads int) string {
	if pods == 0 && workloads == 0 {
		return "no workloads in cache"
	}
	text := fmt.Sprintf("%d/%d pods", ready, pods)
	if workloads > 0 {
		text += fmt.Sprintf(" · %d/%d workloads", workloadsOK, workloads)
	}
	return text
}

func applicationRows(apps []appInstance) []model.Row {
	rows := make([]model.Row, 0, len(apps))
	for _, app := range apps {
		row := model.NewRow(applicationSchema, app.Namespace, app.Instance, app.Status, app.Created,
			helmAge(app.Created),
			app.ManagedBy,
			app.Version,
			app.Health,
		)
		row.Labels = map[string]string{
			labelAppInstance: app.Instance,
		}
		if app.AppName != "" {
			row.Labels[labelAppName] = app.AppName
		}
		if app.ManagedBy != "" && app.ManagedBy != "Labels" {
			row.Labels[labelManagedBy] = app.ManagedBy
		}
		rows = append(rows, row)
	}
	return rows
}

func applicationsRowsChanged(old, next []model.Row) bool {
	if len(old) != len(next) {
		return true
	}
	for i := range old {
		if old[i].ID() != next[i].ID() || old[i].Status != next[i].Status ||
			old[i].Value(appKeyManaged) != next[i].Value(appKeyManaged) ||
			old[i].Value(model.KeyAppVersion) != next[i].Value(model.KeyAppVersion) ||
			old[i].Value(appKeyHealth) != next[i].Value(appKeyHealth) {
			return true
		}
	}
	return false
}

func applicationSig(app appInstance) string {
	var b strings.Builder
	b.WriteString(app.Status)
	b.WriteByte('|')
	b.WriteString(app.Health)
	b.WriteByte('|')
	b.WriteString(app.ManagedBy)
	b.WriteByte('|')
	b.WriteString(app.Version)
	for _, member := range app.Members {
		b.WriteByte(';')
		b.WriteString(member.SidebarKind)
		b.WriteByte('/')
		b.WriteString(member.Name)
		b.WriteByte('=')
		b.WriteString(member.Status)
	}
	return b.String()
}

// applicationsBody is the Applications workspace: a table of instances, or why
// there is nothing to group. It does not ask Prometheus; health is the pod
// and workload status already in the watches.
func (s *State) applicationsBody(c *ui.Context) {
	switch {
	case s.src == nil || s.phase != phaseLive:
		s.note(c, s.tr("No live cluster"), s.tr("Connect to a cluster to see its applications."))
	case !s.appsListed:
		if time.Since(s.connectedAt) < 5*time.Second {
			s.note(c, s.tr("Loading applications…"), s.tr("Grouping workloads by app.kubernetes.io/instance."))
			return
		}
		s.note(c, s.tr("The cluster has not listed workloads"),
			s.tr("Your credentials may not allow listing pods or deployments, so applications cannot be grouped. Try kubectl auth can-i list pods --all-namespaces."))
	case len(s.rows) == 0:
		s.note(c, s.tr("No applications here"),
			s.tr("An application is a set of workloads that share app.kubernetes.io/instance. Helm sets that label to the release name. Nothing in this scope carries it."))
	case len(s.shown) == 0:
		s.noteWith(c, s.tr("Nothing matches this filter"), s.tr("Clear the filter or choose another namespace."),
			s.tr("Clear the filter"), func() {
				s.query = ""
				s.statusFilter = statusFilterAll
			})
	default:
		s.table(c)
	}
}

func (s *State) chosenApplication() (appInstance, bool) {
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) || s.apps == nil {
		return appInstance{}, false
	}
	app, ok := s.apps[s.shown[s.rowIdx].ID()]
	return app, ok
}

func applicationDetail(app appInstance) *model.Detail {
	name := app.AppName
	if name == "" {
		name = "—"
	}
	version := app.Version
	if version == "" {
		version = "—"
	}
	return &model.Detail{
		Kind:      "Application",
		Namespace: app.Namespace,
		Name:      app.Instance,
		Status:    app.Status,
		Age:       helmAge(app.Created),
		Created:   app.Created,
		Fields: []model.Label{
			{Name: "Instance", Value: app.Instance},
			{Name: "Application", Value: name},
			{Name: "Managed by", Value: app.ManagedBy},
			{Name: "Version", Value: version},
			{Name: "Health", Value: app.Health},
		},
	}
}

func (s *State) openApplicationDetail() {
	app, ok := s.chosenApplication()
	if !ok {
		return
	}
	s.detail = applicationDetail(app)
	s.detailOpen = true
	s.detailTab = 0
	s.secretRevealed = nil
	s.appDetailSig = applicationSig(app)
}

func (s *State) refreshApplicationDetail() {
	if !s.detailOpen || s.detail == nil || s.detail.Kind != "Application" {
		return
	}
	app, ok := s.apps[s.detail.Namespace+"/"+s.detail.Name]
	if !ok {
		s.closeDetail()
		return
	}
	sig := applicationSig(app)
	if sig == s.appDetailSig {
		return
	}
	tab := s.detailTab
	s.detail = applicationDetail(app)
	s.detailTab = tab
	s.appDetailSig = sig
}

// applicationResources lists the workloads in the open application. A click
// opens that object in its own tab, which is the drill-down Lens puts in the
// details panel.
func (s *State) applicationResources(c *ui.Context) {
	t := c.Theme()
	app, ok := s.apps[s.detail.Namespace+"/"+s.detail.Name]
	s.section(c, s.tr("RELATED WORKLOADS"))
	if !ok || len(app.Members) == 0 {
		ui.Text(c, s.tr("No workloads with this instance label are in the watch cache yet.")).
			FontSize(12).TextColor(t.TextMuted)
	} else {
		ui.Column(c).Gap(4).Children(func() {
			for _, member := range app.Members {
				m := member
				row := ui.Row(c).Gap(8).Padding(5, 8).Radius(5).Background(subtleSurface(t)).
					AlignItems(ui.Center).FillWidth().
					Tooltip("Open " + m.APIKind + " " + m.Name)
				row.Children(func() {
					ui.Text(c, m.APIKind).FontSize(11).TextColor(t.TextMuted).Width(110).Shrink(0).SingleLine()
					ui.Text(c, m.Name).FontSize(12).TextColor(t.Accent).Grow(1).SingleLine()
					ui.Text(c, m.Status).FontSize(11).TextColor(statusColor(t, m.Status)).SingleLine()
				})
				if row.Clicked() {
					s.openAppMember(m, false)
				}
			}
		})
	}
	if s.prom == nil {
		ui.Text(c, s.tr("Prometheus not configured")).FontSize(12).Bold().Padding(8, 0, 0, 0)
		ui.Text(c, s.tr("Application health is taken from pod and workload status, not from usage charts.")).
			FontSize(11).TextColor(t.TextMuted).MaxWidth(360)
		if ui.Button(c, s.tr("Configure Prometheus")).Clicked() {
			s.openSettings()
		}
	}
}

// openAppMember jumps to one member. logs asks that tab to open the pod's
// logs once the watch has the row, which is Lens's Logs action on an instance.
func (s *State) openAppMember(member appMember, logs bool) {
	kind, ok := s.kindInfo(member.SidebarKind)
	if !ok {
		s.status = member.APIKind + " is not in the catalog"
		return
	}
	api := "v1"
	if kind.Resource.Group != "" {
		version := kind.Resource.Version
		if version == "" {
			version = "v1"
		}
		api = kind.Resource.Group + "/" + version
	}
	if !s.navigateToObject(api, kind.KindName, member.Namespace, member.Name, !logs) {
		s.status = member.APIKind + " is not in the catalog"
		return
	}
	if s.kind != kind.Name {
		return
	}
	if logs {
		s.pendingOpenDetail = false
		s.pendingLogs = true
	}
}

func (s *State) openApplicationLogs() {
	app, ok := s.chosenApplication()
	if !ok {
		s.status = "choose an application first"
		return
	}
	for _, member := range app.Members {
		if member.SidebarKind == kube.KindPods {
			s.openAppMember(member, true)
			return
		}
	}
	s.status = s.tr("This application has no pod in the cache to read logs from.")
}

func (s *State) applicationMenu(m *ui.Menu, row int) {
	live := s.phase == phaseLive
	s.menuItem(m, s.tr("Open"), !live, 0, ui.KeyEnter, func(*ui.Context) { s.openRow(row) })
	s.menuItem(m, s.tr("Logs"), !live, ui.Ctrl|ui.Shift, ui.KeyL, func(*ui.Context) {
		s.chooseRow(row)
		s.openApplicationLogs()
	})
	m.Submenu(s.tr("Copy"), func(m *ui.Menu) {
		r := s.shown[row]
		s.menuItem(m, s.tr("Name"), false, 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Name)
			s.status = "copied " + r.Name
		})
		s.menuItem(m, s.tr("Namespace"), r.Namespace == "", 0, 0, func(c *ui.Context) {
			c.WriteClipboard(r.Namespace)
			s.status = "copied " + r.Namespace
		})
	})
}
