package app

// What a big table costs, measured rather than guessed: the M4 performance
// numbers come from here.
//
// The correctness test runs with the rest of `just ci`; the measurements are
// benchmarks, and one test that prints the numbers a person reads:
//
//	MISE=1 mise exec -- go test ./internal/app -run TestTenThousandCosts -v
//	mise exec -- go test ./internal/app -bench 'TenThousand' -benchmem
//
// The cluster tests at the bottom need KUBELENS_CLUSTER=1 like the rest of the
// real-cluster suite.

import (
	"context"
	"fmt"
	"hash/fnv"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// perfRows is the table the measurements use: the size a real cluster reaches
// in a busy namespace, and the size DESIGN §10 promises stays smooth.
const perfRows = 10000

// perfPodRows builds n rows shaped as the Pods table shows them: a name with a
// random suffix, a namespace, readiness, restarts, a node, and the age the
// column formats. Nothing here is a pod object: rows are what the data layer
// keeps, so this is what a ten-thousand-row table really holds.
func perfPodRows(n int) []model.Row {
	rows := make([]model.Row, n)
	now := time.Now()
	const node = "desktop-control-plane"
	for i := range rows {
		name := fmt.Sprintf("api-%d%02d%02d-%s", i, i%97, i%89, suffixOf(i))
		namespace := fmt.Sprintf("team-%02d", i%24)
		ready := "1/1"
		status := "Running"
		restarts := "0"
		switch i % 11 {
		case 3:
			status, ready = "CrashLoopBackOff", "0/1"
		case 7:
			status, ready, restarts = "Pending", "0/1", "3"
		case 9:
			ready, restarts = "2/2", fmt.Sprint(i%5)
		}
		// The cells of the Pods table, in its schema's order, as the data
		// layer lays them out: a fixture that built rows another way would
		// measure a representation the application never uses.
		rows[i] = model.NewRow(kube.PodsSchema, namespace, name, status,
			now.Add(-time.Duration(i%240)*time.Hour),
			fmt.Sprintf("%dm", i%600), ready, restarts, node,
		)
	}
	return rows
}

// suffixOf makes the name look like a ReplicaSet suffix does: five letters and
// two more, so sorting by name meets the same prefixes real names have.
func suffixOf(i int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz"
	var b [7]byte
	for j := range b {
		b[j] = alphabet[(i+j*7)%len(alphabet)]
	}
	return string(b[:])
}

// perfState is a window showing ten thousand pods, from a source that holds
// them but answers nothing else: what the filter, the sort and the table do to
// rows is what is measured, not how the rows arrived.
func perfState(tb testing.TB) *State {
	tb.Helper()
	rows := perfPodRows(perfRows)
	src := &fakeSource{rows: rows, namespaces: []string{"default"}}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "perf", Cluster: "perf", Server: "https://perf.example.com", Current: true}}, "perf", nil
	}, func(context.Context, string) (Source, error) { return src, nil })
	s.Start()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if s.phase == phaseLive {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if s.phase != phaseLive {
		tb.Fatalf("the test window did not come live: phase %v", s.phase)
	}
	s.kind = kube.KindPods
	s.rows = rows
	s.shown = nil
	s.rowsDirty = true
	s.refresh()
	return s
}

// refreshAll applies the filter and the sort over every row again, as a change
// of the query or of the sort does.
func (s *State) refreshAll() {
	s.rowsDirty = true
	s.refresh()
}

// TestTenThousandRowsFilterAndSort keeps the measurements honest: the numbers
// below are worth nothing if the big table is not the table the tests below
// check.
func TestTenThousandRowsFilterAndSort(t *testing.T) {
	s := perfState(t)
	if got := len(s.shown); got != perfRows {
		t.Fatalf("shown = %d rows, want %d", got, perfRows)
	}
	// Sorted by name: the order is strictly increasing, no row lost.
	if s.sortOrder.Column != model.KeyName {
		t.Fatalf("default sort = %q, want name", s.sortOrder.Column)
	}
	for i := 1; i < len(s.shown); i++ {
		if s.shown[i-1].Name > s.shown[i].Name {
			t.Fatalf("row %d %q sorts after %q", i, s.shown[i-1].Name, s.shown[i].Name)
		}
	}

	// A query keeps the rows whose name or namespace holds it, and no others.
	s.query = "team-0"
	s.refreshAll()
	team0 := len(s.shown)
	if team0 == 0 || team0 == perfRows {
		t.Fatalf("filter %q kept %d of %d rows", s.query, team0, perfRows)
	}
	for _, row := range s.shown {
		if !strings.Contains(row.Namespace, s.query) && !strings.Contains(row.Name, s.query) {
			t.Fatalf("row %s/%s does not hold %q", row.Namespace, row.Name, s.query)
		}
	}

	// Sorting by readiness is by the numbers of the ratios, not by the text.
	s.query = ""
	s.sortOrder = ui.SortOrder{Column: model.KeyReady, Descending: false}
	s.refreshAll()
	for i := 1; i < len(s.shown); i++ {
		if sortValueFor(s.shown[i-1], model.KeyReady) > sortValueFor(s.shown[i], model.KeyReady) {
			t.Fatalf("ready row %d sorts after row %d", i-1, i)
		}
	}
}

