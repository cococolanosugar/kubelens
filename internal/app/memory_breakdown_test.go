package app

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Where the window's memory goes, measured rather than guessed: what it holds
// before it is connected, what a connection adds (informers, rows, columns),
// what the detail panel adds, what a log ring filled to its ceiling costs, and
// what a second pane costs. It is a measurement, so it runs only when asked
// for, and it reads the heap without drawing frames: an offscreen frame costs
// some 6 MiB of its own (the frame buffer), which would drown the steps.
//
//	KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 mise exec -- go test ./internal/app -run TestMemoryBreakdown -v
func TestMemoryBreakdown(t *testing.T) {
	if os.Getenv("KUBELENS_MEMORY") == "" {
		t.Skip("measures memory: set KUBELENS_MEMORY=1 to run it")
	}
	realClusterSkip(t)

	s := New()
	defer s.Close()
	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}

	base := heap()
	s.Start()
	waitSynced(t, s, 30*time.Second)
	if len(s.shown) == 0 {
		t.Fatal("the cluster has no rows to measure with")
	}
	connected := heap()

	s.rowIdx = 0
	s.selectRow()
	s.openDetail()
	detailed := heap()

	pod := s.shown[0]
	s.openLogs(pod.Namespace, pod.Name)
	tab := s.currentLogTab()
	if tab == nil {
		t.Fatal("no log tab opened")
	}
	line := "2026-11-26T00:31:02.123456789Z INFO handler finished in 12ms request=abc"
	batch := make([]string, 0, logBatchLines)
	for i := 0; i < maxLogLines; i++ {
		batch = append(batch, fmt.Sprintf("%s id=%d", line, i))
		if len(batch) == logBatchLines {
			tab.append(batch)
			batch = batch[:0]
		}
	}
	if len(batch) > 0 {
		tab.append(batch)
	}
	if len(tab.lines) != maxLogLines {
		t.Fatalf("the ring holds %d lines, want %d", len(tab.lines), maxLogLines)
	}
	logged := heap()

	s.toggleSplit()
	split := heap()

	type row struct {
		what   string
		total  uint64
		change int64
	}
	rows := []row{
		{"the window, not connected", base, 0},
		{"+ connected: informers, rows, columns", connected, int64(connected) - int64(base)},
		{"+ the detail panel open", detailed, int64(detailed) - int64(connected)},
		{"+ a log ring filled to " + fmt.Sprint(maxLogLines), logged, int64(logged) - int64(detailed)},
		{"+ split in two panes", split, int64(split) - int64(connected)},
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-46s %10s %10s\n", "the window's heap", "MiB", "change")
	for _, r := range rows {
		fmt.Fprintf(&b, "%-46s %10.2f %+10.2f\n", r.what, float64(r.total)/(1<<20), float64(r.change)/(1<<20))
	}
	t.Log("\n" + b.String())
}
