package app

import (
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/store"
)

// The rest of the polish round: a palette that rates and remembers, the
// desktop's picker for a kubeconfig, and the clipboard a terminal carries.
func TestThePaletteRatesARunHigherThanAScatter(t *testing.T) {
	run, ok := paletteScore("kub", "Kubeconfigs", "")
	if !ok {
		t.Fatal("a prefix of the title did not match")
	}
	scatter, ok := paletteScore("kub", "Toggle the dock, but", "")
	if ok && scatter >= run {
		t.Errorf("a scattered hit (%d) rates at least a run (%d)", scatter, run)
	}
	if _, ok := paletteScore("zzz", "Kubeconfigs", ""); ok {
		t.Error("a query the title does not hold matched")
	}
	// The hint answers for a command whose title does not carry the word.
	if score, ok := paletteScore("what helm knows", "Chart repositories…", "what helm knows"); !ok || score <= 0 {
		t.Errorf("the hint did not answer: %d %v", score, ok)
	}
}

func TestThePaletteOpensOnWhatItWasUsedFor(t *testing.T) {
	s, _ := testState(t)
	s.recentCommands = nil
	s.notePaletteUse("action:settings")
	s.notePaletteUse("kind:Pods")

	s.paletteQuery = ""
	matches := s.paletteMatches()
	if len(matches) == 0 {
		t.Fatal("the palette lists nothing")
	}
	if matches[0].id != "kind:Pods" || matches[1].id != "action:settings" {
		t.Errorf("the palette opens on %q then %q, want the last two used, newest first", matches[0].id, matches[1].id)
	}

	// The list is bounded, and running one again moves it to the front.
	for i := 0; i < recentCommandsMax+3; i++ {
		s.notePaletteUse("action:number" + string(rune('a'+i)))
	}
	if len(s.recentCommands) != recentCommandsMax {
		t.Errorf("the palette remembers %d commands, want %d", len(s.recentCommands), recentCommandsMax)
	}
	s.notePaletteUse("action:settings")
	if s.recentCommands[0] != "action:settings" {
		t.Errorf("running a command again did not move it to the front: %v", s.recentCommands)
	}
}

func TestRunningACommandIsRememberedInTheSettings(t *testing.T) {
	s, _ := testState(t)
	var saved []store.Config
	s.saver = func(cfg store.Config) { saved = append(saved, cfg) }

	s.runPalette(paletteCommand{id: "action:settings", title: "Settings…"})
	if len(saved) == 0 {
		t.Fatal("running a command wrote no settings")
	}
	last := saved[len(saved)-1]
	if len(last.RecentCommands) != 1 || last.RecentCommands[0] != "action:settings" {
		t.Errorf("the settings remember %v", last.RecentCommands)
	}
}

func TestTheDesktopPickerAddsAKubeconfig(t *testing.T) {
	s, _ := testState(t)
	var asked string
	s.SetPickPaths(func(title string, multiple bool) ([]string, error) {
		asked = title
		return []string{`C:\picked\config`}, nil
	})
	s.browseKubeconfig()
	waitAnswer(t, s, func() bool { return hasPath(s.kubeconfigs, `C:\picked\config`) })

	if asked == "" {
		t.Error("the desktop was asked for nothing")
	}
	// Asking again does not read the same file twice.
	s.browseKubeconfig()
	waitAnswer(t, s, func() bool { return strings.Contains(s.status, "reading") })
	if count := len(s.kubeconfigs); count != 1 {
		t.Errorf("the list holds %d files, want one: %v", count, s.kubeconfigs)
	}
}

func TestTheTerminalCopiesOnSelectAndKeepsItsClipboardKeys(t *testing.T) {
	opts := terminalOptions(nil, false)
	if opts.CopyOnSelect != terminal.CopyOnSelectClipboard {
		t.Errorf("copy on select is %v, want the clipboard", opts.CopyOnSelect)
	}
	if !opts.ResizeByConn {
		t.Error("the terminal does not take its size from the session")
	}
	if runtime.GOOS == "darwin" {
		return // macOS copies with Command, which the terminal's own defaults bind
	}
	var copyKey, pasteKey bool
	for _, kb := range terminal.DefaultKeybinds() {
		if kb.Mods != ui.Ctrl|ui.Shift {
			continue
		}
		if kb.Key == ui.KeyC && kb.Action == terminal.ActionCopy {
			copyKey = true
		}
		if kb.Key == ui.KeyV && kb.Action == terminal.ActionPaste {
			pasteKey = true
		}
	}
	if !copyKey || !pasteKey {
		t.Errorf("the terminal's keys are not Ctrl+Shift+C and Ctrl+Shift+V: copy %v paste %v", copyKey, pasteKey)
	}
}
