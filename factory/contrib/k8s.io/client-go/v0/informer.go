package client

import (
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/tools/cache"
)

// NewDynamicInformer returns a shared informer that keeps every object of
// gvr in a local cache as *unstructured.Unstructured, indexed by namespace
// (cache.NamespaceIndex). An empty namespace watches all namespaces; resync
// 0 never resyncs. The caller runs it (RunWithContext) and waits for
// HasSynced before reading the store.
func NewDynamicInformer(client dynamic.Interface, gvr schema.GroupVersionResource, namespace string, resync time.Duration) cache.SharedIndexInformer {
	return dynamicinformer.NewFilteredDynamicInformer(client, gvr, namespace, resync,
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc}, nil).Informer()
}