// sortValueFor is the number the sort compares for a row's column.
func sortValueFor(row model.Row, key string) float64 {
	v, _ := sortValue(row.Value(key))
	return v
}

// BenchmarkRefreshFilterTenThousand times one pass of the filter over ten
// thousand rows: what every keystroke in the filter costs.
func BenchmarkRefreshFilterTenThousand(b *testing.B) {
	for _, query := range []string{"", "api", "api-12", "api-1234"} {
		b.Run(fmt.Sprintf("query=%q", query), func(b *testing.B) {
			s := perfState(b)
			s.query = query
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				s.refreshAll()
			}
		})
	}
}

// BenchmarkSortTenThousand times a sort of ten thousand rows by one column:
// what clicking a header costs. Every column type is here because the
// comparison is not the same for all of them.
func BenchmarkSortTenThousand(b *testing.B) {
	for _, column := range []string{
		model.KeyName, model.KeyNamespace, model.KeyStatus,
		model.KeyReady, model.KeyRestarts, model.KeyAge,
	} {
		b.Run(column, func(b *testing.B) {
			s := perfState(b)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				s.sortOrder = ui.SortOrder{Column: column, Descending: i%2 == 1}
				s.sortApplied = ui.SortOrder{Column: "\x00"} // force the pass
				s.refresh()
			}
		})
	}
}

// BenchmarkFirstFrameTenThousand times the first frame of a ten-thousand-row
// table: layout and paint of what is on screen, not of every row.
func BenchmarkFirstFrameTenThousand(b *testing.B) {
	s := perfState(b)
	ui.Render(s.View, 1440, 900, 1) // warm the caches a first frame fills
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ui.Render(s.View, 1440, 900, 1)
	}
}

// BenchmarkScrollTenThousand times frames of a table being scrolled: what a
// wheel does to the window while ten thousand rows sit behind it.
func BenchmarkScrollTenThousand(b *testing.B) {
	s := perfState(b)
	tt := ui.NewTester(s.View, 1440, 900)
	tt.Frame() // settle: later frames are the ones a scroll repaints
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.Scroll(720, 500, 0, 48)
		tt.Frame()
	}
}

