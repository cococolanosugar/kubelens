package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// ForwardSource is a Source that forwards a port of a pod to this machine. The
// window takes the connection as one when it answers this call, so a test
// source without it has no port forwards.
type ForwardSource interface {
	Forward(ctx context.Context, o kube.ForwardOptions) (kube.Forwarder, error)
}

// ServiceForwardSource is a Source that reaches a service through one of its
// pods. A service has no port of its own to forward, so the connection finds a
// ready pod behind it and resolves the service port onto that pod.
type ServiceForwardSource interface {
	ForwardService(ctx context.Context, o kube.ServiceForwardOptions) (kube.ServiceForwarder, error)
}

// forwardTab is the dock's port forwards: the ones running and the form that
// starts another. There is one such tab, as there is one list of forwards.
type forwardTab struct {
	sessions []*forwardSession
	// side is the pane of a split window that opened the tab.
	side string
	list ui.ListState

	// The form: what to forward, and where to listen. Empty means "the row
	// chosen in the table", and a local port of zero "any free one". pod holds
	// a pod, or a service when it starts with "svc/", which the connection
	// reaches through one of the pods that service selects.
	pod    string
	remote string
	local  string
	err    string
}

// forwardSession is one forward the dock keeps: what it reaches, where it
// listens, and how it ended. A session that reaches a service keeps both the
// service it asked for and the pod the connection went through.
type forwardSession struct {
	namespace string
	pod       string
	service   string
	remote    int
	// remoteName is the port as it was typed when it was a service port's
	// name rather than a number.
	remoteName string
	local      int
	started    time.Time

	forward kube.Forwarder
	cancel  context.CancelFunc
	err     string
	ended   bool
	stopped bool
}

// forwardOpened is a forward the background opened, waiting for the main thread.
type forwardOpened struct {
	gen     int
	tab     *forwardTab
	session *forwardSession
	forward kube.Forwarder
	viaPod  string // the pod a service forward reaches the service through
	err     error
}

// tabLabel names the tab and counts what it holds, as the dock does.
// paneSide is the pane of a split window that opened the tab.
func (t *forwardTab) paneSide() string { return t.side }

func (t *forwardTab) tabLabel() string {
	live := 0
	for _, session := range t.sessions {
		if !session.ended && !session.stopped {
			live++
		}
	}
	if live == 0 {
		return "Port forwards"
	}
	return fmt.Sprintf("Port forwards %d", live)
}

// stop ends every forward the tab holds, as closing it does.
func (t *forwardTab) stop() {
	for _, session := range t.sessions {
		if session.stopped {
			continue
		}
		if session.forward != nil {
			session.forward.Stop()
		} else if session.cancel != nil {
			session.cancel()
		}
		session.stopped = true
	}
}

// draw fills the dock with the form over the forwards running.
func (t *forwardTab) draw(c *ui.Context, s *State) {
	t.controls(c, s)
	ui.Divider(c)
	switch {
	case len(t.sessions) == 0:
		s.noteWith(c, "No port forwarded yet",
			"Choose a pod or a service in the table, type its port, and Start: the port is then on this machine's loopback.",
			"Forward a port…", func() { s.openForward() })
	default:
		ui.List(c, &t.list, len(t.sessions), func(i int) { t.row(c, s, i) })
	}
}

// controls is the form: the pod to reach, its port, the local port and Start.
func (t *forwardTab) controls(c *ui.Context, s *State) {
	theme := c.Theme()
	ui.Row(c).Padding(5, 10).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.TextInput(c, &t.pod).Width(240).Label("Pod or service").Placeholder("ns/pod or svc/ns/name")
		ui.TextInput(c, &t.remote).Width(90).Label("Port").Placeholder("8080")
		ui.TextInput(c, &t.local).Width(90).Label("Local port").Placeholder("any")
		if ui.Button(c, "Start").Tooltip("Forward the pod's port to this machine").Clicked() {
			s.startForwardFromForm(t)
		}
		if len(t.sessions) > 0 {
			if ui.Button(c, "Stop all").Clicked() {
				t.stop()
				s.status = "port forwards stopped"
			}
		}
		ui.Spacer(c)
		ui.Text(c, t.summary()).FontSize(11).TextColor(theme.TextMuted).SingleLine()
	})
	if t.err != "" {
		ui.Text(c, t.err).FontSize(11).TextColor(theme.Danger).Padding(0, 10, 4, 10).SingleLine()
	}
}

// summary says how the tab stands.
func (t *forwardTab) summary() string {
	live := 0
	for _, session := range t.sessions {
		if !session.ended && !session.stopped {
			live++
		}
	}
	if live == 0 {
		return "none running"
	}
	return fmt.Sprintf("%d listening", live)
}

