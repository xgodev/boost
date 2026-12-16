# Google Cloud Monitoring Factory (v1)

## Overview

Builds a [`cloud.google.com/go/monitoring/apiv3/v2`](https://pkg.go.dev/cloud.google.com/go/monitoring/apiv3/v2)
`*monitoring.MetricClient` from Boost config, to read metrics such as the
backlog of a Pub/Sub subscription (`num_undelivered_messages`), the age of its
oldest unacked message, and its ack and send counts.

## Features

- **Client from config**: `NewClient` reads `boost.factory.gcp.monitoring.*`
- **Custom config path or options**: `NewClientWithConfigPath`, `NewClientWithOptions`
- **Named clients**: `ConfigAdd(path)` registers the keys under any path (`boost.factory.gcp.monitoring.clients.<name>`)
- **gRPC plugins**: any `clientgrpc.Plugin` adds dial options
- **Emulator / fake**: `apiOptions.useEmulator` and `apiOptions.emulatorHost` point the client at a local gRPC server, without credentials
- **fx module**: `fx/modules/factory/contrib/cloud.google.com/monitoring/v1` provides `*monitoring.MetricClient` and closes it on app stop
- **`@Inject`**: `inject` builds a named `*monitoring.MetricClient` for a parameter (see below)

## Usage

```go
package main

import (
    "context"
    "time"

    "cloud.google.com/go/monitoring/apiv3/v2/monitoringpb"
    "github.com/xgodev/boost"
    "github.com/xgodev/boost/factory/contrib/cloud.google.com/monitoring/v1"
    "github.com/xgodev/boost/wrapper/log"
    "google.golang.org/protobuf/types/known/timestamppb"
)

func main() {
    boost.Start()
    ctx := context.Background()

    client, err := monitoring.NewClient(ctx)
    if err != nil {
        log.Fatalf("failed to create Cloud Monitoring client: %v", err)
    }
    defer client.Close()

    now := time.Now()
    it := client.ListTimeSeries(ctx, &monitoringpb.ListTimeSeriesRequest{
        Name:   "projects/my-project",
        Filter: `metric.type = "pubsub.googleapis.com/subscription/num_undelivered_messages" AND resource.labels.subscription_id = "orders"`,
        Interval: &monitoringpb.TimeInterval{
            StartTime: timestamppb.New(now.Add(-5 * time.Minute)),
            EndTime:   timestamppb.New(now),
        },
    })
    series, err := it.Next()
    if err != nil {
        log.Fatalf("failed to read the backlog: %v", err)
    }
    log.Infof("backlog: %d", series.GetPoints()[0].GetValue().GetInt64Value())
}
```

The project read is the one each request names (`projects/<id>`).
`apiOptions.projectId` is set as the quota project of the client
(`option.WithQuotaProject`); the SDK sends it in `X-goog-user-project` only
when the client authenticates, so not with `useEmulator`.

### Named Clients

```go
monitoring.ConfigAdd("boost.factory.gcp.monitoring.clients.queues")

client, err := monitoring.NewClientWithConfigPath(ctx, "boost.factory.gcp.monitoring.clients.queues")
```

```yaml
boost:
  factory:
    gcp:
      monitoring:
        clients:
          queues:
            apiOptions:
              projectId: my-project
              credentials:
                file: /secrets/monitoring.json
```

### @Inject

A datastore takes the client by name; `inject` generates its module, reading
`boost.factory.gcp.monitoring.clients.queues` (env
`BOOST_FACTORY_GCP_MONITORING_CLIENTS_QUEUES_*`) and closing the client on stop:

```go
// @Provide(index=0)
// @Inject(index=0, name=queues, plugins=[log])
func NewMetrics(client *monitoring.MetricClient) *Metrics
```

Plugins: `log`, `datadog`, `prometheus` (gRPC client plugins). See
[`inject/examples/clients/queues`](../../../../../inject/examples/clients/queues).

### fx Module

```go
import (
    monitoringfx "github.com/xgodev/boost/fx/modules/factory/contrib/cloud.google.com/monitoring/v1"
    "go.uber.org/fx"
)

fx.New(
    monitoringfx.Module(),
    fx.Invoke(func(c *gmonitoring.MetricClient) { /* ... */ }),
)
```

Plugins in the graph as `[]clientgrpc.Plugin` are passed to the client. The
client is closed on app stop.

## Configuration Parameters

All keys live under `boost.factory.gcp.monitoring` (env `BOOST_FACTORY_GCP_MONITORING_*`),
or `boost.factory.gcp.monitoring.clients.<name>` for a named client.

| Key | Description | Default |
|---|---|---|
| `apiOptions.projectId` | quota project of the requests | empty |
| `apiOptions.credentials.file` | service account key file | empty: Application Default Credentials |
| `apiOptions.credentials.json` | service account key JSON | empty |
| `apiOptions.endpoint` | override the API endpoint | empty |
| `apiOptions.useEmulator` | dial `emulatorHost` without TLS or credentials | `false` |
| `apiOptions.emulatorHost` | host of the emulator or fake server | empty |
| `apiOptions.userAgent`, `apiOptions.scopes` | see [`api/v0`](../../api/v0) | |
| `grpcOptions.*` | TLS ([`grpc/v1`](../../grpc/v1)) | the client's own |

## References

- [Cloud Monitoring API](https://cloud.google.com/monitoring/api/v3)
- [Pub/Sub metrics](https://cloud.google.com/monitoring/api/metrics_gcp_p_z#gcp-pubsub)
- [Go client](https://pkg.go.dev/cloud.google.com/go/monitoring/apiv3/v2)
- [Boost Framework](https://github.com/xgodev/boost)
