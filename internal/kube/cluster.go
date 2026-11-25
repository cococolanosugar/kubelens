// Package kube is the Kubernetes data layer: kubeconfig, clusters and (from M1)
// the informer cache. It must not import the UI or mygo.
package kube

import (
	"fmt"
	"sort"

	"k8s.io/client-go/tools/clientcmd"
)

// Context is one entry of the user's kubeconfig.
type Context struct {
	// Name is the context name, as kubectl and Lens show it.
	Name string
	// Cluster is the cluster the context points at.
	Cluster string
	// Server is the API server URL of that cluster.
	Server string
	// Current reports whether the kubeconfig marks this context as current.
	Current bool
}

// LoadContexts lists the contexts of the user's kubeconfig: the files named by
// KUBECONFIG, or else ~/.kube/config. It returns the current context too.
func LoadContexts() ([]Context, string, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	cfg, err := rules.Load()
	if err != nil {
		return nil, "", err
	}
	if len(cfg.Contexts) == 0 {
		return nil, "", fmt.Errorf("no contexts in %s", rules.GetDefaultFilename())
	}

	names := make([]string, 0, len(cfg.Contexts))
	for name := range cfg.Contexts {
		names = append(names, name)
	}
	sort.Strings(names)

	contexts := make([]Context, 0, len(names))
	for _, name := range names {
		ctx := cfg.Contexts[name]
		server := ""
		if cluster, ok := cfg.Clusters[ctx.Cluster]; ok {
			server = cluster.Server
		}
		contexts = append(contexts, Context{
			Name:    name,
			Cluster: ctx.Cluster,
			Server:  server,
			Current: name == cfg.CurrentContext,
		})
	}
	return contexts, cfg.CurrentContext, nil
}