// row shows one forward: what it reaches, where it listens, and how to stop it.
func (t *forwardTab) row(c *ui.Context, s *State, i int) {
	theme := c.Theme()
	if i < 0 || i >= len(t.sessions) {
		return
	}
	session := t.sessions[i]
	ui.Column(c).Gap(2).Padding(4, 10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			dot := theme.Success
			switch {
			case session.ended || session.stopped:
				dot = theme.TextMuted
			case session.err != "":
				dot = theme.Danger
			}
			ui.Text(c, "●").FontSize(8).TextColor(dot)
			ui.Text(c, session.target()).FontSize(12).SingleLine()
			ui.Text(c, "→").FontSize(11).TextColor(theme.TextMuted)
			ui.Text(c, session.localAddress()).FontSize(12).Font("monospace").SingleLine()
			ui.Text(c, session.state()).FontSize(11).TextColor(theme.TextMuted).SingleLine()
			if route := session.route(); route != "" {
				ui.Text(c, route).FontSize(11).TextColor(theme.TextMuted).SingleLine()
			}
			ui.Spacer(c)
			ui.Text(c, session.age()).FontSize(11).TextColor(theme.TextMuted)
			if session.local > 0 && !session.stopped && !session.ended && session.err == "" {
				if ui.Button(c, "Open").Tooltip("Open http://" + session.localAddress() + " in browser").Clicked() {
					s.openForwardBrowser(session)
				}
				if ui.Button(c, "Copy").Tooltip("Copy " + session.localAddress()).Clicked() {
					c.WriteClipboard(session.localAddress())
					s.status = "copied " + session.localAddress()
				}
				if ui.Button(c, "Save rule").Tooltip("Save to Network -> Port Forwarding").Clicked() {
					tgt := session.pod
					if session.service != "" {
						tgt = "svc/" + session.service
						if session.namespace != "" {
							tgt = "svc/" + session.namespace + "/" + session.service
						}
					} else if session.namespace != "" {
						tgt = session.namespace + "/" + session.pod
					}
					rem := strconv.Itoa(session.remote)
					if session.remoteName != "" {
						rem = session.remoteName
					}
					s.saveForwardRule("", tgt, rem, session.local)
				}
			}
			if session.forward != nil && !session.stopped {
				if ui.Button(c, "Stop").Tooltip("Close this forward").Clicked() {
					session.forward.Stop()
					session.stopped = true
					s.status = "stopped forwarding " + session.target()
				}
			}
		})
		if session.err != "" {
			ui.Text(c, session.err).FontSize(11).TextColor(theme.Danger).SingleLine()
		}
	})
}

// target names what a session reaches: a pod, or the service it asked for.
func (f *forwardSession) target() string {
	port := strconv.Itoa(f.remote)
	if f.remoteName != "" {
		port = f.remoteName
	}
	if f.service != "" {
		if f.namespace == "" {
			return fmt.Sprintf("svc %s:%s", f.service, port)
		}
		return fmt.Sprintf("svc %s/%s:%s", f.namespace, f.service, port)
	}
	if f.namespace == "" {
		return fmt.Sprintf("%s:%s", f.pod, port)
	}
	return fmt.Sprintf("%s/%s:%s", f.namespace, f.pod, port)
}

// route says which pod a service forward goes through, so the dock explains how
// the service reached a pod at all. It is empty for a forward to a pod.
func (f *forwardSession) route() string {
	if f.service == "" || f.pod == "" {
		return ""
	}
	if f.namespace == "" {
		return "via pod " + f.pod
	}
	return "via pod " + f.namespace + "/" + f.pod
}

// localAddress is where the forward listens.
func (f *forwardSession) localAddress() string {
	if f.local <= 0 {
		return "not listening"
	}
	return fmt.Sprintf("127.0.0.1:%d", f.local)
}

// state says how the forward stands.
func (f *forwardSession) state() string {
	switch {
	case f.err != "":
		return "failed"
	case f.stopped:
		return "stopped"
	case f.ended:
		return "ended"
	}
	return "listening"
}

// age says how long the forward has been up, or was.
func (f *forwardSession) age() string {
	return time.Since(f.started).Round(time.Second).String()
}

// openForward shows the port forwards, in the tab they have, or in a new one.
func (s *State) openForward() *forwardTab {
	for _, tab := range s.tabs {
		if forward, ok := tab.(*forwardTab); ok {
			s.tab, s.dockOpen = indexOfTab(s.tabs, tab), true
			return forward
		}
	}
	tab := &forwardTab{side: s.paneSide()}
	s.tabs = append(s.tabs, tab)
	s.tab, s.dockOpen = len(s.tabs)-1, true
	return tab
}

