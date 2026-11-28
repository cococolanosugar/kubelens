package shell

import "testing"

// TestOpenFolderCmdNamesTheDesktop checks the program that opens a folder on
// each desktop this app runs on, without starting any of them.
func TestOpenFolderCmdNamesTheDesktop(t *testing.T) {
	dir := "C:\\Users\\someone\\AppData\\Local\\Kubelens\\logs"
	for goos, want := range map[string]string{
		"windows": "explorer",
		"darwin":  "open",
		"linux":   "xdg-open",
	} {
		cmd := openFolderCmd(goos, dir)
		if cmd == nil {
			t.Errorf("%s: no command", goos)
			continue
		}
		if cmd.Args[0] != want {
			t.Errorf("%s opens a folder with %q, want %q", goos, cmd.Args[0], want)
		}
		if len(cmd.Args) != 2 || cmd.Args[1] != dir {
			t.Errorf("%s passes %q, want the directory", goos, cmd.Args[1:])
		}
	}
	// A desktop this app does not know gets no command rather than a guess.
	if cmd := openFolderCmd("plan9", dir); cmd != nil {
		t.Errorf("plan9 got %q", cmd.Args)
	}
}

func TestOpenURLCmdNamesTheDesktop(t *testing.T) {
	url := "http://127.0.0.1:8080"
	for goos, want := range map[string]string{
		"windows": "rundll32",
		"darwin":  "open",
		"linux":   "xdg-open",
	} {
		cmd := openURLCmd(goos, url)
		if cmd == nil {
			t.Fatalf("%s: no command", goos)
		}
		if cmd.Args[0] != want {
			t.Errorf("%s opens URL with %q, want %q", goos, cmd.Args[0], want)
		}
	}
	if cmd := openURLCmd("plan9", url); cmd != nil {
		t.Errorf("plan9 got %q", cmd.Args)
	}
}
