# grpc/v1 — GCP gRPC dial options

The keys every GCP factory (Pub/Sub v1 and v2, BigQuery, Firestore, Cloud
Monitoring) reads under `<root>.grpcOptions`, and `ApplyDialOptions`, which
turns them, plus the dial and call options of the gRPC plugins passed to the
factory, into the `grpc.DialOption` the client is built with. A plugin's call
options (the compressor's gzip, for example) go to every call through
`grpc.WithDefaultCallOptions`; before
[#331](https://github.com/xgodev/boost/issues/331) they were dropped.

## Configuration

`<root>` is the factory's root, for example `boost.factory.gcp.pubsub` or
`boost.factory.gcp.monitoring.clients.<name>`.

| Key | Effect on the client | Default |
|---|---|---|
| `grpcOptions.tls.enabled` | dial with TLS credentials of its own, over the client's | `false` |
| `grpcOptions.tls.insecureSkipVerify` | with `tls.enabled`, accept a server certificate no known CA signed | `false` |

There are no `tls.certFile`, `tls.keyFile`, `tls.caFile`,
`initialWindowSize`, `initialConnWindowSize`, `hostOverwrite`,
`connectParams.*` or `keepalive.*` keys: they were registered and never
applied, and were removed in [#331](https://github.com/xgodev/boost/issues/331).

The API keys (project, credentials, endpoint, emulator) live under
`<root>.apiOptions` ([`api/v0`](../../api/v0)).
