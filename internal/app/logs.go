package app

import (
	"bufio"
	"context"
	"fmt"
	"io"

	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/kube"
)

// maxLogLines bounds what one tab keeps: the newest lines, the oldest dropped.
// A hundred thousand lines is more than a screen of reading after something
// went wrong, and small enough to filter in a frame.
const maxLogLines = 100_000

// logTailLines is how much of a container's earlier output a tab asks for
// before it follows: enough to see why a pod restarted, not the whole history.
const logTailLines = 300

// logBatchLines is how many lines a batch carries before the reader hands it to
// the main thread, so a chatty container costs one hand-off per hundred-odd
// lines rather than one per line.
const logBatchLines = 128

// logFlushEvery is how long a line may wait in the reader before it goes out:
// a quiet container writes a line every second, and a tab that showed it a
// minute later would be useless.
const logFlushEvery = 50 * time.Millisecond

// logQueuedBatches bounds what a stream may queue for a window that is behind.
const logQueuedBatches = 512

// LogSource is a Source that can read container logs. The window takes the
// connection as one when it answers these two calls, so a test source without
// them simply has no logs.
type LogSource interface {
	// PodContainers lists the containers of a pod, for the tab's choice.
	PodContainers(ctx context.Context, namespace, pod string) ([]kube.Container, error)
	// OpenLogs opens a following stream of one container's logs.
	OpenLogs(ctx context.Context, o kube.LogOptions) (io.ReadCloser, error)
}

// logTab is one log stream in the dock: a pod's container, followed or paused,
// with the newest lines it wrote and the filter over them.
type logTab struct {
	namespace string
	pod       string

	containers []kube.Container
	container  string // the container the controls show
	applied    string // the container the stream reads
	previous   bool   // read the last run of the container
	// previousApplied is what the stream was last opened with, so a toggle
	// restarts it as a container choice does.
	previousApplied bool

	// The ring of lines, numbered from first so an index the filter kept stays
	// right as the oldest lines drop. The cluster stamps every line with its
	// time, which the tab shows or hides.
	lines []string
	first int
	shown []int
	// filter is what the controls typed, and filterApplied is the query shown
	// was computed for; scanned is the first line the filter has not seen, so a
	// new line joins the filter without rescanning the buffer.
	filter        string
	filterApplied string
	scanned       int

	follow     bool
	paused     bool
	timestamps bool
	wrap       bool

	// chunks carries what the stream reads to the main thread. It is a fresh
	// channel per stream: a stream a container switch left behind writes to the
	// channel it began with, which nothing reads, and drops what will not fit
	// rather than wait for a reader that will never come.
	chunks  chan logBatch
	stop    context.CancelFunc
	opening bool
	err     string
	ended   bool

	list ui.ListState
}

// logBatch is what a log reader brings the main thread: lines it just read, or
// the end of the stream and why it ended. Dropped counts the lines the window
// was too far behind to take before these, so a tab can say it missed some.
type logBatch struct {
	lines   []string
	dropped int
	end     bool
	err     string
}

// logOpened is a stream a background call opened, waiting for the main thread to
// read it. Opening reads the pod for its containers first, so it cannot happen
// in the frame that asked for the logs.
type logOpened struct {
	gen        int
	tab        *logTab
	chunks     chan logBatch
	containers []kube.Container
	container  string
	stream     io.ReadCloser
	err        error
}

// logSource reports the live connection as a log reader, when it is one.
func (s *State) logSource() (LogSource, bool) {
	src, ok := s.src.(LogSource)
	return src, ok
}

// currentLog is the tab the dock shows.
func (s *State) currentLog() *logTab {
	if s.logTab < 0 || s.logTab >= len(s.logs) {
		return nil
	}
	return s.logs[s.logTab]
}

// openLogs reads a pod's logs in the tab it already has, or in a new one. A pod
// keeps one tab: asking again for the same pod shows what was read before.
func (s *State) openLogs(namespace, pod string) {
	if namespace == "" || pod == "" {
		return
	}
	for i, tab := range s.logs {
		if tab.namespace == namespace && tab.pod == pod {
			s.logTab, s.dockOpen = i, true
			return
		}
	}
	if _, ok := s.logSource(); !ok {
		s.status = "logs need a live cluster"
		return
	}
	tab := &logTab{
		namespace:  namespace,
		pod:        pod,
		follow:     true,
		wrap:       true,
		timestamps: true,
	}
	s.logs = append(s.logs, tab)
	s.logTab, s.dockOpen = len(s.logs)-1, true
	s.startLogs(tab, "", false)
	s.status = "reading logs of " + pod
}

