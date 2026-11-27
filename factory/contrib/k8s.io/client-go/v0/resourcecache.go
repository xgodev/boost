package client

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/xgodev/boost/model/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"
)

// ResourceCache keeps every object of one resource (a CRD, typically) in a
// local cache fed by list+watch, signals changes on a coalesced channel and
// writes the status subresource.
//
// The watch uses client-go's defaults: watch-list (sendInitialEvents) when
// the API server supports it, plain LIST then WATCH otherwise.
type ResourceCache struct {
	client    dynamic.ResourceInterface
	gvr       schema.GroupVersionResource
	informer  cache.SharedIndexInformer
	changes   chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	startOnce sync.Once
}

// NewResourceCache builds the cache of gvr in namespace ("" = all
// namespaces). Nothing is read until Start.
func NewResourceCache(client dynamic.Interface, gvr schema.GroupVersionResource, namespace string) *ResourceCache {
	ctx, cancel := context.WithCancel(context.Background())
	c := &ResourceCache{
		client:   client.Resource(gvr),
		gvr:      gvr,
		informer: NewDynamicInformer(client, gvr, namespace, 0),
		changes:  make(chan struct{}, 1),
		ctx:      ctx,
		cancel:   cancel,
	}
	// intentional: the registration handle is only needed to remove the handler, which never happens.
	_, _ = c.informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(any) { c.signal() },
		UpdateFunc: func(any, any) { c.signal() },
		DeleteFunc: func(any) { c.signal() },
	})
	return c
}

// Start runs the list+watch in the background and blocks until the cache
// has synced; it fails when ctx (the start timeout) ends first. The watch
// keeps running until Stop.
func (c *ResourceCache) Start(ctx context.Context) error {
	c.startOnce.Do(func() { go c.informer.RunWithContext(c.ctx) })
	if !cache.WaitForCacheSync(ctx.Done(), c.informer.HasSynced) {
		return errors.Internalf("cache of %s did not sync: %v", c.gvr.String(), ctx.Err())
	}
	return nil
}

// Stop ends the watch.
func (c *ResourceCache) Stop() {
	c.cancel()
}

// Informer returns the underlying informer, for indexers or handlers of
// your own.
func (c *ResourceCache) Informer() cache.SharedIndexInformer {
	return c.informer
}

// Changes receives a value after objects were added, updated or deleted.
// Changes that arrive before the value is read coalesce into one, so the
// reader re-reads List instead of counting events.
func (c *ResourceCache) Changes() <-chan struct{} {
	return c.changes
}

// List returns the cached objects.
func (c *ResourceCache) List() []*unstructured.Unstructured {
	items := c.informer.GetStore().List()
	out := make([]*unstructured.Unstructured, 0, len(items))
	for _, it := range items {
		if u, ok := it.(*unstructured.Unstructured); ok {
			out = append(out, u)
		}
	}
	return out
}

// Get returns the cached object namespace/name ("" namespace for a
// cluster-scoped resource).
func (c *ResourceCache) Get(namespace, name string) (*unstructured.Unstructured, bool) {
	key := name
	if namespace != "" {
		key = namespace + "/" + name
	}
	it, ok, err := c.informer.GetStore().GetByKey(key)
	if err != nil || !ok {
		return nil, false
	}
	u, ok := it.(*unstructured.Unstructured)
	return u, ok
}

// PatchStatus merge patches {"status": status} on the status subresource of
// namespace/name and returns the object the API server answered. API server
// errors are returned as client-go returns them (apierrors.IsNotFound,
// apierrors.IsConflict, ...).
func (c *ResourceCache) PatchStatus(ctx context.Context, namespace, name string, status any) (*unstructured.Unstructured, error) {
	patch, err := json.Marshal(map[string]any{"status": status})
	if err != nil {
		return nil, errors.Wrap(err, errors.Internalf("encoding status of %s %s/%s", c.gvr.Resource, namespace, name))
	}
	ri := c.client
	if namespace != "" {
		ri = c.client.(dynamic.NamespaceableResourceInterface).Namespace(namespace)
	}
	return ri.Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}, "status")
}

func (c *ResourceCache) signal() {
	select {
	case c.changes <- struct{}{}:
	default:
	}
}
