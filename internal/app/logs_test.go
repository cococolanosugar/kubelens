package app

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// The log dock reads a container's logs off the main thread and shows them
// under the table: these tests run that chain with a scripted cluster and a
// scripted stream, so they need neither.

// logStream is one stream the fake cluster opened: lines the tab reads, closed
// when the tab stops reading it.
type logStream struct {
	mu   sync.Mutex
	gone bool
	pipe *io.PipeReader
	stop chan struct{}
}

func (s *logStream) Read(p []byte) (int, error) { return s.pipe.Read(p) }

func (s *logStream) Close() error {
	s.mu.Lock()
	if s.gone {
		s.mu.Unlock()
		return nil
	}
	s.gone = true
	s.mu.Unlock()
	close(s.stop)
	return s.pipe.Close()
}

func (s *logStream) closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gone
}

// fakeLogs is a cluster that answers with containers and logs: the pods of the
// source it wraps, scripted containers, and lines per container.
type fakeLogs struct {
	*fakeSource
	containers []kube.Container
	lines      map[string][]string
	err        error
	// hold keeps a stream open after its lines, so a test can see it closed.
	hold bool

	mu      sync.Mutex
	opened  []kube.LogOptions
	streams []*logStream
}

func (f *fakeLogs) PodContainers(context.Context, string, string) ([]kube.Container, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.containers, nil
}

func (f *fakeLogs) OpenLogs(ctx context.Context, o kube.LogOptions) (io.ReadCloser, error) {
	f.mu.Lock()
	f.opened = append(f.opened, o)
	stream := &logStream{stop: make(chan struct{})}
	f.streams = append(f.streams, stream)
	lines, err, hold := f.lines[o.Container], f.err, f.hold
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	stream.pipe = pr
	go func() {
		for _, line := range lines {
			if _, err := io.WriteString(pw, line+"\n"); err != nil {
				return
			}
		}
		if !hold {
			pw.Close()
		}
	}()
	// A real stream ends when its context does; this one does the same, so a
	// tab that stops reading it leaves nothing behind.
	go func() {
		select {
		case <-ctx.Done():
			pw.CloseWithError(ctx.Err())
		case <-stream.stop:
		}
	}()
	return stream, nil
}

// waitClosed waits for the fake cluster to see the stream opened i closed.
func waitClosed(t *testing.T, src *fakeLogs, i int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if src.streamClosed(i) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the stream opened %d is still open", i)
}

// openedStreams lists what the tab asked the cluster for, in order.
func (f *fakeLogs) openedStreams() []kube.LogOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]kube.LogOptions(nil), f.opened...)
}

// streamClosed reports whether the stream opened i was closed.
func (f *fakeLogs) streamClosed(i int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return i >= 0 && i < len(f.streams) && f.streams[i].closed()
}

// logsDialer answers every connect with the same cluster, as a context switch
// opens another connection to the same test cluster.
type logsDialer struct{ src Source }

func (d *logsDialer) connect(context.Context, string) (Source, error) { return d.src, nil }

// testLogsState is a live window over a cluster whose pods stream scripted
// logs: the first container writes three lines, the second one.
func testLogsState(t *testing.T) (*State, *fakeLogs) {
	t.Helper()
	src := &fakeLogs{
		fakeSource: &fakeSource{rows: testPods(), namespaces: []string{"default", "kube-system"}},
		containers: []kube.Container{
			{Name: "app", Image: "ghcr.io/example/app:1", Restarts: 7},
			{Name: "sidecar", Image: "ghcr.io/example/sidecar:1", Ready: true},
		},
		lines: map[string][]string{
			"app": {
				"2026-11-26T00:31:02.123456789Z starting",
				"2026-11-26T00:31:03.000000001Z listening on :8080",
				"2026-11-26T00:31:04.000000000Z handler failed: boom",
			},
			"sidecar": {"2026-11-26T00:31:05.000000000Z sidecar ready"},
		},
	}
	s := newState(func() ([]kube.Context, string, error) {
		return []kube.Context{{Name: "dev", Cluster: "dev"}}, "dev", nil
	}, (&logsDialer{src: src}).connect)
	s.Start()
	waitLive(t, s)
	return s, src
}

// waitLogs flushes what the streams brought until done answers true.
func waitLogs(t *testing.T, s *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.flush()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the log did not arrive")
}

