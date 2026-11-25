package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// kindSource is a Source whose rows depend on the kind the window asked for, so
// a test can follow the window from one kind's tab to another's.
type kindSource struct {
	byKind map[string][]model.Row
	kind   string
	ns     string
	sent   bool
}

func (f *kindSource) Take() ([]model.Row, bool) {
	if f.sent {
		return nil, false
	}
	f.sent = true
	return f.byKind[f.kind], true
}

func (f *kindSource) SetKind(kind string) {
	if f.kind != kind {
		f.kind, f.sent = kind, false
	}
}

func (f *kindSource) SetNamespace(ns string) {
	if f.ns != ns {
		f.ns, f.sent = ns, false
	}
}

func (f *kindSource) Namespaces() []string { return []string{"default", "kube-system"} }
func (f *kindSource) Synced() bool         { return true }
func (f *kindSource) Close() error         { return nil }

func (f *kindSource) Detail(namespace, name string) (model.Detail, bool) {
	for _, row := range f.byKind[f.kind] {
		if row.Namespace != namespace || row.Name != name {
			continue
		}
		return model.Detail{
			Kind:      "Event",
			Namespace: namespace,
			Name:      name,
			Status:    row.Status,
			YAML:      "apiVersion: v1\nkind: Event\nmetadata:\n  name: " + name + "\n",
		}, true
	}
	return model.Detail{}, false
}

// eventState is a window connected to a source of the test's rows.
func eventState(t *testing.T, src *kindSource) *State {
	t.Helper()
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{
			{Name: "dev", Cluster: "dev", Server: "https://dev.example.com"},
		}, "dev", nil
	}, func(context.Context, string) (Source, error) { return src, nil })
	s.Start()
	waitLive(t, s)
	return s
}

// eventOf is one row of the events page, about the object it names.
func eventOf(ns, name, eventType, reason, objectKind, apiVersion, objectName, objectNS string) model.Row {
	return model.Row{
		Namespace: ns,
		Name:      name,
		Status:    eventType,
		Created:   time.Now().Add(-time.Minute),
		Values: map[string]string{
			model.KeyName:            name,
			model.KeyNamespace:       ns,
			model.KeyAge:             "1m",
			model.KeyReason:          reason,
			model.KeyObject:          objectKind + "/" + objectName,
			model.KeyObjectKind:      objectKind,
			model.KeyObjectAPI:       apiVersion,
			model.KeyObjectName:      objectName,
			model.KeyObjectNamespace: objectNS,
			model.KeyCount:           "1",
		},
	}
}

// podOf is one row of the pods table.
func podOf(ns, name string) model.Row {
	return model.Row{
		Namespace: ns,
		Name:      name,
		Status:    "Running",
		Created:   time.Now().Add(-time.Hour),
		Values: map[string]string{
			model.KeyName: name, model.KeyNamespace: ns, model.KeyAge: "1h",
			model.KeyReady: "1/1", model.KeyStatus: "Running", model.KeyRestarts: "0",
		},
	}
}

// theEvents has the rows every events test starts from.
func theEvents() map[string][]model.Row {
	return map[string][]model.Row{
		kube.KindEvents: {
			eventOf("default", "api-1.17f0", "Warning", "BackOff", "Pod", "v1", "api-1", "default"),
			eventOf("default", "api-2.17f0", "Normal", "Pulled", "Pod", "v1", "api-2", "default"),
			eventOf("kube-system", "dns.17f0", "Warning", "FailedScheduling", "Pod", "v1", "coredns", "kube-system"),
		},
	}
}

func TestTheEventsPageFiltersByTypeAndReason(t *testing.T) {
	src := &kindSource{byKind: theEvents()}
	s := eventState(t, src)
	s.setKind(kube.KindEvents)
	s.flush()

	if len(s.shown) != 3 {
		t.Fatalf("%d events shown, want 3", len(s.shown))
	}
	// The reason menu offers what this cluster wrote, after the one that shows
	// every reason.
	want := []string{eventReasonAll, "BackOff", "FailedScheduling", "Pulled"}
	if len(s.reasonOptions) != len(want) {
		t.Fatalf("reason menu %v, want %v", s.reasonOptions, want)
	}
	for i := range want {
		if s.reasonOptions[i] != want[i] {
			t.Fatalf("reason menu %v, want %v", s.reasonOptions, want)
		}
	}

	s.eventType = "Warning"
	s.flush()
	if len(s.shown) != 2 {
		t.Errorf("%d warnings shown, want 2", len(s.shown))
	}
	for _, row := range s.shown {
		if row.Status != "Warning" {
			t.Errorf("a %s event passed the Warning filter", row.Status)
		}
	}

	s.eventReason = "BackOff"
	s.flush()
	if len(s.shown) != 1 || s.shown[0].Name != "api-1.17f0" {
		t.Errorf("shown = %+v, want the BackOff event alone", s.shown)
	}

	// A reason the rows no longer hold sends the page back to every reason,
	// rather than to an empty table with no way out.
	s.eventType = eventTypeAll
	s.eventReason = "Gone"
	s.flush()
	if s.eventReason != eventReasonAll {
		t.Errorf("reason choice %q, want the one that shows all", s.eventReason)
	}
	if len(s.shown) != 3 {
		t.Errorf("%d events shown, want 3 again", len(s.shown))
	}
}

