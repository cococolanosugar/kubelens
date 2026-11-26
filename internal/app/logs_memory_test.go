package app

import (
	"fmt"
	"os"
	"runtime"
	"testing"
)

// The log ring's ceiling, measured rather than guessed: a tab that is filled to
// maxLogLines is the worst case the dock can cost, and the window has a budget.
// It is a measurement, so it runs only when asked for
// (KUBELENS_MEMORY=1), and prints what it cost rather than asserting a byte
// count a runtime version may nudge.
func TestTheFilledRingCostsWhatItCosts(t *testing.T) {
	if os.Getenv("KUBELENS_MEMORY") == "" {
		t.Skip("measures memory: set KUBELENS_MEMORY=1 to run it")
	}
	var tab logTab
	// A line of the shape a container writes: a stamp, a level, a message.
	line := "2026-11-26T00:31:02.123456789Z INFO handler finished in 12ms request=abc"
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	lines := make([]string, 0, logBatchLines)
	for i := 0; i < maxLogLines; i++ {
		lines = append(lines, fmt.Sprintf("%s id=%d", line, i))
		if len(lines) == logBatchLines {
			tab.append(lines)
			lines = lines[:0]
		}
	}
	if len(lines) > 0 {
		tab.append(lines)
	}
	if len(tab.lines) != maxLogLines {
		t.Fatalf("the ring holds %d lines, want %d", len(tab.lines), maxLogLines)
	}
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(tab.lines)
	held := int64(after.HeapAlloc - before.HeapAlloc)
	perLine := float64(held) / float64(len(tab.lines))
	t.Logf("%d lines: heap %d KiB, %.0f B per line, ceiling %.1f MiB",
		len(tab.lines), held/1024, perLine, perLine*float64(len(tab.lines))/(1<<20))
}