func TestOpeningLogsReadsThePodsFirstContainer(t *testing.T) {
	s, src := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	if tab == nil {
		t.Fatal("no log tab opened")
	}
	if !s.dockOpen {
		t.Error("the dock stayed hidden with a log open")
	}
	waitLogs(t, s, func() bool { return tab.ended })

	opened := src.openedStreams()
	if len(opened) != 1 {
		t.Fatalf("%d streams opened, want 1: %+v", len(opened), opened)
	}
	want := kube.LogOptions{
		Namespace: "default", Pod: "api-7d9f2c-2kx", Container: "app", TailLines: logTailLines,
	}
	if opened[0] != want {
		t.Errorf("opened %+v, want %+v", opened[0], want)
	}
	if len(tab.lines) != 3 {
		t.Fatalf("%d lines, want 3: %q", len(tab.lines), tab.lines)
	}
	if got := tab.lines[1]; got != "2026-11-26T00:31:03.000000001Z listening on :8080" {
		t.Errorf("second line %q", got)
	}
	if len(tab.shown) != 3 || tab.shown[0] != 0 || tab.shown[2] != 2 {
		t.Errorf("filter shows %v, want every line", tab.shown)
	}
	if tab.container != "app" || tab.applied != "app" {
		t.Errorf("container %q applied %q, want app", tab.container, tab.applied)
	}
}

func TestTheDockShowsTheLinesAndHidesWhatTheFilterRejects(t *testing.T) {
	s, _ := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return tab.ended })

	tt := ui.NewTester(s.View, 1440, 900)
	for _, want := range []string{"Logs · api-7d9f2c-2kx", "starting", "listening on :8080", "3 lines"} {
		if !tt.HasText(want) {
			t.Errorf("the view does not show %q; texts %q", want, tt.Texts())
		}
	}

	tab.filter = "listening"
	tt = ui.NewTester(s.View, 1440, 900)
	if tt.HasText("handler failed") {
		t.Error("a line the filter rejects is still shown")
	}
	if !tt.HasText("listening on :8080") {
		t.Errorf("the matching line is not shown; texts %q", tt.Texts())
	}
	if !tt.HasText("1 shown") {
		t.Errorf("the dock does not say how many lines the filter keeps; texts %q", tt.Texts())
	}
}

func TestCtrlShiftLOpensTheChosenPodsLogs(t *testing.T) {
	s, src := testLogsState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyL)
	waitLogs(t, s, func() bool {
		opened := src.openedStreams()
		return len(opened) == 1 && opened[0].Pod == "api-7d9f2c-2kx"
	})
	if got := s.currentLogTab().namespace; got != "default" {
		t.Errorf("logs opened in %q, want default", got)
	}
}

func TestTheLogsButtonReadsTheChosenPod(t *testing.T) {
	s, src := testLogsState(t)
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("api-7d9f2c-2kx"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Logs"); err != nil {
		t.Fatal(err)
	}
	waitLogs(t, s, func() bool { return len(src.openedStreams()) == 1 })
}

func TestChoosingAnotherContainerRestartsTheStream(t *testing.T) {
	s, src := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return len(src.openedStreams()) == 1 && !tab.opening })

	tab.container = "sidecar"
	s.applyLogControls(tab)
	waitLogs(t, s, func() bool { return tab.ended && len(src.openedStreams()) == 2 })
	if got := src.openedStreams()[1].Container; got != "sidecar" {
		t.Errorf("second stream reads %q, want sidecar", got)
	}
	if !src.streamClosed(0) {
		t.Error("the stream of the container left behind is still open")
	}
	if len(tab.lines) != 1 || !strings.Contains(tab.lines[0], "sidecar ready") {
		t.Errorf("the tab kept %q, want only the new container's line", tab.lines)
	}
}

func TestPreviousReadsTheLastRunOfTheContainer(t *testing.T) {
	s, src := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return len(src.openedStreams()) == 1 && !tab.opening })

	tab.previous = true
	s.applyLogControls(tab)
	waitLogs(t, s, func() bool { return len(src.openedStreams()) == 2 })
	if !src.openedStreams()[1].Previous {
		t.Error("the previous-run stream did not ask for the previous run")
	}
	if !strings.Contains(tab.tabLabel(), "previous") {
		t.Errorf("the tab label %q does not say it reads the previous run", tab.tabLabel())
	}
}

func TestPausedLogsDropWhatTheContainerWrites(t *testing.T) {
	tab := &logTab{chunks: make(chan logBatch, 4), paused: true}
	tab.send(logBatch{lines: []string{"a", "b"}}, nil)
	tab.drain()
	if len(tab.lines) != 0 {
		t.Errorf("a paused tab kept %q", tab.lines)
	}
	tab.paused = false
	tab.send(logBatch{lines: []string{"c"}}, nil)
	tab.drain()
	if len(tab.lines) != 1 || tab.lines[0] != "c" {
		t.Errorf("after resuming the tab holds %q, want c", tab.lines)
	}
}

