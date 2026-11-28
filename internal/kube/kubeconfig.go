package kube

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"k8s.io/client-go/tools/clientcmd"
)

// The kubeconfig files the window reads are the ones kubectl would read: the
// files named by KUBECONFIG, in its order, or else ~/.kube/config. The settings
// page lists them, so this file turns that list into what client-go reads
// (DESIGN §8.11).

// kubeconfigSetByUs remembers that a Run pointed KUBECONFIG at the list the
// settings gave it, so that a list emptied again puts the environment back
// rather than leaving a path the window no longer reads.
var kubeconfigSetByUs bool

// UseKubeconfigs points the client at the files the user listed, in that order:
// the first file that names a context wins, as kubectl merges them. An empty
// list leaves the environment alone, unless it was UseKubeconfigs that set it:
// a window that forgot its list reads the default again.
func UseKubeconfigs(paths []string) {
	env := clientcmd.RecommendedConfigPathEnvVar
	if len(paths) == 0 {
		if kubeconfigSetByUs {
			os.Unsetenv(env)
			kubeconfigSetByUs = false
		}
		return
	}
	os.Setenv(env, strings.Join(paths, string(os.PathListSeparator)))
	kubeconfigSetByUs = true
}

// KubeconfigProblems names what is wrong with each path of the list, for the
// settings page: a file that is not there, or one that is a directory. client-go
// skips a file it cannot read, which is the right thing to do and the wrong
// thing to hide: a window reading less than its list says so.
func KubeconfigProblems(paths []string) []string {
	var out []string
	for _, path := range paths {
		info, err := os.Stat(path)
		switch {
		case err != nil:
			out = append(out, path+": "+err.Error())
		case info.IsDir():
			out = append(out, path+": is a directory")
		}
	}
	return out
}

// ScanKubeconfigDirs discovers non-directory files inside each directory in order.
func ScanKubeconfigDirs(dirs []string) (files, problems []string) {
	seen := map[string]bool{}
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			problems = append(problems, dir+": "+err.Error())
			continue
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			names = append(names, entry.Name())
		}
		sort.Strings(names)
		for _, name := range names {
			full := filepath.Join(dir, name)
			if !seen[full] {
				seen[full] = true
				files = append(files, full)
			}
		}
	}
	return files, problems
}

// ImportKubeconfigYAML validates raw kubeconfig YAML and writes it into dir
// (defaulting to ~/.kube/kubelens-imported) with 0600 permissions.
func ImportKubeconfigYAML(rawYAML, dir, fileName string) (string, error) {
	trimmed := strings.TrimSpace(rawYAML)
	if trimmed == "" {
		return "", errors.New("kubeconfig YAML is empty")
	}
	cfg, err := clientcmd.Load([]byte(trimmed))
	if err != nil {
		return "", fmt.Errorf("invalid kubeconfig YAML: %w", err)
	}
	if len(cfg.Contexts) == 0 && len(cfg.Clusters) == 0 {
		return "", errors.New("kubeconfig YAML defines no contexts or clusters")
	}
	if strings.TrimSpace(dir) == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("locate home directory: %w", err)
		}
		dir = filepath.Join(home, ".kube", "kubelens-imported")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create import directory: %w", err)
	}
	safe := sanitizeImportName(fileName)
	if safe == "" {
		safe = "imported"
	}
	if !strings.HasSuffix(strings.ToLower(safe), ".yaml") && !strings.HasSuffix(strings.ToLower(safe), ".yml") {
		safe += ".yaml"
	}
	dest := filepath.Join(dir, safe)
	if err := os.WriteFile(dest, []byte(trimmed+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write imported kubeconfig: %w", err)
	}
	return dest, nil
}

func sanitizeImportName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), ".")
}
