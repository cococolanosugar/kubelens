package kube

import (
	"os"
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
