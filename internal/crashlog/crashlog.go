// Package crashlog keeps the window's own log: the errors it showed a person,
// and the report of a panic, so a failure that happened at someone else's desk
// can be read afterwards.
//
// Two files live in the directory Dir names: kubelens.log, one line per error
// the window showed, rotated when it grows past maxBytes, and crash-<time>.log,
// one file per panic with its stack and the build it happened in. Neither may
// fail the window: a directory that cannot be written leaves the message on
// stderr and does nothing else.
package crashlog

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"
)

// Version is the build a report is about, set by main from the app's version.
var Version = "dev"

// EnvDir names another directory for one run, as a test or a support call does.
const EnvDir = "KUBELENS_LOGS"

const (
	// logName is the errors the window showed a person, one line each.
	logName = "kubelens.log"
	// maxBytes is when kubelens.log rotates: a window that runs for weeks
	// keeps a bounded amount of it.
	maxBytes = 1 << 20
	// keep is how many rotated files stay behind the one being written.
	keep = 3
	// crashPrefix and crashLayout name a crash report after the minute it
	// happened in.
	crashPrefix = "crash-"
	crashLayout = "20060102-150405"
)

// notify, when set, hears about a crash: the shell uses it to say what
// happened, which is the one thing a person needs from the report.
var notify func(path string)

// explicit is the directory the app named, as main names the one mygo keeps its
// logs in: the window's log belongs beside the crash.log of a panic that ends
// the app.
var explicit string

// UseDir keeps the log in dir, which the app names: mygo's log directory, so a
// person looking for what went wrong finds everything in one folder.
func UseDir(dir string) {
	lock.Lock()
	explicit = dir
	lock.Unlock()
}

// lock guards everything below it: the log has one writer at a time even when
// a background goroutine reports an error while a frame draws.
var lock sync.Mutex

// SetNotify hands every crash report to fn: called once, on the goroutine that
// recovered the panic.
func SetNotify(fn func(path string)) {
	lock.Lock()
	notify = fn
	lock.Unlock()
}

// Dir is the directory the log lives in: KUBELENS_LOGS when it is set, else the
// one the app named with UseDir, else the per-user cache directory under
// Kubelens/logs, which is %LOCALAPPDATA% on Windows.
func Dir() (string, error) {
	if dir := os.Getenv(EnvDir); dir != "" {
		return dir, nil
	}
	lock.Lock()
	dir := explicit
	lock.Unlock()
	if dir != "" {
		return dir, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no directory for the log: %w", err)
	}
	return filepath.Join(base, "Kubelens", "logs"), nil
}

// Open makes the directory the log lives in, so the first error of a run does
// not pay for it, and so a settings page can offer the folder before one does.
func Open() error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}

// Errorf appends one line to the log: an error the window showed someone.
func Errorf(format string, args ...any) {
	line := "error: " + fmt.Sprintf(format, args...)
	stamp := time.Now().Format(time.RFC3339)
	write(line, stamp)
}

// write appends one line under the lock, rotating the log first when it has
// grown past maxBytes. Every way of failing here ends on stderr: a log that
// cannot be written must not take the window with it.
func write(line, stamp string) {
	dir, err := Dir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %s\n", stamp, line)
		return
	}
	lock.Lock()
	defer lock.Unlock()
	path := filepath.Join(dir, logName)
	if info, err := os.Stat(path); err == nil && info.Size() >= maxBytes {
		rotate(dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "%s %s (no log directory: %v)\n", stamp, line, err)
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %s (no log file: %v)\n", stamp, line, err)
		return
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "%s %s\n", stamp, line); err != nil {
		fmt.Fprintf(os.Stderr, "%s %s (log write failed: %v)\n", stamp, line, err)
	}
}

// rotate shifts the log aside: kubelens.log.1 becomes .2, the one being written
// becomes .1, and the oldest is dropped.
func rotate(dir string) {
	path := func(n int) string {
		if n == 0 {
			return filepath.Join(dir, logName)
		}
		return filepath.Join(dir, fmt.Sprintf("%s.%d", logName, n))
	}
	os.Remove(path(keep))
	for n := keep - 1; n >= 1; n-- {
		os.Rename(path(n), path(n+1))
	}
	os.Rename(path(0), path(1))
}

// Recover is deferred around work a panic must not take the window with: it
// writes the report and returns, so the frame after it can say what happened.
func Recover(what string) {
	if r := recover(); r != nil {
		Crash(what, r)
	}
}

// Crash writes the report of a panic and returns where it went, empty when it
// could not be written. The report is the version, the time, what was running,
// the value panicked with and every goroutine's stack.
func Crash(what string, r any) (path string) {
	// A report is written while the window is already going wrong: nothing in
	// here may panic a second time.
	defer func() {
		if rec := recover(); rec != nil {
			fmt.Fprintf(os.Stderr, "kubelens crashed in %s: %v (and the report failed: %v)\n", what, r, rec)
			path = ""
		}
	}()
	stamp := time.Now()
	fmt.Fprintf(os.Stderr, "kubelens crashed in %s: %v\n", what, r)
	dir, err := Dir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "no crash report: %v\n", err)
		return ""
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "no crash report: %v\n", err)
		return ""
	}
	path = filepath.Join(dir, crashPrefix+stamp.Format(crashLayout)+".log")
	body := fmt.Sprintf("kubelens %s\nwhen: %s\nwhere: %s\npanic: %v\n\n%s",
		Version, stamp.Format(time.RFC3339), what, r, debug.Stack())
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "no crash report: %v\n%s\n", err, body)
		return ""
	}
	fmt.Fprintf(os.Stderr, "kubelens wrote the crash report to %s\n", path)
	lock.Lock()
	fn := notify
	lock.Unlock()
	if fn != nil {
		fn(path)
	}
	return path
}
