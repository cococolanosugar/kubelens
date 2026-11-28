package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"regexp"

	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
)

// maxLogLines bounds what one tab keeps: the newest lines, the oldest dropped.
// Forty thousand lines is hours of a chatty container, and a measured 122 B a
// line (TestTheFilledRingCostsWhatItCosts), so a tab filled to the ceiling costs
// about 4.9 MiB: the window's memory budget holds even then. A hundred thousand
// lines were 11.6 MiB, which took a filled tab over the budget for a history no
// one scrolls back to.
const maxLogLines = 40_000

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

const (
	allContainersChoice = "All containers"
	allPodsChoice       = "All pods"
	maxWorkloadLogPods  = 12
)

var logSinceOptions = []string{"All", "5m", "15m", "1h", "6h", "24h"}

func logSinceSeconds(label string) int64 {
	switch label {
	case "5m":
		return 5 * 60
	case "15m":
		return 15 * 60
	case "1h":
		return 60 * 60
	case "6h":
		return 6 * 60 * 60
	case "24h":
		return 24 * 60 * 60
	default:
		return 0
	}
}

// LogSource is a Source that can read container logs. The window takes the
// connection as one when it answers these two calls, so a test source without
// them simply has no logs.
type LogSource interface {
	// PodContainers lists the containers of a pod, for the tab's choice.
	PodContainers(ctx context.Context, namespace, pod string) ([]kube.Container, error)
	// OpenLogs opens a following stream of one container's logs.
	OpenLogs(ctx context.Context, o kube.LogOptions) (io.ReadCloser, error)
}

// WorkloadLogSource resolves pods owned by a workload controller for aggregated log streaming.
type WorkloadLogSource interface {
	WorkloadPods(ctx context.Context, kind, namespace, name string) ([]string, error)
}

