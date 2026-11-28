// Command kubelens-mcp runs a stdio Model Context Protocol (MCP) server for
// inspecting Kubernetes Deployments and updating their container images.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/store"
)

// serverVersion is overwritten at link time in release builds:
// go build -ldflags "-X main.serverVersion=<ver>"
var serverVersion = "0.0.1"

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "kubelens-mcp: %v\n", err)
		os.Exit(1)
	}
}

type cliOptions struct {
	contextName string
	kubeconfig  string
	timeout     time.Duration
	readOnly    bool
	showVersion bool
}

func run(args []string, in io.Reader, out, errOut io.Writer) error {
	var opts cliOptions
	fs := flag.NewFlagSet("kubelens-mcp", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.StringVar(&opts.contextName, "context", "", "default kubeconfig context (defaults to Kubelens config lastContext, then current-context)")
	fs.StringVar(&opts.kubeconfig, "kubeconfig", "", "kubeconfig path(s) override (defaults to KUBECONFIG env or Kubelens config)")
	fs.DurationVar(&opts.timeout, "timeout", 15*time.Second, "per-request Kubernetes API timeout")
	fs.BoolVar(&opts.readOnly, "read-only", false, "disable set_deployment_image and expose read-only Deployment tools only")
	fs.BoolVar(&opts.showVersion, "version", false, "print version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if opts.showVersion {
		_, err := fmt.Fprintf(out, "kubelens-mcp %s\n", serverVersion)
		return err
	}
	if opts.timeout <= 0 {
		return errors.New("--timeout must be positive")
	}

	provider, err := newKubeClientProvider(opts)
	if err != nil {
		return err
	}
	defer provider.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	srv := newMCPServer(provider, opts.timeout, opts.readOnly)
	return srv.Serve(ctx, in, out)
}

type kubeClientProvider struct {
	defaultContext string
	prefs          map[string]store.ClusterPrefs

	mu      sync.Mutex
	clients map[string]cachedClient
}

type cachedClient struct {
	client  kubernetes.Interface
	cleanup func()
}

func newKubeClientProvider(opts cliOptions) (*kubeClientProvider, error) {
	cfg := loadReadOnlyConfig()
	explicitKubeconfig := strings.TrimSpace(opts.kubeconfig) != "" || strings.TrimSpace(os.Getenv(clientcmd.RecommendedConfigPathEnvVar)) != ""
	if strings.TrimSpace(opts.kubeconfig) != "" {
		kube.UseKubeconfigs(filepath.SplitList(opts.kubeconfig))
	} else if !explicitKubeconfig {
		paths := collectConfiguredKubeconfigs(cfg)
		if len(paths) > 0 {
			kube.UseKubeconfigs(paths)
		}
	}

	defaultCtx := strings.TrimSpace(opts.contextName)
	if defaultCtx == "" && !explicitKubeconfig {
		defaultCtx = strings.TrimSpace(cfg.LastContext)
	}

	return &kubeClientProvider{
		defaultContext: defaultCtx,
		prefs:          cfg.ClusterPrefs,
		clients:        map[string]cachedClient{},
	}, nil
}

func loadReadOnlyConfig() store.Config {
	path, err := store.Path()
	if err != nil {
		return store.Config{Version: store.Version}
	}
	cfg, err := store.Load(path)
	if err != nil {
		return store.Config{Version: store.Version}
	}
	return cfg
}

func collectConfiguredKubeconfigs(cfg store.Config) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range cfg.Kubeconfigs {
		add(p)
	}
	scanned, _ := kube.ScanKubeconfigDirs(cfg.KubeconfigDirs)
	for _, p := range scanned {
		add(p)
	}
	return out
}

func (p *kubeClientProvider) ForContext(requested string) (kubernetes.Interface, string, error) {
	ctxName := strings.TrimSpace(requested)
	if ctxName == "" {
		ctxName = p.defaultContext
	}
	resolved, err := resolveEffectiveContextName(ctxName)
	if err != nil {
		return nil, "", err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if cached, ok := p.clients[resolved]; ok {
		return cached.client, resolved, nil
	}

	var connOpts kube.ConnectOptions
	if pref, ok := p.prefs[resolved]; ok {
		connOpts = kube.ConnectOptions{
			InsecureSkipTLS: pref.InsecureSkipTLS,
			ProxyURL:        strings.TrimSpace(pref.ProxyURL),
		}
	}
	client, cleanup, err := kube.NewTypedClient(resolved, connOpts)
	if err != nil {
		return nil, "", err
	}
	p.clients[resolved] = cachedClient{client: client, cleanup: cleanup}
	return client, resolved, nil
}

func (p *kubeClientProvider) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, c := range p.clients {
		if c.cleanup != nil {
			c.cleanup()
		}
		delete(p.clients, k)
	}
}

func resolveEffectiveContextName(requested string) (string, error) {
	if requested != "" {
		return requested, nil
	}
	raw, err := clientcmd.NewDefaultClientConfigLoadingRules().Load()
	if err != nil {
		return "", fmt.Errorf("load kubeconfig: %w", err)
	}
	if strings.TrimSpace(raw.CurrentContext) == "" {
		return "", errors.New("no kubeconfig context selected (pass context, --context, or set current-context)")
	}
	return raw.CurrentContext, nil
}