// Enter or a double click on an event opens the object it is about: the tab of
// its kind, in the namespace the object sits in, with the object chosen.
func TestAnEventOpensTheObjectItIsAbout(t *testing.T) {
	src := &kindSource{byKind: theEvents()}
	src.byKind[kube.KindPods] = []model.Row{podOf("default", "api-1"), podOf("default", "api-2")}
	s := eventState(t, src)
	s.setKind(kube.KindEvents)
	s.flush()
	s.rowIdx = 0

	s.jumpToObject()
	if s.kind != kube.KindPods {
		t.Fatalf("tab %q after the jump, want Pods", s.kind)
	}
	if s.nsValue != "default" {
		t.Errorf("namespace filter %q, want the object's own", s.nsValue)
	}
	if s.pendingSelect != "default/api-1" {
		t.Errorf("waiting for %q, want default/api-1", s.pendingSelect)
	}

	// The pods arrive, and the tab chooses the one the event named.
	s.flush()
	if s.pendingSelect != "" {
		t.Errorf("still waiting for %q after the rows came", s.pendingSelect)
	}
	if s.rowIdx != 0 || len(s.shown) == 0 || s.shown[s.rowIdx].Name != "api-1" {
		t.Errorf("chose row %d of %+v, want api-1", s.rowIdx, s.shown)
	}
	if s.selectedID != "default/api-1" {
		t.Errorf("selected %q, want default/api-1", s.selectedID)
	}
}

// An event about a kind the catalog does not browse, as a ReplicaSet is, opens
// the event and says so: a click that did nothing would read as a broken page.
func TestAnEventAboutAKindTheCatalogDoesNotBrowse(t *testing.T) {
	src := &kindSource{byKind: map[string][]model.Row{
		kube.KindEvents: {eventOf("default", "web.17f0", "Warning", "FailedCreate", "ReplicaSet", "apps/v1", "web-1", "default")},
	}}
	s := eventState(t, src)
	s.setKind(kube.KindEvents)
	s.flush()
	s.rowIdx = 0

	s.jumpToObject()
	if s.kind != kube.KindEvents {
		t.Errorf("tab %q, want to stay on the events it shows", s.kind)
	}
	if !s.detailOpen {
		t.Error("the event was not opened")
	}
	if !strings.Contains(s.status, "not a kind this catalog browses") {
		t.Errorf("status %q, want it to say the kind is not browsed", s.status)
	}
}

// An object that is gone since its event was written leaves the jump waiting
// only for a moment, then says the object is not there.
func TestAJumpToAGoneObjectGivesUp(t *testing.T) {
	src := &kindSource{byKind: map[string][]model.Row{
		kube.KindEvents: {eventOf("default", "gone.17f0", "Warning", "FailedMount", "Pod", "v1", "gone", "default")},
		kube.KindPods:   {podOf("default", "api-1")},
	}}
	s := eventState(t, src)
	s.setKind(kube.KindEvents)
	s.flush()
	s.rowIdx = 0
	s.jumpToObject()
	s.flush()

	if s.pendingSelect != "default/gone" {
		t.Fatalf("waiting for %q, want default/gone", s.pendingSelect)
	}
	// Rather than sleep through it, the test moves the wait to its end.
	s.pendingSince = time.Now().Add(-6 * time.Second)
	s.resolvePending()
	if s.pendingSelect != "" {
		t.Errorf("still waiting for %q", s.pendingSelect)
	}
	if !strings.Contains(s.status, "not in this list") {
		t.Errorf("status %q, want it to say the object is not there", s.status)
	}
}