// logTab is one log stream in the dock: a pod's container, followed or paused,
// with the newest lines it wrote and the filter over them.
type logTab struct {
	namespace string
	pod       string
	// workloadKind/workloadName are non-empty for aggregated workload logs.
	workloadKind string
	workloadName string
	// side is the pane of a split window that opened the tab.
	side string

	containers []kube.Container
	container  string // the container the controls show
	applied    string // the container the stream reads
	previous   bool   // read the last run of the container
	// previousApplied is what the stream was last opened with, so a toggle
	// restarts it as a container choice does.
	previousApplied bool
	since           string
	sinceApplied    string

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
	// filterRegex reads the filter as a regular expression rather than as a
	// run of characters to find, and filterError says why the one typed does
	// not compile: the tab keeps what it showed rather than dropping every
	// line on a typo.
	filterRegex bool
	filterError string
	// filterTried is the filter and its mode the buffer was last filtered
	// for, so an expression that does not compile is not tried again every
	// frame it still does not compile.
	filterTried string
	expr        *regexp.Regexp
	scanned     int
	// contextMode preserves surrounding non-matching lines while highlighting
	// matches and allowing Next/Prev jumps via matchLines.
	contextMode bool
	matchLines  []int
	matchCursor int

	follow     bool
	paused     bool
	timestamps bool
	wrap       bool

	// chunks carries what the stream reads to the main thread. It is a fresh
	// channel per stream: a stream a container switch left behind writes to the
	// channel it began with, which nothing reads, and drops what will not fit
	// rather than wait for a reader that will never come.
	chunks  chan logBatch
	cancel  context.CancelFunc
	opening bool
	err     string
	ended   bool

	list ui.ListState

	// The lines chosen to copy, by their number in the ring: a line that
	// arrives, or an old one the ring drops, must not make the choice mean
	// another line. selIdx is the row the list makes current, which the list
	// follows by key as lines come.
	sel    ui.Selection[int]
	selIdx int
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

// openLogs reads a pod's logs in the tab it already has, or in a new one. A pod
// keeps one tab: asking again for the same pod shows what was read before.
func (s *State) openLogs(namespace, pod string) {
	if namespace == "" || pod == "" {
		return
	}
	for i, tab := range s.tabs {
		if other, ok := tab.(*logTab); ok && other.namespace == namespace && other.pod == pod {
			s.tab, s.dockOpen = i, true
			return
		}
	}
	if _, ok := s.logSource(); !ok {
		s.status = "logs need a live cluster"
		return
	}
	tab := &logTab{
		namespace:    namespace,
		pod:          pod,
		side:         s.paneSide(),
		since:        "All",
		sinceApplied: "All",
		follow:       true,
		wrap:         true,
		timestamps:   true,
		selIdx:       -1,
	}
	s.tabs = append(s.tabs, tab)
	s.tab, s.dockOpen = len(s.tabs)-1, true
	s.startLogs(tab, "", false)
}

// openLogsSelected reads the logs of the chosen row, when it is a pod.
func (s *State) openLogsSelected() {
	if kube.CanWorkloadLogs(s.kind) {
		s.openWorkloadLogsSelected()
		return
	}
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

func (s *State) openWorkloadLogsSelected() {
	if !kube.CanWorkloadLogs(s.kind) {
		return
	}
	if s.rowIdx < 0 || s.rowIdx >= len(s.shown) {
		s.status = "choose a workload first"
		return
	}
	row := s.shown[s.rowIdx]
	s.openWorkloadLogs(s.kind, row.Namespace, row.Name)
}

// openWorkloadLogs opens or focuses an aggregated log stream across all pods
// belonging to a workload controller (Deployment, StatefulSet, DaemonSet, etc.).
func (s *State) openWorkloadLogs(kind, namespace, name string) {
	if kind == "" || namespace == "" || name == "" {
		return
	}
	for i, tab := range s.tabs {
		if other, ok := tab.(*logTab); ok && other.workloadKind == kind && other.namespace == namespace && other.workloadName == name {
			s.tab, s.dockOpen = i, true
			return
		}
	}
	if _, ok := s.logSource(); !ok {
		s.status = "logs need a live cluster"
		return
	}
	if _, ok := s.src.(WorkloadLogSource); !ok {
		s.status = "workload logs need a live cluster"
		return
	}
	tab := &logTab{
		namespace:    namespace,
		pod:          name,
		workloadKind: kind,
		workloadName: name,
		side:         s.paneSide(),
		since:        "All",
		sinceApplied: "All",
		follow:       true,
		wrap:         true,
		timestamps:   true,
		selIdx:       -1,
	}
	s.tabs = append(s.tabs, tab)
	s.tab, s.dockOpen = len(s.tabs)-1, true
	s.startLogs(tab, "", false)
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
	sinceSec := logSinceSeconds(tab.since)
	tab.applied, tab.previousApplied, tab.sinceApplied = container, previous, tab.since
	tab.opening, tab.err, tab.ended = true, "", false
	chunks := make(chan logBatch, logQueuedBatches)
	tab.chunks = chunks
	ctx, cancel := context.WithCancel(s.ctx)
	tab.cancel = cancel
	gen := s.gen
	namespace, pod := tab.namespace, tab.pod
	wKind, wName := tab.workloadKind, tab.workloadName
	wSrc, _ := s.src.(WorkloadLogSource)
	go func() {
		opened := logOpened{gen: gen, tab: tab, chunks: chunks}
		if wKind != "" && wSrc != nil {
			pods, err := wSrc.WorkloadPods(ctx, wKind, namespace, wName)
			if err == nil {
				if len(pods) == 0 {
					err = fmt.Errorf("no pods running for %s %s/%s", wKind, namespace, wName)
				} else {
					limit := min(len(pods), maxWorkloadLogPods)
					for _, pn := range pods[:limit] {
						opened.containers = append(opened.containers, kube.Container{Name: pn})
					}
					chosen := container
					if chosen == "" && len(opened.containers) > 1 {
						chosen = allPodsChoice
					} else if chosen == "" && len(opened.containers) == 1 {
						chosen = opened.containers[0].Name
					}
					opened.container = chosen
					if chosen == allPodsChoice && len(opened.containers) > 1 {
						opened.stream, err = openWorkloadPodLogs(ctx, src, namespace, pods[:limit], sinceSec, previous)
					} else {
						opened.stream, err = src.OpenLogs(ctx, kube.LogOptions{
							Namespace:    namespace,
							Pod:          chosen,
							TailLines:    logTailLines,
							Previous:     previous,
							SinceSeconds: sinceSec,
						})
					}
				}
			}
			opened.err = err
			s.openings <- opened
			if wake := s.wake; wake != nil {
				wake()
			}
			return
		}
		containers, err := src.PodContainers(ctx, namespace, pod)
		if err == nil {
			opened.containers = containers
			chosen := container
			if chosen == "" && len(containers) > 0 {
				chosen = containers[0].Name
			}
			opened.container = chosen
			if chosen == allContainersChoice && len(containers) > 1 {
				opened.stream, err = openAllContainerLogs(ctx, src, namespace, pod, containers, sinceSec, previous)
			} else {
				opened.stream, err = src.OpenLogs(ctx, kube.LogOptions{
					Namespace:    namespace,
					Pod:          pod,
					Container:    chosen,
					TailLines:    logTailLines,
					Previous:     previous,
					SinceSeconds: sinceSec,
				})
			}
		}
		opened.err = err
		s.openings <- opened
		if wake := s.wake; wake != nil {
			wake()
		}
	}()
}

type namedLogStream struct {
	name string
	rc   io.ReadCloser
}

// openAllContainerLogs merges log streams from all containers in a pod into one
// reader, prefixing each line with [containerName].
func openAllContainerLogs(ctx context.Context, src LogSource, namespace, pod string,
	containers []kube.Container, sinceSec int64, previous bool) (io.ReadCloser, error) {
	var streams []namedLogStream
	var firstErr error
	for _, c := range containers {
		if c.Init && len(containers) > 1 {
			continue
		}
		rc, err := src.OpenLogs(ctx, kube.LogOptions{
			Namespace:    namespace,
			Pod:          pod,
			Container:    c.Name,
			TailLines:    logTailLines,
			Previous:     previous,
			SinceSeconds: sinceSec,
		})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		streams = append(streams, namedLogStream{name: c.Name, rc: rc})
	}
	if len(streams) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("no containers to stream for %s/%s", namespace, pod)
	}
	return mergeLabeledStreams(streams), nil
}

func openWorkloadPodLogs(ctx context.Context, src LogSource, namespace string, pods []string,
	sinceSec int64, previous bool) (io.ReadCloser, error) {
	var streams []namedLogStream
	var firstErr error
	for _, p := range pods {
		rc, err := src.OpenLogs(ctx, kube.LogOptions{
			Namespace:    namespace,
			Pod:          p,
			TailLines:    logTailLines,
			Previous:     previous,
			SinceSeconds: sinceSec,
		})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		streams = append(streams, namedLogStream{name: p, rc: rc})
	}
	if len(streams) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("no pod logs available in %s", namespace)
	}
	return mergeLabeledStreams(streams), nil
}

