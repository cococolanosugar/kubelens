package kube

import (
	"context"
	"fmt"
	"sort"
	"sync/atomic"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/xushc/kubelens/internal/model"
)

// connectTimeout bounds the one call a connection makes while it opens, so an
// unreachable API server cannot hold the window in "connecting" forever.
const connectTimeout = 8 * time.Second

// Connection is one cluster context, open: the API client, the kind it shows,
// the objects it watches and the namespaces that client may list.
//
// A connection belongs to the window: an app calls SetKind, SetNamespace, Take,
// Detail and Close from its main thread only. The watch goroutine touches
// nothing but the source its handlers were given and signal.
type Connection struct {
	client kubernetes.Interface
	// rest is the configuration the client was made from, kept for the calls
	// that open a stream of their own: exec and port-forward.
	rest *rest.Config
	// dyn writes objects by their resource, which is what server-side apply
	// needs: any kind, without a typed client per kind. It also watches the
	// kinds the cluster defines.
	dyn dynamic.Interface
	// disco lists the resources the cluster serves, so its own kinds can join
	// the catalog.
	disco      discovery.DiscoveryInterface
	ctx        context.Context
	wake       func() // set before the first watch starts
	signalled  atomic.Bool
	kinds      []Kind // the catalog: the shipped kinds and the cluster's own
	kind       Kind
	src        *resourceSource
	informer   cache.SharedIndexInformer
	namespace  string
	stop       context.CancelFunc
	namespaces []string
	nsErr      string
}

// Connect opens contextName from the user's kubeconfig. ctx lives as long as
// the window: cancelling it stops every watch.
func Connect(ctx context.Context, contextName string) (*Connection, error) {
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{CurrentContext: contextName},
	).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("context %q: %w", contextName, err)
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("context %q: %w", contextName, err)
	}
	conn, err := newConnection(ctx, client)
	if err == nil {
		conn.rest = cfg
		conn.dyn, err = dynamic.NewForConfig(cfg)
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("context %q: %w", contextName, err)
		}
		conn.disco, err = discovery.NewDiscoveryClientForConfig(cfg)
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("context %q: %w", contextName, err)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("context %q: %w", contextName, err)
	}
	return conn, nil
}

// newConnection wraps a client and reads its namespaces, so tests can pass a
// fake one.
func newConnection(ctx context.Context, client kubernetes.Interface) (*Connection, error) {
	c := &Connection{client: client, ctx: ctx, kinds: Kinds()}
	c.kind = c.kinds[0]
	names, err := listNamespaces(ctx, client)
	switch {
	case err == nil:
		c.namespaces = names
	case tolerateNamespaces(err):
		// The cluster answered: it just will not list namespaces for these
		// credentials, which still leaves every object of every namespace in
		// reach (DESIGN §8).
		c.nsErr = err.Error()
	default:
		// The cluster did not answer at all: the window says so rather than
		// showing an empty table.
		return nil, err
	}
	return c, nil
}

// tolerateNamespaces reports whether a refused namespace list still leaves a
// usable connection. Anything else, a refused connection or a TLS failure, is
// a cluster that is not there.
func tolerateNamespaces(err error) bool {
	return apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) || apierrors.IsNotFound(err)
}

// listNamespaces reads the namespaces the credentials may see.
func listNamespaces(ctx context.Context, client kubernetes.Interface) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	list, err := client.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(list.Items))
	for _, ns := range list.Items {
		names = append(names, ns.Name)
	}
	sort.Strings(names)
	return names, nil
}

// Namespaces lists the namespaces the cluster let this connection read.
func (c *Connection) Namespaces() []string { return c.namespaces }

// NamespaceError says why the namespace list is empty, empty when it is not.
func (c *Connection) NamespaceError() string { return c.nsErr }

// Kind is the kind the connection shows now.
func (c *Connection) Kind() Kind { return c.kind }

// KindNames lists the kinds the window can show, in sidebar order.
func KindNames() []string {
	names := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		names = append(names, kind.Name)
	}
	return names
}

// Synced reports whether the watch has listed what it watches. Until it has,
// an empty table means "not yet", not "none".
func (c *Connection) Synced() bool { return c.informer != nil && c.informer.HasSynced() }

// SetWake hands the connection the way to ask for a frame once the watch has
// something new. It must be called before the first watch starts.
func (c *Connection) SetWake(wake func()) { c.wake = wake }

