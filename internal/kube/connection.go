package kube

import (
	"context"
	"fmt"
	"sort"
	"sync/atomic"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/xushc/kubelens/internal/model"
)

// connectTimeout bounds the one call a connection makes while it opens, so an
// unreachable API server cannot hold the window in "connecting" forever.
const connectTimeout = 8 * time.Second

// Connection is one cluster context, open: the API client, the pods the window
// watches and the namespaces that client may list.
//
// A connection belongs to the window: an app calls SetNamespace, Take and
// Close from its main thread only. The watch goroutine touches nothing but the
// pod source its handlers were given and signal.
type Connection struct {
	client     kubernetes.Interface
	ctx        context.Context
	wake       func() // set before the first watch starts
	signalled  atomic.Bool
	src        *podSource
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
	if err != nil {
		return nil, fmt.Errorf("context %q: %w", contextName, err)
	}
	return conn, nil
}

// newConnection wraps a client and reads its namespaces, so tests can pass a
// fake one.
func newConnection(ctx context.Context, client kubernetes.Interface) (*Connection, error) {
	c := &Connection{client: client, ctx: ctx}
	names, err := listNamespaces(ctx, client)
	switch {
	case err == nil:
		c.namespaces = names
	case tolerateNamespaces(err):
		// The cluster answered: it just will not list namespaces for these
		// credentials, which still leaves every pod of every namespace in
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

// Synced reports whether the watch has listed the pods it watches. Until it
// has, an empty table means "not yet", not "none".
func (c *Connection) Synced() bool { return c.informer != nil && c.informer.HasSynced() }

// SetWake hands the connection the way to ask for a frame once the watch has
// something new. It must be called before SetNamespace starts a watch.
func (c *Connection) SetWake(wake func()) { c.wake = wake }

// SetNamespace watches one namespace, or every namespace when ns is empty. The
// previous watch stops; its rows stay in the table until the new one lists.
func (c *Connection) SetNamespace(ns string) {
	if c.src != nil && c.namespace == ns {
		return
	}
	if c.stop != nil {
		c.stop()
		c.stop = nil
	}
	c.namespace = ns
	src := newPodSource()
	c.src = src

	watchCtx, stop := context.WithCancel(c.ctx)
	c.stop = stop
	informer := cache.NewSharedIndexInformer(
		c.listWatch(ns),
		&corev1.Pod{},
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

// listWatch lists and watches pods through the client, so the same code runs
// against a real cluster and a fake one.
func (c *Connection) listWatch(ns string) cache.ListerWatcher {
	pods := c.client.CoreV1().Pods(ns)
	return podListWatch{&cache.ListWatch{
		ListFunc: func(options metav1.ListOptions) (runtime.Object, error) {
			return pods.List(c.ctx, options)
		},
		WatchFunc: func(options metav1.ListOptions) (watch.Interface, error) {
			return pods.Watch(c.ctx, options)
		},
	}}
}

// podListWatch is a list watch that asks client-go to list and then watch,
// rather than to open the newer watch-list stream. Watch-list is turned on by
// default in client-go 0.37, and a cluster that does not know it answers with
// an error that leaves the cache empty; listing and watching works against
// every version Kubelens meets.
type podListWatch struct{ *cache.ListWatch }

func (podListWatch) IsWatchListSemanticsUnSupported() bool { return true }

// Take returns the rows the watch holds now and whether anything changed since
// the last call: the frame's one chance to rebuild its table (DESIGN §4.2).
func (c *Connection) Take() ([]model.Row, bool) {
	// Cleared before the rows are read: a change that lands in between signals
	// the next frame, which then finds it.
	c.signalled.Store(false)
	if c.src == nil {
		return nil, false
	}
	return c.src.take()
}

// Pod reads one pod the watch holds, with its YAML, for the detail panel. It
// runs when the panel opens, not per frame.
func (c *Connection) Pod(namespace, name string) (model.PodDetail, bool) {
	if c.src == nil {
		return model.PodDetail{}, false
	}
	pod, ok := c.src.get(namespace, name)
	if !ok {
		return model.PodDetail{}, false
	}
	return PodDetail(pod), true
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
