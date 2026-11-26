package app

import (
	"path/filepath"
	"testing"
	"time"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/xushc/kubelens/internal/kube"
)

// TestRealClusterKubeconfigList reads the cluster's contexts from two files at
// once, the way kubectl merges a KUBECONFIG list: both contexts are there, and
// the second one connects.
//
//	KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterKubeconfigList -v

func TestRealClusterKubeconfigList(t *testing.T) {
	realClusterSkip(t)

	// The kubeconfig this machine is set up with, copied so the test can name
	// it in a list of its own.
	first, err := clientcmd.NewDefaultClientConfigLoadingRules().Load()
	if err != nil {
		t.Fatalf("read the kubeconfig: %v", err)
	}
	if len(first.Contexts) == 0 {
		t.Skip("the kubeconfig has no contexts to read twice")
	}
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "first.yaml")
	if err := clientcmd.WriteToFile(*first, firstPath); err != nil {
		t.Fatalf("write the first kubeconfig: %v", err)
	}
	// A second file naming one context of the same cluster as another: what a
	// person with a work and a home file has.
	twin := clientcmdapi.NewConfig()
	twin.Clusters = first.Clusters
	twin.AuthInfos = first.AuthInfos
	twin.CurrentContext = ""
	for name, ctx := range first.Contexts {
		twin.Contexts[name] = ctx
		other := *ctx
		twin.Contexts["kubelens-twin"] = &other
		break
	}
	secondPath := filepath.Join(dir, "second.yaml")
	if err := clientcmd.WriteToFile(*twin, secondPath); err != nil {
		t.Fatalf("write the second kubeconfig: %v", err)
	}
	kube.UseKubeconfigs([]string{firstPath, secondPath})
	t.Cleanup(func() { kube.UseKubeconfigs(nil) })

	contexts, _, err := kube.LoadContexts()
	if err != nil {
		t.Fatalf("read the list: %v", err)
	}
	found := false
	for _, ctx := range contexts {
		if ctx.Name == "kubelens-twin" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the merged list has no kubelens-twin: %v", contexts)
	}

	s := New()
	defer s.Close()
	s.Start()
	waitSynced(t, s, 30*time.Second)

	twinIdx := -1
	for i, ctx := range s.contexts {
		if ctx.Name == "kubelens-twin" {
			twinIdx = i
		}
	}
	if twinIdx < 0 {
		t.Fatal("the window listed no kubelens-twin")
	}
	s.activate(twinIdx)
	waitSynced(t, s, 30*time.Second)
	if s.active != "kubelens-twin" {
		t.Errorf("the window shows %q, want kubelens-twin", s.active)
	}
	s.setKind(kube.KindPods)
	s.flush()
	waitAnyRows(t, s, 60*time.Second)
	t.Logf("read %d contexts from two files; %d pods through the second one", len(s.contexts), len(s.shown))
}