// indexOfTab finds a tab in the dock, for the forward tab that already exists.
func indexOfTab(tabs []dockTab, tab dockTab) int {
	for i, open := range tabs {
		if open == tab {
			return i
		}
	}
	return 0
}

// forwardSource reports the live connection as a port forwarder, when it is
// one.
func (s *State) forwardSource() (ForwardSource, bool) {
	src, ok := s.src.(ForwardSource)
	return src, ok
}

// serviceForwardSource reports the live connection as one that reaches a
// service through its pods, when it is one.
func (s *State) serviceForwardSource() (ServiceForwardSource, bool) {
	src, ok := s.src.(ServiceForwardSource)
	return src, ok
}

// openForwardSelected shows the port forwards with the chosen row filled in: a
// pod, or the service it is, which reaches a port through one of its pods.
func (s *State) openForwardSelected() {
	switch s.kind {
	case kube.KindPods:
		tab := s.openForward()
		if s.rowIdx >= 0 && s.rowIdx < len(s.shown) {
			row := s.shown[s.rowIdx]
			tab.pod = row.Namespace + "/" + row.Name
			if row.Namespace == "" {
				tab.pod = row.Name
			}
		}
		if tab.remote == "" {
			tab.remote = "8080"
		}
	case kube.KindServices:
		tab := s.openForward()
		if s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
			s.status = "choose a service first"
			return
		}
		row := s.shown[s.rowIdx]
		tab.pod = "svc/" + row.Namespace + "/" + row.Name
		if row.Namespace == "" {
			tab.pod = "svc/" + row.Name
		}
		// The ports column reads "80/TCP,443/TCP" or "80:30080/TCP": the first
		// number in it is what a forward usually wants.
		if tab.remote == "" || tab.remote == "8080" {
			tab.remote = firstPortOf(row.Value(model.KeyPorts))
		}
	default:
		s.status = "port forwards reach pods and services: choose one in the catalog"
	}
}

// forwardDetailPort starts a port forward immediately from a port row in the
// Pod or Service detail panel.
func (s *State) forwardDetailPort(detail *model.Detail, port model.PortDetail) {
	if detail == nil || port.Port <= 0 {
		return
	}
	tab := s.openForward()
	target := detail.Name
	if detail.Namespace != "" {
		target = detail.Namespace + "/" + detail.Name
	}
	if detail.Kind == "Service" {
		target = "svc/" + target
	}
	tab.pod = target
	tab.remote = strconv.FormatInt(int64(port.Port), 10)
	tab.local = ""
	s.startForwardFromForm(tab)
}

func (s *State) openForwardBrowser(session *forwardSession) {
	if session == nil || session.local <= 0 {
		return
	}
	url := "http://" + session.localAddress()
	if s.openURL == nil {
		s.status = "open in browser: " + url
		return
	}
	s.openURL(url)
	s.status = "opened " + url
}

// firstPortOf reads the first port out of a services table's ports cell.
func firstPortOf(cell string) string {
	cell = strings.TrimSpace(cell)
	for i := 0; i < len(cell); i++ {
		if cell[i] < '0' || cell[i] > '9' {
			if i == 0 {
				return ""
			}
			return cell[:i]
		}
	}
	return cell
}

// startForwardFromForm reads the form and forwards what it says.
func (s *State) startForwardFromForm(t *forwardTab) {
	t.err = ""
	local, err := parseLocalPort(t.local)
	if err != nil {
		t.err = err.Error()
		return
	}
	if service, namespace, ok := parseServiceTarget(t.pod); ok {
		if service == "" {
			t.err = "name the service: svc/namespace/name, as the table shows it"
			return
		}
		if namespace == "" {
			namespace = s.ns
		}
		s.startServiceForward(t, namespace, service, strings.TrimSpace(t.remote), local)
		return
	}
	namespace, pod := s.splitTarget(t.pod)
	remote, err := strconv.Atoi(strings.TrimSpace(t.remote))
	if err != nil || remote <= 0 || remote > 65535 {
		t.err = "the pod's port is a number from 1 to 65535"
		return
	}
	if pod == "" {
		t.err = "choose a pod: its namespace/name, as the table shows it"
		return
	}
	s.startForward(t, namespace, pod, remote, local)
}

// parseLocalPort reads the form's local port, where empty means any free one.
func parseLocalPort(text string) (int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	local, err := strconv.Atoi(text)
	if err != nil || local <= 0 || local > 65535 {
		return 0, fmt.Errorf("the local port is a number from 1 to 65535, or empty for any")
	}
	return local, nil
}

// parseServiceTarget reads "svc/namespace/name" or "svc/name", which is how the
// form says it wants a service rather than a pod.
func parseServiceTarget(target string) (service, namespace string, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(target), "svc/")
	if !found {
		return "", "", false
	}
	if before, after, cut := strings.Cut(rest, "/"); cut {
		return after, before, true
	}
	return rest, "", true
}