// TestTenThousandRowBytes measures what the rows alone hold, before a table or
// a frame adds anything: the part a per-row representation change can move. It
// is its own test so the allocation history it leaves cannot shift the frame
// times TestTenThousandCosts measures:
//
//	KUBELENS_PERF=1 mise exec -- go test ./internal/app -run TestTenThousandRowBytes -v
func TestTenThousandRowBytes(t *testing.T) {
	if os.Getenv("KUBELENS_PERF") == "" {
		t.Skip("set KUBELENS_PERF=1 to measure the rows of a ten-thousand-row table")
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	rows := perfPodRows(perfRows)
	runtime.GC()
	runtime.ReadMemStats(&after)
	t.Logf("rows alone: %.0f B/row (%d KiB for %d rows)",
		float64(after.HeapAlloc-before.HeapAlloc)/perfRows, (after.HeapAlloc-before.HeapAlloc)/1024, perfRows)
	runtime.KeepAlive(rows)
}

// TestTenThousandCosts prints the numbers in the form a person reads, and is
// the measurement behind DESIGN §10:
//
//	KUBELENS_PERF=1 mise exec -- go test ./internal/app -run TestTenThousandCosts -v
func TestTenThousandCosts(t *testing.T) {
	if os.Getenv("KUBELENS_PERF") == "" {
		t.Skip("set KUBELENS_PERF=1 to measure a ten-thousand-row table")
	}
	var out []string
	line := func(format string, args ...any) {
		text := fmt.Sprintf(format, args...)
		t.Log(text)
		out = append(out, text)
	}

	// Rows into the table, and the first frame that shows them.
	{
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		s := perfState(t)
		start := time.Now()
		ui.Render(s.View, 1440, 900, 1)
		first := time.Since(start)
		runtime.GC()
		runtime.ReadMemStats(&after)
		perRow := float64(after.HeapAlloc-before.HeapAlloc) / perfRows
		line("rows=%d first frame=%.1fms heap per row=%.0f B (%d KiB for the table)",
			perfRows, ms(first), perRow, (after.HeapAlloc-before.HeapAlloc)/1024)

		// Every sort, as a header click costs it.
		for _, column := range []string{model.KeyName, model.KeyNamespace, model.KeyStatus, model.KeyReady, model.KeyRestarts, model.KeyAge} {
			s.sortOrder, s.sortApplied = ui.SortOrder{Column: column}, ui.SortOrder{Column: "\x00"}
			start := time.Now()
			s.refresh()
			line("sort %-10s %.1fms", column, ms(time.Since(start)))
		}

		// Typing a filter, one keystroke at a time.
		s.sortOrder, s.sortApplied = ui.SortOrder{Column: model.KeyName}, ui.SortOrder{Column: "\x00"}
		s.refresh()
		typed := ""
		var worst time.Duration
		var total time.Duration
		for _, r := range "api-1234" {
			typed += string(r)
			s.query = typed
			start := time.Now()
			s.refreshAll()
			d := time.Since(start)
			total += d
			if d > worst {
				worst = d
			}
			line("filter %-10q %.1fms (%d rows)", typed, ms(d), len(s.shown))
		}
		line("filter keystrokes: %d, average %.1fms, worst %.1fms", len("api-1234"), ms(total/time.Duration(len("api-1234"))), ms(worst))
	}

	// Scrolling: a thousand frames, the distribution a person feels.
	{
		s := perfState(t)
		tt := ui.NewTester(s.View, 1440, 900)
		tt.Frame()
		// A scroll that does not move what is drawn would make every frame
		// below free and the numbers meaningless: check the picture changes.
		before := digest(tt.Image())
		tt.Scroll(720, 500, 0, 48)
		tt.Frame()
		if digest(tt.Image()) == before {
			t.Fatal("scrolling changed nothing on screen: the frames below measure nothing")
		}
		const frames = 1000
		durations := make([]time.Duration, 0, frames)
		moved := 0
		for i := 0; i < frames; i++ {
			was := digest(tt.Image())
			start := time.Now()
			tt.Scroll(720, 500, 0, 48)
			tt.Frame()
			durations = append(durations, time.Since(start))
			if digest(tt.Image()) != was {
				moved++
			}
		}
		if moved < frames/2 {
			t.Fatalf("only %d of %d frames changed while scrolling", moved, frames)
		}
		sorted := append([]time.Duration(nil), durations...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		var worst time.Duration
		over16 := 0
		for _, d := range durations {
			if d > worst {
				worst = d
			}
			if d > 16*time.Millisecond {
				over16++
			}
		}
		line("scroll %d frames (all but %d redrawn): p50=%.2fms p95=%.2fms p99=%.2fms worst=%.2fms over16ms=%d",
			frames, frames-moved,
			ms(sorted[frames/2]),
			ms(sorted[frames*95/100]),
			ms(sorted[frames*99/100]),
			ms(worst), over16)
	}

	if dir := os.Getenv("KUBELENS_PERF_OUT"); dir != "" {
		path := filepath.Join(dir, "perf.txt")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		text := ""
		for _, l := range out {
			text += l + "\n"
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", path)
	}
}

// ms is a duration in milliseconds, for the lines above.
func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// digest fingerprints a frame, to tell whether what is drawn changed.
func digest(img *image.RGBA) uint64 {
	h := fnv.New64a()
	h.Write(img.Pix)
	return h.Sum64()
}

// TestTableColumnsAreNotRebuiltEveryFrame holds the one per-frame allocation
// the M4 measurements found: the view asks for the columns every frame, so they
// are built again only when the kind, the namespace or the hidden columns
// change.
func TestTableColumnsAreNotRebuiltEveryFrame(t *testing.T) {
	s := perfState(t)
	first := s.columns()
	if len(first) == 0 {
		t.Fatal("the table has no columns")
	}
	if again := s.columns(); &first[0] != &again[0] {
		t.Fatal("the columns were built a second time for the same table")
	}

	// Hiding one builds them again, one shorter, and the shorter list is the
	// one the table then keeps.
	s.toggleColumn(model.KeyNode)
	hidden := s.columns()
	if len(hidden) != len(first)-1 {
		t.Fatalf("%d columns after hiding one of %d", len(hidden), len(first))
	}
	if again := s.columns(); &hidden[0] != &again[0] {
		t.Fatal("the columns were built again with nothing changed")
	}

	// Showing it again gives the first list back, column for column.
	s.toggleColumn(model.KeyNode)
	restored := s.columns()
	if len(restored) != len(first) {
		t.Fatalf("%d columns after showing one again, want %d", len(restored), len(first))
	}
	for i := range restored {
		if restored[i].ID != first[i].ID {
			t.Fatalf("column %d is %s, want %s", i, restored[i].ID, first[i].ID)
		}
	}

	// Another kind has its own columns.
	s.setKind(kube.KindServices)
	services := s.columns()
	if len(services) == 0 || services[len(services)-1].ID == first[len(first)-1].ID && len(services) == len(first) {
		t.Fatalf("services' columns look like pods': %v", services)
	}
}
