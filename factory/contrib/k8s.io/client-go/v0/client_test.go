package client

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
)

const kubeConfig = `apiVersion: v1
kind: Config
clusters:
- name: one
  cluster:
    server: https://one.example:6443
- name: two
  cluster:
    server: https://two.example:6443
contexts:
- name: one
  context:
    cluster: one
    user: u
- name: two
  context:
    cluster: two
    user: u
current-context: one
users:
- name: u
  user:
    token: t
`

func writeKubeConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	require.NoError(t, os.WriteFile(path, []byte(kubeConfig), 0o600))
	return path
}

func TestNewConfigWithOptions(t *testing.T) {
	ctx := context.Background()
	path := writeKubeConfig(t)

	t.Run("kubeconfig current context", func(t *testing.T) {
		cfg, err := NewConfigWithOptions(ctx, &Options{KubeConfigPath: path})
		require.NoError(t, err)
		assert.Equal(t, "https://one.example:6443", cfg.Host)
	})

	t.Run("kubeconfig chosen context", func(t *testing.T) {
		cfg, err := NewConfigWithOptions(ctx, &Options{KubeConfigPath: path, KubeConfigContext: "two"})
		require.NoError(t, err)
		assert.Equal(t, "https://two.example:6443", cfg.Host)
	})

	t.Run("missing kubeconfig is an error", func(t *testing.T) {
		cfg, err := NewConfigWithOptions(ctx, &Options{KubeConfigPath: filepath.Join(t.TempDir(), "absent")})
		require.Error(t, err)
		assert.Nil(t, cfg)
	})

	t.Run("in cluster outside a pod is an error", func(t *testing.T) {
		t.Setenv("KUBERNETES_SERVICE_HOST", "")
		cfg, err := NewConfigWithOptions(ctx, &Options{Type: TypeInCluster})
		require.ErrorIs(t, err, rest.ErrNotInCluster)
		assert.Nil(t, cfg)
	})
}

func TestNewClientsFromOptions(t *testing.T) {
	ctx := context.Background()
	o := &Options{KubeConfigPath: writeKubeConfig(t)}

	dyn, err := NewDynamicClientWithOptions(ctx, o)
	require.NoError(t, err)
	assert.NotNil(t, dyn)

	cfg, err := NewConfigWithOptions(ctx, o)
	require.NoError(t, err)
	cs, err := NewClientsetForConfig(cfg)
	require.NoError(t, err)
	assert.Equal(t, "https://one.example:6443", cs.CoreV1().RESTClient().Get().URL().Scheme+"://"+cs.CoreV1().RESTClient().Get().URL().Host)

	_, err = NewDynamicClientWithOptions(ctx, &Options{KubeConfigPath: filepath.Join(t.TempDir(), "absent")})
	require.Error(t, err)
}

func TestNewClientsetWithOptionsKeepsNilOnError(t *testing.T) {
	assert.Nil(t, NewClientsetWithOptions(context.Background(), &Options{KubeConfigPath: filepath.Join(t.TempDir(), "absent")}))
}

func TestNewDynamicInformer(t *testing.T) {
	gvr := schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}
	obj := func(ns, name string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		u.SetAPIVersion("example.com/v1")
		u.SetKind("Widget")
		u.SetNamespace(ns)
		u.SetName(name)
		return u
	}
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{gvr: "WidgetList"},
		obj("a", "w1"), obj("b", "w2"))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t.Run("all namespaces", func(t *testing.T) {
		inf := NewDynamicInformer(client, gvr, "", 0)
		go inf.RunWithContext(ctx)
		require.True(t, cache.WaitForCacheSync(ctx.Done(), inf.HasSynced))
		assert.ElementsMatch(t, []string{"a/w1", "b/w2"}, inf.GetStore().ListKeys())
		keys, err := inf.GetIndexer().IndexKeys(cache.NamespaceIndex, "b")
		require.NoError(t, err)
		assert.Equal(t, []string{"b/w2"}, keys)
	})

	t.Run("one namespace", func(t *testing.T) {
		inf := NewDynamicInformer(client, gvr, "a", 0)
		go inf.RunWithContext(ctx)
		require.True(t, cache.WaitForCacheSync(ctx.Done(), inf.HasSynced))
		assert.Equal(t, []string{"a/w1"}, inf.GetStore().ListKeys())
	})
}
