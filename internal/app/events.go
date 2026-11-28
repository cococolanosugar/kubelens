package app

import (
	"sort"
	"strings"
	"time"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// The events page's filters: a type and a reason, each showing everything until
// one is chosen. They are labels rather than empty strings so the menus show the
// choice they stand for.
const (
	eventTypeAll   = "All types"
	eventReasonAll = "All reasons"
)

// eventTypeOptions are the types Kubernetes writes, after the one that shows all.
var eventTypeOptions = []string{eventTypeAll, "Normal", "Warning"}

// eventTypeFilter is the type an event must have to pass the filter, empty for
// every type.
func eventTypeFilter(choice string) string {
	switch choice {
	case "Normal", "Warning":
		return choice
	}
	return ""
}

// eventReasonFilter is the reason an event must have to pass the filter, empty
// for every reason.
func eventReasonFilter(choice string) string {
	if choice == "" || choice == eventReasonAll {
		return ""
	}
	return choice
}

// eventFilters pass a row of the events page: the type and the reason chosen,
// as the bar above the table shows them.
func (s *State) eventFilters() (eventType, eventReason string) {
	if s.kind != kube.KindEvents {
		return "", ""
	}
	return eventTypeFilter(s.eventType), eventReasonFilter(s.eventReason)
}

// reasonMenu lists the reasons the rows hold, after the one that shows all, so
// the menu offers what this cluster writes rather than a list of guesses.
func reasonMenu(rows []model.Row) []string {
	seen := make(map[string]bool, 16)
	reasons := make([]string, 1, 17)
	reasons[0] = eventReasonAll
	for _, row := range rows {
		reason := row.Value(model.KeyReason)
		if reason == "" || seen[reason] {
			continue
		}
		seen[reason] = true
		reasons = append(reasons, reason)
	}
	// The reasons after the first are sorted, so the menu keeps its order as
	// events come and go.
	sort.Strings(reasons[1:])
	return reasons
}

// kindForObject finds the catalog kind an event names: its kind as the API
// writes it, in the group its API version names (empty for the core group), so
// a Pod and a Deployment of the same name cannot be confused.
func (s *State) kindForObject(apiVersion, kindName string) (kube.Kind, bool) {
	group := ""
	if i := strings.IndexByte(apiVersion, '/'); i >= 0 {
		group = apiVersion[:i]
	}
	for _, kind := range s.kinds {
		if strings.EqualFold(kind.KindName, kindName) && kind.Resource.Group == group {
			return kind, true
		}
	}
	return kube.Kind{}, false
}

// jumpToObject opens the object an event is about: the tab of its kind, in the
// namespace the object sits in, with the object chosen.
//
// An event about a kind the catalog does not browse, as a ReplicaSet is, opens
// the event itself and says why: a click that does nothing would read as a
// broken page.
func (s *State) jumpToObject() {
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		return
	}
	row := s.shown[s.rowIdx]
	kindName := row.Value(model.KeyObjectKind)
	name := row.Value(model.KeyObjectName)
	if kindName == "" || name == "" {
		s.openDetail()
		return
	}
	if !s.navigateToObject(row.Value(model.KeyObjectAPI), kindName, row.Value(model.KeyObjectNamespace), name, false) {
		s.openDetail()
		s.status = kindName + " is not a kind this catalog browses; showing the event"
	}
}

// openLinkedObject jumps from a link in the detail panel to the related object
// and opens its detail drawer once found.
func (s *State) openLinkedObject(link model.Link) {
	if !s.navigateToObject("", link.Kind, link.Namespace, link.Name, true) {
		s.status = link.Kind + " is not in the catalog yet"
	}
}

// navigateToObject opens or switches to the tab for kindName in namespace, and
// selects name once its watch holds the row.
func (s *State) navigateToObject(apiVersion, kindName, namespace, name string, openPanel bool) bool {
	target, ok := s.kindForObject(apiVersion, kindName)
	if !ok {
		return false
	}
	nsValue := allNamespaces
	rowNS := namespace
	if target.ClusterScoped {
		rowNS = ""
	} else if namespace != "" {
		nsValue = namespace
	}
	s.openView(target.Name, nsValue)
	if s.kind != target.Name {
		return true
	}
	// Logs is opted into by the caller after this returns. A jump that only
	// opens the object must not keep a previous request to open logs.
	s.pendingSelect, s.pendingOpenDetail, s.pendingLogs, s.pendingSince = rowNS+"/"+name, openPanel, false, time.Now()
	s.status = "opened " + kindName + " " + name
	s.requestFrame()
	return true
}

// resolvePending chooses the object a jump asked for, once the tab's rows hold
// it. A tab waiting for an object that never arrives, one deleted since its
// event was written, gives up after a moment and says so.
func (s *State) resolvePending() {
	if s.pendingSelect == "" {
		return
	}
	for i := range s.shown {
		if s.shown[i].ID() != s.pendingSelect {
			continue
		}
		s.rowIdx, s.lastRowIdx = i, i
		s.selectedID = s.pendingSelect
		openPanel := s.pendingOpenDetail
		logs := s.pendingLogs
		s.pendingSelect, s.pendingOpenDetail, s.pendingLogs = "", false, false
		if openPanel {
			s.openDetail()
		}
		if logs {
			s.openLogsSelected()
		}
		s.status = "chose " + s.shown[i].Name
		return
	}
	if time.Since(s.pendingSince) > 5*time.Second {
		s.pendingSelect, s.pendingOpenDetail, s.pendingLogs = "", false, false
		s.status = "the object of that event is not in this list"
	}
}
