package shell

import (
	"os"

	"github.com/egoist/mygo"
)

// The desktop's own dialogs, which only the shell may show: the window asks for
// one through the hooks wireDesktop sets, and reads the answer on a channel.

// pickPaths shows the desktop's picker of files, for the settings page to add a
// kubeconfig rather than have its path typed.
func pickPaths(title string, multiple bool) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:    title,
		Multiple: multiple,
	})
}

// saveFile asks where to put a file and writes it there, returning the path it
// went to. An empty path is a dialog the person dismissed; nothing was written.
func saveFile(name string, data []byte) (string, error) {
	to, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "Save the log as",
		DefaultPath: name,
		Filters:     []mygo.FileFilter{{Name: "Log files", Extensions: []string{"log", "txt"}}},
	})
	if err != nil || to == "" {
		return "", err
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		return "", err
	}
	return to, nil
}
