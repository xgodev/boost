# leaderelection

Runs work only on the replica that holds a
[`coordination.k8s.io` Lease](https://kubernetes.io/docs/concepts/architecture/leases/),
on client-go's `tools/leaderelection`. The other replicas wait and take over
when the leader stops renewing.

```go
import "github.com/xgodev/boost/factory/contrib/k8s.io/client-go/v0/leaderelection"
```

## Usage

```go
e, err := leaderelection.NewElector(ctx, clientset) // kubernetes.Interface
err = e.Lead(ctx, func(ctx context.Context) error {
    // runs only while leading; ctx ends when the leadership ends
    return reconcile(ctx)
})
```

`Lead` blocks until this replica holds the Lease, then runs the work and
releases the Lease when it returns. It returns:

| When | Result |
|---|---|
| the work returns an error | that error |
| the work returns `nil` while leading | `nil` |
| `ctx` ends (before or while leading) | `nil`; work that has not started never starts |
| the leadership is lost while `ctx` is alive | an `Internal` error (`leadership of lease ns/name lost`) |

`NewElector*` fails with a `NotValid` error when the Lease name or
namespace is not a valid Kubernetes name. The replica's identity is its hostname (the pod name). The service account
needs `get`, `create` and `update` on `leases` in the Lease namespace.

## Configuration

Root `boost.factory.k8s.leaderelection` (env `BOOST_FACTORY_K8S_LEADERELECTION_*`).
`NewElectorWithConfigPath(ctx, client, path)` reads a second election from
another root.

| Key | Default | Description |
|---|---|---|
| `.namespace` | `""` | namespace of the Lease; empty reads the pod's namespace from the service account (outside a pod it is an error) |
| `.name` | `""` | name of the Lease, a DNS-1123 subdomain (lowercase, digits, `-`, `.`); empty uses `boost.applicationName`, whose default `boost_application` is not valid, so set one of the two |
| `.leaseDuration` | `15s` | how long non-leaders wait before taking a Lease that was not renewed; the Lease stores whole seconds (env `..._LEASE__DURATION`) |
| `.renewDeadline` | `10s` | how long the leader keeps retrying the renewal before giving up (env `..._RENEW__DEADLINE`) |
| `.retryPeriod` | `2s` | interval between attempts to take or renew the Lease (env `..._RETRY__PERIOD`) |

## fx

`fx/modules/factory/contrib/k8s.io/client-go/v0/leaderelection` provides
`*leaderelection.Elector` on the `*kubernetes.Clientset` of the k8s module.