// openLogsSelected reads the logs of the chosen row, when it is a pod.
func (s *State) openLogsSelected() {
	if s.kind != kube.KindPods {
		s.status = "logs read pods: choose one in the catalog"
		return
	}
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		s.status = "choose a pod first"
		return
	}
	row := s.shown[s.rowIdx]
	s.openLogs(row.Namespace, row.Name)
}

// startLogs opens a tab's stream in the background: the pod's containers first,
// then the logs of the one chosen, which is the first when none is. Opening on a
// tab that reads another container stops that stream first.
func (s *State) startLogs(tab *logTab, container string, previous bool) {
	src, ok := s.logSource()
	if !ok {
		tab.err = "no cluster to read logs from"
		return
	}
	tab.stopLogs()
	tab.applied, tab.previousApplied = container, previous
	tab.opening, tab.err, tab.ended = true, "", false
	chunks := make(chan logBatch, logQueuedBatches)
	tab.chunks = chunks
	ctx, cancel := context.WithCancel(s.ctx)
	tab.stop = cancel
	gen := s.gen
	namespace, pod := tab.namespace, tab.pod
	go func() {
		opened := logOpened{gen: gen, tab: tab, chunks: chunks}
		containers, err := src.PodContainers(ctx, namespace, pod)
		if err == nil {
			opened.containers = containers
			chosen := container
			if chosen == "" && len(containers) > 0 {
				chosen = containers[0].Name
			}
			opened.container = chosen
			opened.stream, err = src.OpenLogs(ctx, kube.LogOptions{
				Namespace: namespace,
				Pod:       pod,
				Container: chosen,
				TailLines: logTailLines,
				Previous:  previous,
			})
		}
		opened.err = err
		s.openings <- opened
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

// stopLogs stops the stream a tab reads, if one is open.
func (t *logTab) stopLogs() {
	if t.stop != nil {
		t.stop()
		t.stop = nil
	}
	t.opening = false
}

// applyOpened takes a stream the background opened. A stream that arrives for
// another cluster, or for a tab that was closed meanwhile, is closed here: a
// stream must not outlive what asked for it.
func (s *State) applyOpened(o logOpened) {
	if o.stream != nil && (o.gen != s.gen || !s.hasLogTab(o.tab)) {
		o.stream.Close()
		o.stream = nil
	}
	if o.gen != s.gen || !s.hasLogTab(o.tab) {
		return
	}
	tab := o.tab
	tab.opening = false
	if len(o.containers) > 0 {
		tab.containers = o.containers
	}
	if o.err != nil {
		tab.err = o.err.Error()
		return
	}
	if tab.container == "" || !s.hasContainer(tab, tab.container) {
		tab.container = o.container
	}
	tab.applied, tab.previousApplied = o.container, tab.previous
	tab.err, tab.ended = "", false
	s.readLogs(tab, o.stream, o.chunks)
}

// hasContainer reports whether a tab may choose name.
func (s *State) hasContainer(tab *logTab, name string) bool {
	for _, container := range tab.containers {
		if container.Name == name {
			return true
		}
	}
	return false
}

// hasLogTab reports whether a tab is still open.
func (s *State) hasLogTab(tab *logTab) bool {
	for _, open := range s.logs {
		if open == tab {
			return true
		}
	}
	return false
}

// readLogs reads a stream into the channel it began with, on two goroutines: it
// writes nothing but that channel, and asks for frames through wake.
//
// A batch goes out as soon as it holds logBatchLines lines, and on every tick of
// logFlushEvery besides. The tick is not an optimisation: a container that
// writes one line and then goes quiet — a web server between requests, a pod
// that printed its banner and is waiting — would otherwise keep that line until
// it wrote the next one, which may be hours later. So the reading waits on the
// container while the batching waits on both, and neither holds up the other.
func (s *State) readLogs(tab *logTab, stream io.ReadCloser, chunks chan logBatch) {
	wake := s.wake
	go func() {
		defer stream.Close()
		lines := make(chan string)
		var readErr error
		go func() {
			defer close(lines)
			scanner := bufio.NewScanner(stream)
			scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
			for scanner.Scan() {
				lines <- scanner.Text()
			}
			// Read after closing lines, which the batching waits for, so this
			// is written before it is read.
			readErr = scanner.Err()
		}()
		batch := make([]string, 0, logBatchLines)
		// dropped counts what this reader could not hand over, and goes out
		// with the next batch it does hand over.
		dropped := 0
		flush := func() {
			if len(batch) == 0 {
				return
			}
			b := logBatch{lines: batch, dropped: dropped}
			if sendLog(chunks, b, wake) {
				dropped = 0
			} else {
				dropped += len(batch)
			}
			batch = make([]string, 0, logBatchLines)
		}
		ticker := time.NewTicker(logFlushEvery)
		defer ticker.Stop()
	read:
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					break read
				}
				batch = append(batch, line)
				if len(batch) >= logBatchLines {
					flush()
				}
			case <-ticker.C:
				flush()
			}
		}
		flush()
		end := logBatch{end: true, dropped: dropped}
		if readErr != nil {
			end.err = readErr.Error()
		}
		// The end is the one batch worth waiting for: a window that is behind
		// must still learn that the stream stopped.
		select {
		case chunks <- end:
		case <-time.After(2 * time.Second):
		}
		if wake != nil {
			wake()
		}
	}()
}