func mergeLabeledStreams(streams []namedLogStream) io.ReadCloser {
	pr, pw := io.Pipe()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, item := range streams {
		wg.Add(1)
		go func(name string, rc io.ReadCloser) {
			defer wg.Done()
			defer rc.Close()
			scanner := bufio.NewScanner(rc)
			scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
			for scanner.Scan() {
				formatted := prefixContainerLine(name, scanner.Text()) + "\n"
				mu.Lock()
				_, werr := io.WriteString(pw, formatted)
				mu.Unlock()
				if werr != nil {
					return
				}
			}
		}(item.name, item.rc)
	}
	go func() {
		wg.Wait()
		pw.Close()
	}()
	return pr
}

func prefixContainerLine(name, line string) string {
	end := strings.IndexByte(line, ' ')
	if end >= 20 && end <= 35 {
		if _, err := time.Parse(time.RFC3339Nano, line[:end]); err == nil {
			return line[:end] + " [" + name + "] " + line[end+1:]
		}
	}
	return "[" + name + "] " + line
}

// stopLogs stops the stream a tab reads, if one is open.
func (t *logTab) stopLogs() {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	t.opening = false
}

// applyOpened takes a stream the background opened. A stream that arrives for
// another cluster, or for a tab that was closed meanwhile, is closed here: a
// stream must not outlive what asked for it.
func (s *State) applyOpened(o logOpened) {
	if o.stream != nil && (o.gen != s.gen || !s.hasTab(o.tab)) {
		o.stream.Close()
		o.stream = nil
	}
	if o.gen != s.gen || !s.hasTab(o.tab) {
		return
	}
	tab := o.tab
	tab.opening = false
	if len(o.containers) > 0 {
		tab.containers = o.containers
	}
	if o.err != nil {
		tab.err = o.err.Error()
		crashlog.Errorf("logs of %s/%s: %v", tab.namespace, tab.pod, o.err)
		return
	}
	if tab.container == "" || !s.hasContainer(tab, tab.container) {
		tab.container = o.container
	}
	wasEnded := tab.ended
	tab.applied, tab.previousApplied = o.container, tab.previous
	tab.err, tab.ended = "", false
	tab.noteSeam(o.container, wasEnded)
	s.readLogs(tab, o.stream, o.chunks)
}

// noteSeam writes a mark where the log starts over, when the tab already showed
// lines: another run of the container, or the same one read again after its
// stream ended. Without it a log that jumps looks complete.
func (t *logTab) noteSeam(container string, wasEnded bool) {
	if len(t.lines) == 0 {
		return
	}
	switch {
	case t.previous:
		t.appendMark("reading the run before this one of " + container)
	case wasEnded:
		t.appendMark("the stream ended; reading " + container + " again from now")
	default:
		t.appendMark("now reading " + container)
	}
}

