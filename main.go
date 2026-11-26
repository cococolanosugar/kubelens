// Command kubelens is a Kubernetes client with a native user interface,
// written in Go with mygo.
package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/egoist/mygo"

	"github.com/xushc/kubelens/internal/app"
	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/shell"
)

func main() {
	// The log comes first: what follows may fail in a way worth reading after
	// the window is gone. It lives where mygo keeps this app's logs, beside the
	// crash.log the runtime writes when a panic ends the app, so a person
	// looking for what went wrong finds one folder (docs/UI.md §4.13).
	crashlog.Version = mygo.App.Version()
	if dir, err := mygo.App.Path(mygo.PathLogs); err == nil {
		crashlog.UseDir(dir)
	} else {
		// No log directory is not a reason to refuse to open a window.
		log.Printf("kubelens: no log directory: %v", err)
	}
	if err := crashlog.Open(); err != nil {
		log.Printf("kubelens: no log file: %v", err)
	}

	// A copy installed somewhere answers what only that place can be asked
	// (tools/verify-install.ps1 asks it), then ends without a window.
	if mode := os.Getenv("KUBELENS_SELFTEST"); mode != "" {
		runSelfTest(mode)
		return
	}

	state := app.New()
	// The updater is the shell's, as everything else mygo is: the window only
	// sees an interface, and a build without updates says so on its page.
	shell.WireUpdates(state)
	// A panic while the window opens still writes a report: mygo writes the
	// one that kills the app, this one says which step it was in.
	defer crashlog.Recover("opening the window")
	mygo.App.WhenReady(func() {
		shell.NewMainWindow(state)
		// The window is up: connect to the active context in the background,
		// so the window shows "connecting" rather than appearing late.
		state.Start()
		// A newer version is worth knowing about, but not worth blocking the
		// cluster's first frame: this one runs behind the connection.
		state.StartUpdateCheck()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// runSelfTest answers one check of this build and ends the process. A windowed
// build has nowhere to print, so the answer goes to the file KUBELENS_SELFTEST_OUT
// names, and the exit code says whether it held.
func runSelfTest(mode string) {
	// What the check printed is part of the answer: a test reads the file it
	// writes, and "which version" is a sentence rather than ok.
	var printed strings.Builder
	restore := captureStdout(&printed)
	err := shell.SelfTest(mode)
	restore()
	answer, code := "ok\n", 0
	if err != nil {
		answer, code = "failed: "+err.Error()+"\n", 1
	}
	// What the check printed follows the verdict: a test that asks which
	// version reads it, and a failure keeps the reason it was given.
	if said := strings.TrimSpace(printed.String()); said != "" {
		answer += said + "\n"
	}
	out := os.Getenv("KUBELENS_SELFTEST_OUT")
	if out == "" {
		fmt.Print(answer)
		os.Exit(code)
	}
	if err := os.WriteFile(out, []byte(answer), 0o600); err != nil {
		os.Exit(2)
	}
	os.Exit(code)
}

// captureStdout sends what the program prints to w until the function it returns
// runs: a windowed build has no console, and a check's answer is what it printed.
func captureStdout(into *strings.Builder) func() {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		return func() {}
	}
	os.Stdout = w
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buf, r)
		close(done)
	}()
	return func() {
		os.Stdout = old
		w.Close()
		<-done
		into.Write(buf.Bytes())
	}
}