// SetKind shows another kind: the watch of the kind left behind stops, and its
// rows stay in the table until the new one lists.
func (c *Connection) SetKind(name string) {
	if c.kind.Name == name {
		return
	}
	kind, ok := c.kindNamed(name)
	if !ok {
		return
	}
	c.kind = kind
	c.restart()
}

// kindNamed finds a kind of this connection's catalog by the name the sidebar
// shows.
func (c *Connection) kindNamed(name string) (Kind, bool) {
	for _, kind := range c.kinds {
		if kind.Name == name {
			return kind, true
		}
	}
	return Kind{}, false
}

// Resource is where the API serves a kind of this connection's catalog, for the
// calls that take a resource rather than a kind name: apply and delete.
func (c *Connection) Resource(name string) (schema.GroupVersionResource, bool) {
	kind, ok := c.kindNamed(name)
	if !ok {
		return schema.GroupVersionResource{}, false
	}
	return kind.Resource, true
}

// Kinds lists the catalog the connection can show: the kinds Kubelens ships,
// then the ones the cluster defines.
func (c *Connection) Kinds() []Kind { return append([]Kind(nil), c.kinds...) }

// Discover lists the resource kinds the cluster defines beyond the ones
// Kubelens ships, and adds them to this connection's catalog: a CRD installed
// tomorrow is browsable without a new build.
func (c *Connection) Discover(ctx context.Context) ([]Kind, error) {
	if c.disco == nil || c.dyn == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, discoverTimeout)
	defer cancel()
	found, err := Discover(ctx, c.disco, c.dyn)
	if err != nil {
		return nil, err
	}
	for _, kind := range found {
		if _, ok := c.kindNamed(kind.Name); ok {
			continue
		}
		c.kinds = append(c.kinds, kind)
	}
	return found, nil
}

// SetNamespace watches one namespace, or every namespace when ns is empty.
func (c *Connection) SetNamespace(ns string) {
	if c.src != nil && c.namespace == ns {
		return
	}
	c.namespace = ns
	c.restart()
}

// restart stops the watch and starts one for the kind and namespace the
// connection shows now. A cluster-scoped kind watches everything.
func (c *Connection) restart() {
	if c.stop != nil {
		c.stop()
		c.stop = nil
	}
	namespace := c.namespace
	if c.kind.ClusterScoped {
		namespace = ""
	}

	src := newResourceSource()
	c.src = src
	watchCtx, stop := context.WithCancel(c.ctx)
	c.stop = stop

	informer := cache.NewSharedIndexInformer(
		c.kind.listerWatcher(watchCtx, c.client, c.dyn, namespace),
		c.kind.Object,
		0, // no resync: the watch keeps the cache current
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc},
	)
	c.informer = informer
	informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(obj any) { src.onAdd(obj); c.signal() },
		UpdateFunc: func(_, obj any) { src.onUpdate(nil, obj); c.signal() },
		DeleteFunc: func(obj any) { src.onDelete(obj); c.signal() },
	})
	go informer.Run(watchCtx.Done())
}

// Take returns the rows the watch holds now and whether anything changed since
// the last call: the frame's one chance to rebuild its table (DESIGN §4.2).
func (c *Connection) Take() ([]model.Row, bool) {
	// Cleared before the rows are read: a change that lands in between signals
	// the next frame, which then finds it.
	c.signalled.Store(false)
	if c.src == nil {
		return nil, false
	}
	return c.src.take(c.kind.Row)
}

// Detail reads one object the watch holds, with its YAML, for the panel. It
// runs when the panel opens, not per frame.
func (c *Connection) Detail(namespace, name string) (model.Detail, bool) {
	if c.src == nil {
		return model.Detail{}, false
	}
	obj, ok := c.src.get(namespace, name)
	if !ok {
		return model.Detail{}, false
	}
	return c.kind.Detail(obj), true
}

// signal asks for a frame once per batch of changes rather than once per
// event: the flag stays set until a frame takes the rows.
func (c *Connection) signal() {
	if c.wake == nil || !c.signalled.CompareAndSwap(false, true) {
		return
	}
	c.wake()
}

// Close stops the watch. The client holds no goroutines of its own, and its
// pooled connections go with the process.
func (c *Connection) Close() error {
	if c.stop != nil {
		c.stop()
		c.stop = nil
	}
	c.src, c.informer = nil, nil
	return nil
}