// hasContainer reports whether a tab may choose name.
func (s *State) hasContainer(tab *logTab, name string) bool {
	if (name == allContainersChoice || name == allPodsChoice) && len(tab.containers) > 1 {
		return true
	}
	for _, container := range tab.containers {
		if container.Name == name {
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
			crashlog.Errorf("reading the logs of %s/%s: %v", tab.namespace, tab.pod, readErr)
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

// flushStreams opens the streams the background brought, applies the lines they
// read and takes the sessions it opened: once per frame, though a fast container
// can write many batches in one. Action / apply / dialog drains run from
// State.flush after this so edit workflows are not buried in the dock helper.
func (s *State) flushStreams() {
	for drained := false; !drained; {
		select {
		case o := <-s.openings:
			s.applyOpened(o)
		default:
			drained = true
		}
	}
	s.eachTab(func(tab dockTab) {
		if log, ok := tab.(*logTab); ok {
			log.drain()
		}
	})
	s.flushTerminals()
	s.flushForwards()
}

// drain applies what one stream read since the last frame. A paused tab drops
// what came in rather than grow behind the reader, as the log page says it does.
func (t *logTab) drain() {
	if t.filterKey() != t.filterTried {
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
// container, time window, or asked for the previous run.
func (s *State) applyLogControls(tab *logTab) {
	if tab.opening {
		return
	}
	if tab.container != tab.applied || tab.previous != tab.previousApplied || tab.since != tab.sinceApplied {
		// The lines of another container or time window are not the lines this
		// stream writes: the tab starts over.
		if tab.container != tab.applied || tab.since != tab.sinceApplied {
			tab.clear()
		}
		s.startLogs(tab, tab.container, tab.previous)
	}
}

// stop ends the stream the tab reads, as closing the tab does.
func (t *logTab) stop() { t.stopLogs() }

// ── The ring and its filter ──────────────────────────────────────────────

// append adds lines to the ring, keeping the filter in step and forgetting the
// oldest lines when the buffer is full.
func (t *logTab) append(lines []string) {
	if len(lines) == 0 {
		return
	}
	hasQuery := t.filterApplied != "" || t.expr != nil
	for _, line := range lines {
		number := t.first + len(t.lines)
		t.lines = append(t.lines, line)
		matched := t.matches(line)
		if t.contextMode || matched {
			t.shown = append(t.shown, number)
		}
		if hasQuery && matched {
			t.matchLines = append(t.matchLines, number)
		}
	}
	t.scanned = t.first + len(t.lines)
	// A batch can bring the buffer over the limit: one copy drops the oldest.
	if over := len(t.lines) - maxLogLines; over > 0 {
		t.drop(over)
	}
}

// logMarkPrefix starts and ends a line the tab writes itself rather than reading
// it from the container: the view draws those muted, and a saved log keeps them
// as the seams they are.
const logMarkPrefix = "── "

// appendMark notes a seam in the log the tab shows. A mark passes the filter: it
// is the tab talking, not the container.
func (t *logTab) appendMark(text string) {
	number := t.first + len(t.lines)
	t.lines = append(t.lines, logMarkPrefix+text+" "+logMarkPrefix[:len(logMarkPrefix)-1])
	t.shown = append(t.shown, number)
	t.scanned = t.first + len(t.lines)
	if over := len(t.lines) - maxLogLines; over > 0 {
		t.drop(over)
	}
}

// appendDropped marks where the tab fell so far behind the stream that lines
// were left out, so a log that jumps says why it jumped instead of looking
// complete.
func (t *logTab) appendDropped(n int) {
	t.appendMark(fmt.Sprintf("%d lines dropped: the window fell behind", n))
}

// isLogMark reports whether a line is the tab's own note rather than output.
func isLogMark(line string) bool {
	return strings.HasPrefix(line, logMarkPrefix)
}

// logText is what saving the tab writes: a short header saying what was read and
// filtered, then the lines as the cluster stamped them.
func (t *logTab) logText() []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s/%s", t.namespace, t.pod)
	if t.applied != "" {
		fmt.Fprintf(&b, " container=%s", t.applied)
	}
	if t.previous {
		b.WriteString(" (the run before the current one)")
	}
	fmt.Fprintf(&b, "\n# %d lines saved of %d kept", len(t.shown), len(t.lines))
	if q := strings.TrimSpace(t.filter); q != "" {
		mode := "contains"
		if t.filterRegex {
			mode = "regex"
		}
		fmt.Fprintf(&b, ", filter %s %q", mode, q)
	}
	b.WriteString("\n")
	for _, number := range t.shown {
		if line, ok := t.line(number); ok {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return []byte(b.String())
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
	if len(t.matchLines) > 0 {
		mcut := sort.SearchInts(t.matchLines, t.first)
		t.matchLines = append(t.matchLines[:0], t.matchLines[mcut:]...)
		if t.matchCursor >= len(t.matchLines) {
			t.matchCursor = max(0, len(t.matchLines)-1)
		}
	}
	if t.scanned < t.first {
		t.scanned = t.first
	}
}

// refilter recomputes what the filter keeps, when the query or its mode changes.
// A regular expression that does not compile keeps the lines the tab showed and
// reports why, since a half-typed expression is a normal state of that field.
func (t *logTab) refilter(query string) {
	t.filterTried = t.filterKey()
	query = strings.TrimSpace(query)
	var expr *regexp.Regexp
	if t.filterRegex && query != "" {
		compiled, err := regexp.Compile("(?i)" + query)
		if err != nil {
			t.filterError = err.Error()
			return
		}
		expr = compiled
	}
	t.filterError = ""
	t.expr = expr
	if t.filterRegex {
		t.filterApplied = query
	} else {
		t.filterApplied = strings.ToLower(query)
	}
	hasQuery := t.filterApplied != "" || t.expr != nil
	t.shown = t.shown[:0]
	t.matchLines = t.matchLines[:0]
	for i, line := range t.lines {
		number := t.first + i
		matched := t.matches(line)
		if t.contextMode || matched {
			t.shown = append(t.shown, number)
		}
		if hasQuery && matched {
			t.matchLines = append(t.matchLines, number)
		}
	}
	t.matchCursor = 0
	t.scanned = t.first + len(t.lines)
}

// filterKey is the filter and the mode it read, as one string: the buffer is
// filtered again when this changes.
func (t *logTab) filterKey() string {
	prefix := "in"
	if t.filterRegex {
		prefix = "re"
	}
	if t.contextMode {
		prefix += ":ctx:"
	} else {
		prefix += ":flt:"
	}
	return prefix + t.filter
}

// jumpMatch steps matchCursor by delta (-1 for Prev, +1 for Next), selects
// that matched line in the list, and scrolls it into view.
func (t *logTab) jumpMatch(delta int) {
	if len(t.matchLines) == 0 {
		return
	}
	n := len(t.matchLines)
	t.matchCursor = ((t.matchCursor+delta)%n + n) % n
	target := t.matchLines[t.matchCursor]
	row := sort.SearchInts(t.shown, target)
	if row >= 0 && row < len(t.shown) && t.shown[row] == target {
		t.follow = false
		t.selIdx = row
		t.list.Choose(row)
		t.list.ScrollIntoView(row)
	}
}

func (t *logTab) matchCounter() string {
	if t.filterApplied == "" && t.expr == nil {
		return ""
	}
	if len(t.matchLines) == 0 {
		return "0/0"
	}
	return fmt.Sprintf("%d/%d", t.matchCursor+1, len(t.matchLines))
}

// matches reports whether the line passes the tab's filter, as it stands.
func (t *logTab) matches(line string) bool {
	switch {
	case t.expr != nil:
		return t.expr.MatchString(line)
	case t.filterApplied != "":
		return strings.Contains(strings.ToLower(line), t.filterApplied)
	default:
		return true
	}
}

// firstMatch is where the filter matches a line, for marking it in the view: the
// first match only, because a log line is read at a glance rather than searched.
func (t *logTab) firstMatch(line string) (start, end int, ok bool) {
	switch {
	case t.expr != nil:
		if at := t.expr.FindStringIndex(line); at != nil {
			return at[0], at[1], true
		}
	case t.filterApplied != "":
		at := strings.Index(strings.ToLower(line), t.filterApplied)
		if at >= 0 {
			// The lowered line is the same length as the line itself, byte for
			// byte, in every case the filter can match: a match of a lowered
			// line is a match here.
			return at, at + len(t.filterApplied), true
		}
	}
	return 0, 0, false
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
	t.lines, t.shown, t.matchLines = nil, nil, nil
	t.first, t.scanned, t.matchCursor = 0, 0, 0
}

// paneSide is the pane of a split window that opened the tab.
func (t *logTab) paneSide() string { return t.side }

// tabLabel names a tab in the dock: the pod it reads, the container when the pod
// has more than one, and whether it reads the last run of it rather than the run
// going now.
func (t *logTab) tabLabel() string {
	label := "Logs · " + t.pod
	if t.applied != "" && t.applied != allContainersChoice && t.applied != allPodsChoice && len(t.containers) > 1 {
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
