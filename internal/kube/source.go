package kube

import (
	"sort"
	"sync"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/tools/cache"

	"github.com/xushc/kubelens/internal/model"
)

// resourceSource is the window's copy of the objects it watches. The watch
// goroutine writes it as events come, the window reads it once per frame: an
// event only marks the source changed, and Take rebuilds the rows, so a cluster
// that sends a thousand events a second still costs one rebuild per frame
// (DESIGN §4.2).
type resourceSource struct {
	mu      sync.Mutex
	objects map[string]any
	changed bool
}

func newResourceSource() *resourceSource {
	return &resourceSource{objects: map[string]any{}}
}

// onAdd, onUpdate and onDelete are the informer's handlers. The objects they
// are given belong to the informer, which never changes one in place: a change
// arrives as a new object, so the source only keeps the pointer.
func (p *resourceSource) onAdd(obj any)       { p.put(obj) }
func (p *resourceSource) onUpdate(_, obj any) { p.put(obj) }

func (p *resourceSource) onDelete(obj any) {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = tombstone.Obj
	}
	p.drop(obj)
}

func (p *resourceSource) put(obj any) {
	key, ok := objectKey(obj)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.objects[key] = obj
	p.changed = true
}

// touch marks the source changed so the next frame rebuilds its rows. The
// objects are unchanged: a Resource Slice's Allocated count is read from
// ResourceClaims, which are not this watch.
func (p *resourceSource) touch() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.changed = true
	p.mu.Unlock()
}

func (p *resourceSource) drop(obj any) {
	key, ok := objectKey(obj)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.objects, key)
	p.changed = true
}

// get returns the object the source holds, for the detail panel.
func (p *resourceSource) get(namespace, name string) (any, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	obj, ok := p.objects[namespace+"/"+name]
	return obj, ok
}

// take returns the rows of every object the source holds and whether anything
// changed since the last call. It reports no rows when nothing changed, so the
// caller keeps the table it already has.
func (p *resourceSource) take(row func(any) model.Row) ([]model.Row, bool) {
	p.mu.Lock()
	changed := p.changed
	p.changed = false
	objects := make([]any, 0, len(p.objects))
	if changed {
		for _, obj := range p.objects {
			objects = append(objects, obj)
		}
	}
	p.mu.Unlock()
	if !changed {
		return nil, false
	}

	rows := make([]model.Row, 0, len(objects))
	for _, obj := range objects {
		rows = append(rows, row(obj))
	}
	// A stable order before the table sorts as the user asked, so the first
	// frame of a switch is not in map order.
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Namespace != rows[j].Namespace {
			return rows[i].Namespace < rows[j].Namespace
		}
		return rows[i].Name < rows[j].Name
	})
	return rows, true
}

// objectKey names an object within its kind, as the source stores it.
func objectKey(obj any) (string, bool) {
	accessor, err := meta.Accessor(obj)
	if err != nil {
		return "", false
	}
	return accessor.GetNamespace() + "/" + accessor.GetName(), true
}
