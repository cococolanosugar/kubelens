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
	watches    map[watchKey]*watchEntry // the open watches, by kind and namespace
	current    *watchEntry              // the one the window reads
	clock      int64                    // orders the watches for eviction
	limit      int                      // how many watches stay open
	namespace  string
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
	c := &Connection{client: client, ctx: ctx, kinds: Kinds(), watches: map[watchKey]*watchEntry{}, limit: watchLimit}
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
func (c *Connection) Synced() bool {
	w := c.current
	return w != nil && w.informer.HasSynced()
}

// SetWake hands the connection the way to ask for a frame once the watch has
// something new. It must be called before the first watch starts.
func (c *Connection) SetWake(wake func()) { c.wake = wake }

// SetKind shows another kind: the watch left behind stays open while there is
// room for it, so coming back is instant; past the pool's limit the least
// recently used one stops.
func (c *Connection) SetKind(name string) {
	if c.kind.Name == name {
		// The first kind a fresh connection shows still needs its watch.
		if c.current == nil {
			c.activate()
		}
		return
	}
	kind, ok := c.kindNamed(name)
	if !ok {
		return
	}
	c.kind = kind
	c.activate()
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

// Watches reports how many watches the pool holds now, which no caller but a
// test needs: the pool bounds itself (DESIGN §7.2).
func (c *Connection) Watches() int { return len(c.watches) }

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
	if c.current != nil && c.namespace == ns {
		return
	}
	c.namespace = ns
	c.activate()
}

// Take returns the rows the watch holds now and whether anything changed since
// the last call: the frame's one chance to rebuild its table (DESIGN §4.2). A
// watch the window comes back to reports what it holds, even if nothing has
// changed since it was left, so the table fills at once.
func (c *Connection) Take() ([]model.Row, bool) {
	// Cleared before the rows are read: a change that lands in between signals
	// the next frame, which then finds it.
	c.signalled.Store(false)
	w := c.current
	if w == nil {
		return nil, false
	}
	rows, changed := w.src.take(w.kind.Row)
	if changed {
		w.rows = rows
	}
	if !changed && !w.fresh {
		return w.rows, false
	}
	w.fresh = false
	return w.rows, true
}

// Detail reads one object the watch holds, with its YAML, for the panel. It
// runs when the panel opens, not per frame.
func (c *Connection) Detail(namespace, name string) (model.Detail, bool) {
	w := c.current
	if w == nil {
		return model.Detail{}, false
	}
	obj, ok := w.src.get(namespace, name)
	if !ok {
		return model.Detail{}, false
	}
	return w.kind.Detail(obj), true
}

// signal asks for a frame once per batch of changes rather than once per
// event: the flag stays set until a frame takes the rows. A watch the window is
// not showing changes a table nobody looks at, so it asks for no frame.
func (c *Connection) signal(w *watchEntry) {
	if !w.active.Load() || c.wake == nil || !c.signalled.CompareAndSwap(false, true) {
		return
	}
	c.wake()
}

// Close stops every watch. The client holds no goroutines of its own, and its
// pooled connections go with the process.
func (c *Connection) Close() error {
	for _, w := range c.watches {
		w.close()
	}
	c.watches = map[watchKey]*watchEntry{}
	c.current = nil
	return nil
}