// TestTheLinesArriveWhileTheContainerIsQuiet is the reason the batching waits
// on a tick as well as on more lines: a container that writes and then goes
// quiet — a web server between requests, a pod that printed its banner — would
// otherwise keep what it wrote until it wrote the next line, which may be hours
// later. The stream here writes its lines and is left open and silent.
func TestTheLinesArriveWhileTheContainerIsQuiet(t *testing.T) {
	s, src := testLogsState(t)
	src.hold = true
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return len(src.openedStreams()) == 1 && !tab.opening })

	start := time.Now()
	for len(tab.lines) < 3 {
		s.flush()
		if time.Since(start) > 250*time.Millisecond {
			t.Fatalf("after %v the tab holds %d lines, want the 3 the container wrote", time.Since(start), len(tab.lines))
		}
		time.Sleep(time.Millisecond)
	}
	if tab.ended {
		t.Error("the tab says the stream ended while the container is still open")
	}
	if len(tab.lines) != 3 {
		t.Errorf("the tab holds %q, want the 3 lines and no mark", tab.lines)
	}
}

// TestAWindowThatFellBehindSaysSo: a batch the window is too far behind to take
// is dropped rather than queued, which keeps the container's stream moving; the
// tab then carries the count to the next batch it does take, so the log says it
// missed lines instead of looking whole.
func TestAWindowThatFellBehindSaysSo(t *testing.T) {
	tab := &logTab{chunks: make(chan logBatch, 1)}
	if !sendLog(tab.chunks, logBatch{lines: []string{"first"}}, nil) {
		t.Fatal("an empty channel refused a batch")
	}
	if sendLog(tab.chunks, logBatch{lines: []string{"lost"}}, nil) {
		t.Fatal("a full channel took another batch")
	}
	tab.drain()
	if !sendLog(tab.chunks, logBatch{lines: []string{"after"}, dropped: 1}, nil) {
		t.Fatal("the drained channel refused a batch")
	}
	tab.drain()
	want := []string{"first", "── 1 lines dropped: the window fell behind ──", "after"}
	if len(tab.lines) != len(want) {
		t.Fatalf("the tab holds %q, want %q", tab.lines, want)
	}
	for i := range want {
		if tab.lines[i] != want[i] {
			t.Errorf("line %d is %q, want %q", i, tab.lines[i], want[i])
		}
	}
	if !isLogMark(tab.lines[1]) {
		t.Errorf("the dropped-lines line %q does not read as the tab's own mark", tab.lines[1])
	}
	if len(tab.shown) != len(want) {
		t.Errorf("the filter keeps %v, want every line including the mark", tab.shown)
	}
}

// TestTheTabLabelNamesTheContainerOfAMultiContainerPod: the dock says which
// container a tab reads, and marks an init container, because a pod with two
// containers otherwise shows the same label whichever one is read.
func TestTheTabLabelNamesTheContainer(t *testing.T) {
	tab := &logTab{
		pod: "api-7d9f2c-2kx",
		containers: []kube.Container{
			{Name: "wait-for-db", Init: true},
			{Name: "app"},
			{Name: "sidecar"},
		},
	}
	tab.container, tab.applied = "app", "app"
	if got, want := tab.tabLabel(), "Logs · api-7d9f2c-2kx/app"; got != want {
		t.Errorf("label %q, want %q", got, want)
	}
	tab.container, tab.applied = "wait-for-db", "wait-for-db"
	if got, want := tab.tabLabel(), "Logs · api-7d9f2c-2kx/wait-for-db (init)"; got != want {
		t.Errorf("label %q, want %q", got, want)
	}
	tab.previous = true
	if got, want := tab.tabLabel(), "Logs · api-7d9f2c-2kx/wait-for-db (init) (previous)"; got != want {
		t.Errorf("label %q, want %q", got, want)
	}
	// A pod with one container needs no container in its label.
	tab.pod, tab.containers, tab.previous = "solo", []kube.Container{{Name: "app"}}, false
	if got, want := tab.tabLabel(), "Logs · solo"; got != want {
		t.Errorf("label %q, want %q", got, want)
	}
}

func TestLeavingTheClusterClosesTheOpenLogs(t *testing.T) {
	s, src := testLogsState(t)
	src.hold = true
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return !tab.opening })

	s.connect("dev")
	s.flush()
	if len(s.tabs) != 0 || s.dockOpen {
		t.Errorf("a reconnected window kept %d tabs, dock %v", len(s.tabs), s.dockOpen)
	}
	waitClosed(t, src, 0)
}

func TestClosingATabStopsItsStream(t *testing.T) {
	s, src := testLogsState(t)
	src.hold = true
	s.openLogs("default", "api-7d9f2c-2kx")
	waitLogs(t, s, func() bool { return !s.currentLogTab().opening })

	s.closeTab(0)
	if len(s.tabs) != 0 || s.dockOpen {
		t.Errorf("after closing the tab: %d tabs, dock %v", len(s.tabs), s.dockOpen)
	}
	waitClosed(t, src, 0)
}