// sendLog hands a batch to the main thread, or drops it when the window is
// behind or nothing reads the channel any more: a log tab shows what it can
// rather than hold the container's stream. It reports whether the batch went.
func sendLog(chunks chan logBatch, b logBatch, wake func()) bool {
	sent := false
	select {
	case chunks <- b:
		sent = true
	default:
	}
	if wake != nil {
		wake()
	}
	return sent
}

// send hands a batch to the tab's current stream channel, as the reader does.
func (t *logTab) send(b logBatch, wake func()) { sendLog(t.chunks, b, wake) }

// flushLogs opens the streams the background brought and applies the lines they
// read: once per frame, though a fast container can write many batches in one.
func (s *State) flushLogs() {
	for drained := false; !drained; {
		select {
		case o := <-s.openings:
			s.applyOpened(o)
		default:
			drained = true
		}
	}
	for _, tab := range s.logs {
		tab.drain()
	}
}

// drain applies what one stream read since the last frame. A paused tab drops
// what came in rather than grow behind the reader, as the log page says it does.
func (t *logTab) drain() {
	if t.filter != t.filterApplied {
		t.refilter(t.filter)
	}
	for {
		select {
		case b := <-t.chunks:
			if !t.paused {
				if b.dropped > 0 {
					t.appendDropped(b.dropped)
				}
				if len(b.lines) > 0 {
					t.append(b.lines)
				}
			}
			if b.end {
				t.ended = true
				if b.err != "" {
					t.err = b.err
				}
			}
		default:
			return
		}
	}
}

// applyLogControls restarts the stream when the controls chose another
// container, or asked for the previous run.
func (s *State) applyLogControls(tab *logTab) {
	if tab.opening {
		return
	}
	if tab.container != tab.applied || tab.previous != tab.previousApplied {
		// The lines of another container, or of another run of it, are not the
		// lines this stream writes: the tab starts over.
		tab.clear()
		s.startLogs(tab, tab.container, tab.previous)
		s.status = "reading logs of " + tab.container
	}
}

// closeLogTab stops a tab's stream and forgets it.
func (s *State) closeLogTab(i int) {
	if i < 0 || i >= len(s.logs) {
		return
	}
	s.logs[i].stopLogs()
	s.logs = append(s.logs[:i:i], s.logs[i+1:]...)
	if s.logTab >= len(s.logs) {
		s.logTab = len(s.logs) - 1
	}
	if s.logTab < 0 {
		s.logTab = 0
	}
	if len(s.logs) == 0 {
		s.dockOpen = false
	}
}

// closeAllLogs stops every stream, as leaving a cluster or closing the window
// does.
func (s *State) closeAllLogs() {
	for _, tab := range s.logs {
		tab.stopLogs()
	}
	s.logs, s.logTab, s.dockOpen = nil, 0, false
}

// ── The ring and its filter ──────────────────────────────────────────────

// append adds lines to the ring, keeping the filter in step and forgetting the
// oldest lines when the buffer is full.
func (t *logTab) append(lines []string) {
	if len(lines) == 0 {
		return
	}
	for _, line := range lines {
		number := t.first + len(t.lines)
		t.lines = append(t.lines, line)
		if t.matches(line) {
			t.shown = append(t.shown, number)
		}
	}
	t.scanned = t.first + len(t.lines)
	// A batch can bring the buffer over the limit: one copy drops the oldest.
	if over := len(t.lines) - maxLogLines; over > 0 {
		t.drop(over)
	}
}

