package kube

import (
	"context"
	"sync/atomic"

	"k8s.io/client-go/tools/cache"

	"github.com/xushc/kubelens/internal/model"
)

// watchLimit bounds how many watches a connection keeps alive at once. Leaving
// a kind and coming back to it is the common move, and a watch is cheap, but a
// cluster with a hundred kinds in a few namespaces is not free: past this many,
// the least recently used watch stops and gives its objects back (DESIGN §7.2).
const watchLimit = 6

// watchKey names one watch: a kind in a namespace, empty for every namespace,
// which is also the key of a cluster-scoped kind.
type watchKey struct {
	kind      string
	namespace string
}

// watch is one informer and what the window last made of it. The rows are kept
// beside the objects so coming back to a watch hands its table over at once,
// rather than showing an empty table until the cluster lists it again.
type watchEntry struct {
	key      watchKey
	kind     Kind
	src      *resourceSource
	informer cache.SharedIndexInformer
	stop     context.CancelFunc
	rows     []model.Row
	// fresh says the window has not shown this watch's rows since it came
	// back, so the next take hands them over even if nothing changed.
	fresh bool
	// active says the window shows this watch now: an event on another watch
	// changes a table nobody looks at, and asks for no frame.
	active atomic.Bool
	// used orders the watches for eviction; the smallest goes first.
	used int64
}

// close stops the watch and gives back what it held.
func (w *watchEntry) close() {
	if w.stop != nil {
		w.stop()
		w.stop = nil
	}
	w.src, w.informer, w.rows = nil, nil, nil
}

// activate points the connection at the kind and namespace it shows now: a
// watch that is already open comes back with what it holds, a new one starts in
// the background, and the pool over its limit loses its oldest watch.
func (c *Connection) activate() {
	namespace := c.namespace
	if c.kind.ClusterScoped {
		namespace = ""
	}
	key := watchKey{kind: c.kind.Name, namespace: namespace}
	if w, ok := c.watches[key]; ok {
		if c.current != w {
			w.fresh = true
		}
		c.show(w)
		return
	}
	c.startWatch(key, c.kind, namespace, true)
}

// show makes w the watch the window reads, and touches it for the eviction
// order.
func (c *Connection) show(w *watchEntry) {
	if c.current != nil {
		c.current.active.Store(false)
	}
	c.clock++
	w.used = c.clock
	w.active.Store(true)
	c.current = w
}

// startWatch opens a watch for a kind in a namespace. A watch the window shows
// becomes the one it reads; a watch started only to keep a split pane live
// stays out of the way, but still asks for frames: the pane is on screen.
func (c *Connection) startWatch(key watchKey, kind Kind, namespace string, show bool) {
	if c.watches == nil {
		c.watches = map[watchKey]*watchEntry{}
	}
	src := newResourceSource()
	watchCtx, stop := context.WithCancel(c.ctx)
	w := &watchEntry{key: key, kind: kind, src: src, stop: stop, fresh: true}
	informer := cache.NewSharedIndexInformer(
		kind.listerWatcher(watchCtx, c.client, c.dyn, namespace),
		kind.Object,
		0, // no resync: the watch keeps the cache current
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc},
	)
	w.informer = informer
	informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(obj any) { src.onAdd(obj); c.signal(w) },
		UpdateFunc: func(_, obj any) { src.onUpdate(nil, obj); c.signal(w) },
		DeleteFunc: func(obj any) { src.onDelete(obj); c.signal(w) },
	})
	c.watches[key] = w
	if show {
		c.show(w)
	} else {
		c.clock++
		w.used = c.clock
		w.active.Store(true)
	}
	go informer.Run(watchCtx.Done())
	c.evict()
}

// Warm keeps a watch open for a kind in a namespace the window does not show,
// as the pane on the other side of a split needs: it reads the cluster while
// the window acts on the other pane. It reports whether the pool holds a watch
// for that kind, which a kind the cluster does not serve does not get.
func (c *Connection) Warm(kindName, namespace string) bool {
	kind, ok := c.kindNamed(kindName)
	if !ok {
		return false
	}
	if kind.ClusterScoped {
		namespace = ""
	}
	key := watchKey{kind: kindName, namespace: namespace}
	if w, ok := c.watches[key]; ok {
		c.clock++
		w.used = c.clock
		w.active.Store(true)
		return true
	}
	c.startWatch(key, kind, namespace, false)
	return true
}

// SyncedOf reports whether the watch for kind in namespace has listed. The
// Applications page uses it to tell "still listing" from "the credentials
// cannot list", without treating the window's current watch as that answer.
func (c *Connection) SyncedOf(kindName, namespace string) bool {
	kind, ok := c.kindNamed(kindName)
	if !ok {
		return false
	}
	if kind.ClusterScoped {
		namespace = ""
	}
	w := c.watches[watchKey{kind: kindName, namespace: namespace}]
	return w != nil && w.informer != nil && w.informer.HasSynced()
}

// TakeOf returns what a watch the window does not show holds, and whether it
// changed since the last call: the rows of a split pane's kind, which the pool
// keeps current without making it the watch the window reads.
func (c *Connection) TakeOf(kindName, namespace string) ([]model.Row, bool) {
	w, ok := c.watches[watchKey{kind: kindName, namespace: namespace}]
	if !ok {
		return nil, false
	}
	c.clock++
	w.used = c.clock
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

// evict stops the least recently used watches while the pool is over its limit.
// The watch the window shows now is never evicted.
func (c *Connection) evict() {
	for len(c.watches) > c.limit {
		var oldest *watchEntry
		for _, w := range c.watches {
			if w == c.current {
				continue
			}
			if oldest == nil || w.used < oldest.used {
				oldest = w
			}
		}
		if oldest == nil {
			return
		}
		oldest.close()
		delete(c.watches, oldest.key)
	}
}
