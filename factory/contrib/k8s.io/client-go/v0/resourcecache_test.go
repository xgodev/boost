package client

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

var widgets = schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}

func widget(ns, name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("example.com/v1")
	u.SetKind("Widget")
	u.SetNamespace(ns)
	u.SetName(name)
	return u
}

func newWidgetClient(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{widgets: "WidgetList"}, objs...)
}

func waitChange(t *testing.T, c *ResourceCache) {
	t.Helper()
	select {
	case <-c.Changes():
	case <-time.After(5 * time.Second):
		t.Fatal("no change signalled")
	}
}

func TestResourceCache(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := newWidgetClient(widget("a", "w1"))
	c := NewResourceCache(client, widgets, "")
	require.NoError(t, c.Start(ctx))
	defer c.Stop()

	t.Run("lists and gets what is in the cluster", func(t *testing.T) {
		items := c.List()
		require.Len(t, items, 1)
		assert.Equal(t, "w1", items[0].GetName())
		got, ok := c.Get("a", "w1")
		require.True(t, ok)
		assert.Equal(t, "a", got.GetNamespace())
		_, ok = c.Get("a", "absent")
		assert.False(t, ok)
	})

	t.Run("changes are signalled", func(t *testing.T) {
		waitChange(t, c) // the initial add
		_, err := client.Resource(widgets).Namespace("b").Create(ctx, widget("b", "w2"), metav1.CreateOptions{})
		require.NoError(t, err)
		waitChange(t, c)
		require.Eventually(t, func() bool { return len(c.List()) == 2 }, 5*time.Second, 10*time.Millisecond)
	})

	t.Run("status is merge patched on the status subresource", func(t *testing.T) {
		got, err := c.PatchStatus(ctx, "a", "w1", map[string]any{"ready": true})
		require.NoError(t, err)
		ready, found, err := unstructured.NestedBool(got.Object, "status", "ready")
		require.NoError(t, err)
		assert.True(t, found)
		assert.True(t, ready)

		var patched bool
		for _, a := range client.Actions() {
			if a.GetVerb() == "patch" && a.GetSubresource() == "status" {
				patched = true
			}
		}
		assert.True(t, patched)
	})

	t.Run("status of a missing object is NotFound", func(t *testing.T) {
		_, err := c.PatchStatus(ctx, "a", "absent", map[string]any{"ready": true})
		require.Error(t, err)
		assert.True(t, apierrors.IsNotFound(err))
	})
}

func TestResourceCacheOneNamespace(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c := NewResourceCache(newWidgetClient(widget("a", "w1"), widget("b", "w2")), widgets, "b")
	require.NoError(t, c.Start(ctx))
	defer c.Stop()
	items := c.List()
	require.Len(t, items, 1)
	assert.Equal(t, "w2", items[0].GetName())
}

func TestResourceCacheStartFailsWhenNotSynced(t *testing.T) {
	// the API server refuses every list, so the cache never syncs
	client := newWidgetClient()
	client.PrependReactor("list", "widgets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(widgets.GroupResource(), "", nil)
	})
	c := NewResourceCache(client, widgets, "")
	defer c.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	err := c.Start(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "widgets")
}

func TestResourceCacheChangesCoalesce(t *testing.T) {
	c := NewResourceCache(newWidgetClient(), widgets, "")
	defer c.Stop()
	c.signal()
	c.signal()
	<-c.Changes()
	select {
	case <-c.Changes():
		t.Fatal("two changes before a read must coalesce into one")
	default:
	}
}