// appendDropped marks where the tab fell so far behind the stream that lines
// were left out, so a log that jumps says why it jumped instead of looking
// complete. The mark passes the filter: it is the tab talking, not the
// container.
func (t *logTab) appendDropped(n int) {
	number := t.first + len(t.lines)
	t.lines = append(t.lines, fmt.Sprintf("… %d lines dropped: the window fell behind", n))
	t.shown = append(t.shown, number)
	t.scanned = t.first + len(t.lines)
	if over := len(t.lines) - maxLogLines; over > 0 {
		t.drop(over)
	}
}

// drop forgets the oldest n lines, and the numbers the filter kept among them.
func (t *logTab) drop(n int) {
	if n <= 0 {
		return
	}
	if n > len(t.lines) {
		n = len(t.lines)
	}
	kept := copy(t.lines, t.lines[n:])
	for i := kept; i < len(t.lines); i++ {
		t.lines[i] = "" // let the dropped lines go
	}
	t.lines = t.lines[:kept]
	t.first += n
	// The dropped numbers are a prefix of shown, which stays sorted.
	cut := sort.SearchInts(t.shown, t.first)
	t.shown = append(t.shown[:0], t.shown[cut:]...)
	if t.scanned < t.first {
		t.scanned = t.first
	}
}

// refilter recomputes what the filter keeps, when the query changes.
func (t *logTab) refilter(query string) {
	t.filterApplied = strings.ToLower(strings.TrimSpace(query))
	t.shown = t.shown[:0]
	for i, line := range t.lines {
		if t.matches(line) {
			t.shown = append(t.shown, t.first+i)
		}
	}
	t.scanned = t.first + len(t.lines)
}

// matches reports whether the line passes the tab's filter, as it stands.
func (t *logTab) matches(line string) bool {
	if t.filterApplied == "" {
		return true
	}
	return strings.Contains(strings.ToLower(line), t.filterApplied)
}

// line reads the line numbered number.
func (t *logTab) line(number int) (string, bool) {
	i := number - t.first
	if i < 0 || i >= len(t.lines) {
		return "", false
	}
	return t.lines[i], true
}

// clear forgets every line the tab read.
func (t *logTab) clear() {
	t.lines, t.shown = nil, nil
	t.first, t.scanned = 0, 0
}

// tabLabel names a tab in the dock: the pod it reads, the container when the pod
// has more than one, and whether it reads the last run of it rather than the run
// going now.
func (t *logTab) tabLabel() string {
	label := "Logs · " + t.pod
	if t.applied != "" && len(t.containers) > 1 {
		label += "/" + t.applied
		if t.initial() {
			label += " (init)"
		}
	}
	if t.previous {
		label += " (previous)"
	}
	return label
}

// initial reports whether the container the tab reads is an init container.
func (t *logTab) initial() bool {
	for _, container := range t.containers {
		if container.Name == t.applied {
			return container.Init
		}
	}
	return false
}

// summary says how the tab stands, as the dock's controls show it.
func (t *logTab) summary() string {
	line := fmt.Sprintf("%d lines", len(t.lines))
	if len(t.shown) != len(t.lines) {
		line += fmt.Sprintf(" · %d shown", len(t.shown))
	}
	if t.paused {
		line += " · paused"
	}
	if t.opening {
		line += " · opening"
	}
	if t.ended {
		line += " · ended"
	}
	return line
}

// emptyHint explains a log with no line to show.
func (t *logTab) emptyHint() string {
	switch {
	case t.paused:
		return "The tab is paused: it drops what the container writes until it resumes."
	case t.filter != "":
		return "No line matches " + strconv.Quote(t.filter) + "."
	case t.ended:
		return "The stream ended: the container stopped, or the cluster closed it."
	default:
		return "The container has written nothing yet."
	}
}

// splitLogStamp cuts the time the cluster stamped a line with from the line, as
// a short clock time for the width a log row has. A line that does not start
// with one stays whole.
func splitLogStamp(line string) (string, string) {
	end := strings.IndexByte(line, ' ')
	if end < 20 || end > 35 {
		return "", line
	}
	stamp, err := time.Parse(time.RFC3339Nano, line[:end])
	if err != nil {
		return "", line
	}
	return stamp.Format("15:04:05.000"), line[end+1:]
}