// splitTarget reads "namespace/pod", "pod" (the namespace shown) or "" (the pod
// chosen in the table).
func (s *State) splitTarget(target string) (namespace, pod string) {
	target = strings.TrimSpace(target)
	if target == "" {
		if s.rowIdx >= 0 && s.rowIdx < len(s.shown) {
			row := s.shown[s.rowIdx]
			return row.Namespace, row.Name
		}
		return "", ""
	}
	if before, after, ok := strings.Cut(target, "/"); ok {
		return before, after
	}
	if s.ns != "" {
		return s.ns, target
	}
	if s.rowIdx >= 0 && s.rowIdx < len(s.shown) {
		if row := s.shown[s.rowIdx]; row.Name == target {
			return row.Namespace, target
		}
	}
	return "", target
}

// startForward opens a forward in the background: the dock goes on drawing
// while the cluster answers.
func (s *State) startForward(t *forwardTab, namespace, pod string, remote, local int) {
	src, ok := s.forwardSource()
	if !ok {
		t.err = "port forwards need a live cluster"
		return
	}
	session := &forwardSession{
		namespace: namespace,
		pod:       pod,
		remote:    remote,
		local:     local,
		started:   time.Now(),
	}
	t.sessions = append(t.sessions, session)
	// The context outlives this call until the forward answers: a Stop while it
	// opens cancels it rather than wait for a session that never was.
	ctx, cancel := context.WithCancel(s.ctx)
	session.cancel = cancel
	gen := s.gen
	go func() {
		forward, err := src.Forward(ctx, kube.ForwardOptions{
			Namespace:  namespace,
			Pod:        pod,
			RemotePort: remote,
			LocalPort:  local,
		})
		s.forwards <- forwardOpened{gen: gen, tab: t, session: session, forward: forward, err: err}
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// startServiceForward opens a forward to a service in the background: the
// connection finds a ready pod behind it and resolves the service port onto
// that pod, so the dock shows both the service asked for and the pod used.
func (s *State) startServiceForward(t *forwardTab, namespace, service, port string, local int) {
	src, ok := s.serviceForwardSource()
	if !ok {
		t.err = "service forwards need a live cluster"
		return
	}
	remote, named := 0, port
	if number, err := strconv.Atoi(port); err == nil {
		remote, named = number, ""
	}
	session := &forwardSession{
		namespace:  namespace,
		service:    service,
		remote:     remote,
		remoteName: named,
		local:      local,
		started:    time.Now(),
	}
	t.sessions = append(t.sessions, session)
	ctx, cancel := context.WithCancel(s.ctx)
	session.cancel = cancel
	gen := s.gen
	go func() {
		opened := forwardOpened{gen: gen, tab: t, session: session}
		forward, err := src.ForwardService(ctx, kube.ServiceForwardOptions{
			Namespace: namespace,
			Service:   service,
			Port:      port,
			LocalPort: local,
		})
		if err == nil {
			opened.forward = forward
			opened.viaPod = forward.ViaPod()
		}
		opened.err = err
		s.forwards <- opened
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// applyForwardOpened takes a forward the background opened. One that arrives
// for another cluster, or for a tab that was closed meanwhile, is stopped here.
func (s *State) applyForwardOpened(o forwardOpened) {
	stale := o.gen != s.gen || !s.hasTab(o.tab)
	if o.forward != nil && stale {
		o.forward.Stop()
		o.forward = nil
	}
	if stale {
		return
	}
	if o.err != nil {
		o.session.err = o.err.Error()
		o.session.ended = true
		o.tab.err = o.err.Error()
		crashlog.Errorf("port forward of %s: %v", o.session.target(), o.err)
		return
	}
	o.session.forward = o.forward
	o.session.local = o.forward.LocalPort()
	if o.viaPod != "" {
		o.session.pod = o.viaPod
	}
	o.tab.err = ""
	s.status = "forwarding " + o.session.target()
}

// flushForwards takes the forwards the background opened and notes the ones
// that ended on their own, so the dock says so rather than showing them
// listening.
func (s *State) flushForwards() {
	for drained := false; !drained; {
		select {
		case o := <-s.forwards:
			s.applyForwardOpened(o)
		default:
			drained = true
		}
	}
	for _, tab := range s.tabs {
		forward, ok := tab.(*forwardTab)
		if !ok {
			continue
		}
		for _, session := range forward.sessions {
			if session.forward == nil || session.ended || session.stopped {
				continue
			}
			select {
			case <-session.forward.Done():
				session.ended = true
				if err := session.forward.Err(); err != nil {
					session.err = err.Error()
					crashlog.Errorf("port forward of %s: %v", session.target(), err)
				}
			default:
			}
		}
	}
}
