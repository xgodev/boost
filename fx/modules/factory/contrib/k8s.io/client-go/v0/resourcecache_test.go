package client

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	k "github.com/xgodev/boost/factory/contrib/k8s.io/client-go/v0"
	"go.uber.org/fx"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

var widgets = schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}

func newWidgetClient() *dynamicfake.FakeDynamicClient {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("example.com/v1")
	u.SetKind("Widget")
	u.SetNamespace("a")
	u.SetName("w1")
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{widgets: "WidgetList"}, u)
}

func widgetApp(client dynamic.Interface, c **k.ResourceCache) *fx.App {
	return fx.New(
		fx.Supply(fx.Annotate(client, fx.As(new(dynamic.Interface)))),
		fx.Provide(func(lc fx.Lifecycle, dyn dynamic.Interface) *k.ResourceCache {
			return NewResourceCache(lc, dyn, widgets, "")
		}),
		fx.Populate(c),
		fx.NopLogger,
		fx.StartTimeout(time.Second),
	)
}

func TestNewResourceCacheSyncsOnStart(t *testing.T) {
	var c *k.ResourceCache
	app := widgetApp(newWidgetClient(), &c)
	require.NoError(t, app.Start(context.Background()))
	require.Len(t, c.List(), 1, "the cache is synced when the app has started")
	require.NoError(t, app.Stop(context.Background()))
}

func TestNewResourceCacheStartFailsWhenNotSynced(t *testing.T) {
	client := newWidgetClient()
	client.PrependReactor("list", "widgets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(widgets.GroupResource(), "", nil)
	})
	var c *k.ResourceCache
	app := widgetApp(client, &c)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	err := app.Start(ctx)
	require.Error(t, err, "the app does not start with a cache that never syncs")
	assert.Empty(t, c.List())
	_ = app.Stop(context.Background()) // intentional: only stops the watch of the failed start
}
