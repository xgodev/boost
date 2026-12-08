# api/v0 — GCP API options

The keys every GCP factory (Pub/Sub v1 and v2, BigQuery, Firestore, Cloud
Monitoring) reads under `<root>.apiOptions`, and `ApplyAPIOptions`, which
turns them into the `option.ClientOption` the client is built with.

## Configuration

`<root>` is the factory's root, for example `boost.factory.gcp.pubsub` or
`boost.factory.gcp.monitoring.clients.<name>`.

| Key | Effect on the client | Default |
|---|---|---|
| `apiOptions.projectId` | project the factory passes to the client (Cloud Monitoring: quota project) | empty |
| `apiOptions.credentials.json` | service account key JSON the calls authenticate with; wins over `credentials.file` | empty |
| `apiOptions.credentials.file` | path to the service account key JSON | empty: Application Default Credentials |
| `apiOptions.endpoint` | address the client calls; wins over `emulatorHost` | empty: the API's own |
| `apiOptions.useEmulator` | dial `emulatorHost` without TLS and without credentials (`credentials.*` ignored) | `false` |
| `apiOptions.emulatorHost` | emulator address; empty reads env `EMULATOR_HOST` | empty |
| `apiOptions.userAgent` | goes in the `user-agent` of every call | empty |
| `apiOptions.scopes` | comma-separated OAuth scopes the token is asked for | empty: the client's default scopes |
| `apiOptions.proxy` | HTTP(S) proxy URL, passed as `option.WithHTTPClient`: the gRPC clients refuse to build with it and BigQuery loses its credentials ([#333](https://github.com/xgodev/boost/issues/333)) | empty |

There is no `timeout` or `retry.*` key: they were registered and never
applied, and were removed in [#331](https://github.com/xgodev/boost/issues/331).
Bound a call with the deadline of its `ctx`; the SDK clients keep their own
per-method retries.

The gRPC dial keys live next to these, under `<root>.grpcOptions`
([`grpc/v1`](../../grpc/v1)).
