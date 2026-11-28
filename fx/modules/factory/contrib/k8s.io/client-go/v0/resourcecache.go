package client

import (
	"context"

	k "github.com/xgodev/boost/factory/contrib/k8s.io/client-go/v0"
	"go.uber.org/fx"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

// NewResourceCache builds the k.ResourceCache of gvr in namespace ("" = all
// namespaces) tied to the app lifecycle: it syncs on start, failing the start
// when it does not sync within the start timeout, and stops with the app.
// Call it from the constructor that owns the cache.
func NewResourceCache(lc fx.Lifecycle, client dynamic.Interface, gvr schema.GroupVersionResource, namespace string) *k.ResourceCache {
	c := k.NewResourceCache(client, gvr, namespace)
	lc.Append(fx.Hook{
		OnStart: c.Start,
		OnStop: func(context.Context) error {
			c.Stop()
			return nil
		},
	})
	return c
}
