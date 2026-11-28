# k8s

Factory for [client-go](https://github.com/kubernetes/client-go): the
cluster's `*rest.Config`, the typed `*kubernetes.Clientset`, the
`dynamic.Interface` (any resource, custom resources included, as
unstructured objects) and a shared informer per resource. Plus
[`leaderelection`](leaderelection), which runs work only on the replica
holding a Lease.

```go
import client "github.com/xgodev/boost/factory/contrib/k8s.io/client-go/v0"
```

## Usage

```go
cfg, err := client.NewConfig(ctx)              // *rest.Config
cs, err := client.NewClientsetForConfig(cfg)   // *kubernetes.Clientset
dyn, err := client.NewDynamicClientForConfig(cfg) // dynamic.Interface

gvr := schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}
inf := client.NewDynamicInformer(dyn, gvr, "", 0) // all namespaces, no resync
go inf.RunWithContext(ctx)
cache.WaitForCacheSync(ctx.Done(), inf.HasSynced)
items := inf.GetStore().List() // []any of *unstructured.Unstructured

// write the status subresource
_, err = dyn.Resource(gvr).Namespace(ns).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}, "status")
```

| Function | Returns |
|---|---|
| `NewConfig(ctx)`, `NewConfigWithConfigPath(ctx, path)`, `NewConfigWithOptions(ctx, o)` | `*rest.Config, error` |
| `NewDynamicClient(ctx)`, `NewDynamicClientWithConfigPath`, `NewDynamicClientWithOptions` | `dynamic.Interface, error` |
| `NewClientsetForConfig(cfg)`, `NewDynamicClientForConfig(cfg)` | the client for an existing `*rest.Config`, `error` |
| `NewDynamicInformer(dyn, gvr, namespace, resync)` | `cache.SharedIndexInformer` of `*unstructured.Unstructured`, indexed by namespace (`cache.NamespaceIndex`); `""` = all namespaces |
| `NewResourceCache(dyn, gvr, namespace)` | `*ResourceCache` (below) |
| `NewClientset`, `NewClientsetWithConfigPath`, `NewClientsetWithOptions` | **deprecated**: a build error ends as a log line and a `nil` client |

## ResourceCache

A list+watch cache of one resource (a CRD, typically) that signals changes
and writes the status subresource: what a controller or a reader of custom
resources needs, without hand-made list/watch code.

```go
// fx: syncs on app start (fails the start when it does not sync within the
// start timeout) and stops with the app
c := clientfx.NewResourceCache(lc, dyn, gvr, "")

// without fx
c := client.NewResourceCache(dyn, gvr, "")
err := c.Start(ctx) // blocks until synced; error when ctx ends first
defer c.Stop()

for range c.Changes() { // coalesced: one value for any number of changes
    for _, u := range c.List() { ... } // []*unstructured.Unstructured
}
u, ok := c.Get(ns, name)
updated, err := c.PatchStatus(ctx, ns, name, map[string]any{"conditions": conds})
```

| Method | What it does |
|---|---|
| `Start(ctx)` / `Stop()` | runs the watch and waits for the sync / ends the watch |
| `List()`, `Get(ns, name)` | read the cache |
| `Changes()` | receives after adds, updates and deletes; changes before the read coalesce into one value, so the reader re-reads `List` |
| `PatchStatus(ctx, ns, name, status)` | merge patch `{"status": status}` on the `/status` subresource; API errors as client-go returns them (`apierrors.IsNotFound`, ...) |
| `Informer()` | the underlying `cache.SharedIndexInformer` |

**Watch-list stays on.** client-go (0.37) opens a watch-list stream
(`sendInitialEvents`) by default and falls back to plain LIST then WATCH
when the API server does not support it (`tools/cache/reflector.go`,
`ListAndWatchWithContext`). The dynamic client speaks both, so no opt-out
is needed: the opt-out (`IsWatchListSemanticsUnSupported`) is only for a
hand-made watch that does not answer the initial-events bookmark.

## Configuration

Root `boost.factory.k8s` (env `BOOST_FACTORY_K8S_*`).

| Key | Default | Description |
|---|---|---|
| `.type` | `KUBECONFIG` | `KUBECONFIG` reads the kubeconfig file; `INCLUSTER` the pod's service account |
| `.kubeConfigPath` | `~/.kube/config` | kubeconfig file (env `..._KUBE__CONFIG__PATH`) |
| `.kubeConfigContext` | `""` | kubeconfig context; empty uses the current one (env `..._KUBE__CONFIG__CONTEXT`) |

## fx

`fx/modules/factory/contrib/k8s.io/client-go/v0` provides `*rest.Config`,
`*kubernetes.Clientset` and `dynamic.Interface`, built from the same config,
and `NewResourceCache(lc, dyn, gvr, namespace)`, which ties a
`ResourceCache` to the app lifecycle.

**Behavior change (1.9.1):** the module used to provide a `nil` clientset
and log the error when the cluster could not be read; now the error fails
the app start.
