package app

// stateDock is the bottom-dock partition of State: open stream tabs, dock
// layout, and the channels that carry newly opened logs / terminals /
// port-forwards. Embedded so s.tabs, s.dockOpen, and the channels stay
// promoted.
//
// flushStreams (logs.go) drains openings and the per-tab readers, then
// terminals and forwards. Action / apply / dialog drains stay on the main
// flush path so edit workflows are not buried inside the dock helper.
type stateDock struct {
	tabs     []dockTab
	tab      int
	dockOpen bool
	dockFull bool
	dockPct  float32

	openings chan logOpened
	execs    chan termOpened
	forwards chan forwardOpened
}