func TestALogTabDropsTheOldestLinesAtItsLimit(t *testing.T) {
	tab := &logTab{}
	lines := make([]string, maxLogLines+5)
	for i := range lines {
		lines[i] = "x"
	}
	tab.append(lines)
	if len(tab.lines) != maxLogLines {
		t.Errorf("%d lines kept, want %d", len(tab.lines), maxLogLines)
	}
	if tab.first != 5 {
		t.Errorf("first line %d, want 5: the oldest five were dropped", tab.first)
	}
	if len(tab.shown) != maxLogLines || tab.shown[0] != 5 {
		t.Errorf("filter keeps %d lines from %d, want %d from 5", len(tab.shown), firstOf(tab.shown), maxLogLines)
	}
}

// firstOf reads the first number of shown, or -1.
func firstOf(shown []int) int {
	if len(shown) == 0 {
		return -1
	}
	return shown[0]
}

func TestDroppingLinesKeepsTheFilterInStep(t *testing.T) {
	tab := &logTab{}
	tab.append([]string{"keep a", "drop b", "keep c", "drop d", "keep e"})
	tab.refilter("keep")
	if len(tab.shown) != 3 || tab.shown[2] != 4 {
		t.Fatalf("filter shows %v, want the three lines kept", tab.shown)
	}
	tab.drop(2)
	if tab.first != 2 || len(tab.lines) != 3 {
		t.Fatalf("after dropping two: first %d, %d lines", tab.first, len(tab.lines))
	}
	if len(tab.shown) != 2 || tab.shown[0] != 2 {
		t.Errorf("filter shows %v, want the two lines above the drop", tab.shown)
	}
	tab.append([]string{"keep f"})
	if last := tab.shown[len(tab.shown)-1]; last != 5 {
		t.Errorf("the new line is numbered %d, want 5", last)
	}
	line, ok := tab.line(2)
	if !ok || line != "keep c" {
		t.Errorf("line 2 is %q, want keep c", line)
	}
}

func TestSplitLogStampShowsTheTimeTheClusterStamped(t *testing.T) {
	stamp, message := splitLogStamp("2026-11-26T00:31:03.123456789Z listening on :8080")
	if stamp != "00:31:03.123" {
		t.Errorf("stamp %q, want 00:31:03.123", stamp)
	}
	if message != "listening on :8080" {
		t.Errorf("message %q, want the line without its stamp", message)
	}
	if stamp, message := splitLogStamp("no stamp here"); stamp != "" || message != "no stamp here" {
		t.Errorf("a line without a stamp became %q, %q", stamp, message)
	}
}

func TestLogsAllContainersSinceAndContextFind(t *testing.T) {
	s, src := testLogsState(t)
	s.openLogs("default", "api-7d9f2c-2kx")
	tab := s.currentLogTab()
	waitLogs(t, s, func() bool { return !tab.opening })

	// Switch to All containers + 15m since window.
	tab.container = allContainersChoice
	tab.since = "15m"
	s.applyLogControls(tab)
	waitLogs(t, s, func() bool { return !tab.opening && len(tab.lines) >= 4 })

	opened := src.openedStreams()
	lastTwo := opened[len(opened)-2:]
	for _, opts := range lastTwo {
		if opts.SinceSeconds != 900 {
			t.Errorf("SinceSeconds = %d, want 900", opts.SinceSeconds)
		}
	}
	joined := strings.Join(tab.lines, "\n")
	if !strings.Contains(joined, "[app] ") || !strings.Contains(joined, "[sidecar] ") {
		t.Fatalf("merged log stream missing container tags:\n%s", joined)
	}

	// Context mode preserves all lines while matchCounter + jumpMatch step through hits.
	tab.filter = "starting|ready"
	tab.filterRegex = true
	tab.contextMode = true
	tab.refilter(tab.filter)
	if len(tab.shown) != len(tab.lines) {
		t.Fatalf("context mode hid lines: shown=%d total=%d", len(tab.shown), len(tab.lines))
	}
	if got := tab.matchCounter(); got != "1/2" {
		t.Fatalf("matchCounter = %q, want 1/2", got)
	}
	tab.jumpMatch(1)
	if got := tab.matchCounter(); got != "2/2" {
		t.Fatalf("after Next matchCounter = %q, want 2/2", got)
	}
	if tab.follow {
		t.Error("jumpMatch should pause follow mode so the jumped match stays visible")
	}
	tab.jumpMatch(-1)
	if got := tab.matchCounter(); got != "1/2" {
		t.Fatalf("after Prev matchCounter = %q, want 1/2", got)
	}
}
