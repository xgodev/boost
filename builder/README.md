# builder

`builder` generates the doors of an application on top of
[`inject`](../inject): a handler declares with an annotation which door serves
it (a REST route on echo, a WebSocket route, a gRPC service, an MCP tool, the event
function or a job that runs once), and the
generator writes one fx module per door, a `Modules()` per app and the `main`
of every app. `@Middleware` on a constructor wraps every method of the
interface it provides in `extra/middleware` plugins. One command runs inject
and builder in one pass; the application writes only handlers, plain services
and annotations:

```bash
go generate ./...
go run ./cmd/api
```

## Annotations

### `@REST`: a route on echo

```go
package createorder

// New provides the handler.
// @Provide(index=0)
func New(svc *order.Service) *Handler { return &Handler{svc: svc} }

// Create creates an order.
// @REST(method=POST, path=/orders)
func (h *Handler) Create(c echo.Context) error { ... }
```

```go
package probe

// Live answers the liveness probe.
// @REST(method=GET, path=/live, server=admin)
// @REST(method=HEAD, path=/live, server=admin)
func Live(c echo.Context) error { ... }
```

| Key | Required | Meaning |
|---|---|---|
| `method` | yes | `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD` or `OPTIONS` |
| `path` | yes | echo path (`/orders/:id`) |
| `server` | no | server name, default `rest`; each server is its own echo instance |
| `app` | no | application (binary) that hosts the route, default `api` |
| `id` | no | `operationId` in the [OpenAPI spec](#openapi), default the method name |
| `tags` | no | OpenAPI tags, one (`tags=orders`) or a list (`tags=[orders, read]`), default the handler's package |

- The handler is `func(echo.Context) error`, a function or a method.
- On a method, the receiver (`*T` or `T`) must be provided by a default
  `@Provide`: the door gets it from the graph.
- `@REST` is repeatable: each line is one route of the same handler.
- `@Request`, `@Response` and `@Param` document the route in the
  [OpenAPI spec](#openapi).

### `@WebSocket`: a WebSocket route on echo

```go
package chat

import "github.com/coder/websocket"

// Serve talks to the browser of the logged in user.
// @WebSocket(path=/chat)
func (h *Handler) Serve(ctx context.Context, conn *websocket.Conn) error {
	id, _ := identity.FromContext(ctx) // who logged in
	...
}
```

| Key | Required | Meaning |
|---|---|---|
| `path` | yes | echo path of the handshake (`/chat`) |
| `server` | no | REST server name, default `rest` |
| `app` | no | application (binary) that hosts the route, default `api` |

- The handler is `func(context.Context, *websocket.Conn) error`
  ([`coder/websocket`](https://github.com/coder/websocket)), a function or a
  method with a provided receiver, as in `@REST`.
- The door serves it with
  [`websocket.Handle`](../factory/contrib/labstack/echo/v4/websocket): the
  route sits behind the server's [login chain](../factory/contrib/labstack/echo/v4/plugins/extra/auth),
  so `ctx` carries the identity of the session, key or token that opened it.
  A refused handshake is upgraded and closed with code `4401`, which a
  browser can read (a 401 never reaches its script); a handler error closes
  with `1011`.
- The handshake is a `GET`: a `@REST(method=GET)` on the same path and
  server fails.
- A WebSocket route is not in the OpenAPI spec.

### `@GRPC`: a service on the gRPC server

```go
package healthcheck

import healthpb "google.golang.org/grpc/health/grpc_health_v1"

// NewServer provides the health service.
// @Provide(index=0)
// @GRPC(register=healthpb.RegisterHealthServer)
func NewServer() *health.Server { ... }
```

| Key | Required | Meaning |
|---|---|---|
| `register` | yes | the `RegisterXServer` function, written as the file writes it (`pkg.RegisterXServer` with `pkg` imported by the file, or a function of the same package) |
| `server` | no | server name, default `grpc` |
| `app` | no | application, default `api` |

`@GRPC` goes on a constructor with exactly one `@Provide(index=N)` without
`name` or `group`; the door calls `register(srv.ServiceRegistrar(), value)`.

### `@MCP`: a tool on the MCP server

```go
package stocktool

// New provides the handler.
// @Provide(index=0)
func New(stock stock.Service) *Handler { return &Handler{stock: stock} }

// CheckStock tells whether an item can be ordered.
// @MCP
func (h *Handler) CheckStock(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, Output, error) { ... }
```

| Key | Required | Meaning |
|---|---|---|
| `name` | no | tool name (letters, digits, `_`, `-`, `.`, up to 128), default the handler name in snake case (`check_stock`) |
| `server` | no | server name, default `mcp` |
| `app` | no | application, default `api` |

- The handler is a go-sdk
  [`mcp.ToolHandlerFor[In, Out]`](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk/mcp#ToolHandlerFor):
  `func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)`.
  The door calls `mcp.AddTool`, which infers the input and output schemas
  from `In` and `Out` and fills the result from `Out`, so the handler may
  return a nil `*mcp.CallToolResult`. A method needs a provided receiver, as
  in `@REST`.
- The tool description is the doc comment of the handler, without its
  leading name: `Tells whether an item can be ordered.`
- The handler lives in the app layer and calls the service; the service
  never imports `mcp`.

### `@Function`: the event handler

```go
package ordercreated

// Handle records the order of the event.
// @Function(adapter=[cloudevents, nats], app=worker, middlewares=[recovery, logger])
func (h *Handler) Handle(ctx context.Context, in cloudevents.Event) (*cloudevents.Event, error) { ... }
```

| Key | Required | Meaning |
|---|---|---|
| `adapter` | yes | `azure` (Azure Functions custom handler), `cloudevents`, `cenats` (cloudevents over NATS), `kafka`, `kafkago` (kafka on segmentio/kafka-go), `lambda` (AWS Lambda), `nats` or `pubsub`; or a list `[a, b]` of them, chosen by config |
| `app` | no | application, default `api` |
| `middlewares` | no | `[a, b]`, the outermost first: `ignore_errors`, `logger`, `opentelemetry`, `prometheus`, `publisher`, `recovery` |

- The handler is a [`function.Handler[T]`](../bootstrap/function):
  `func(context.Context, cloudevents.Event) (T, error)`; `T` is its first
  result. A method needs a provided receiver, as in `@REST`.
- An app runs at most one `@Function`. The door includes
  `functionfx.Module[T]` and the adapter module under
  `fx/modules/bootstrap/function/adapter/contrib` (`pubsub` includes v1 and v2;
  `boost.bootstrap.function.adapter.pubsub.version`, `v2` by default, turns
  on one).
- The `nats`, `cenats` and `pubsub` (v2) adapters read with the app's
  default client: the `*nats.Conn` or `*pubsub.Client` of the app's unnamed
  `@Provide`, or else the one inject generates (`DefaultConnModule()`,
  `DefaultClientModule()` under `gen/client/...`), the same one the publisher
  and an `@Inject` without `name` get. The door wires the adapter's
  `ModuleWithoutClient`, so a function that reads from a broker and
  publishes to it boots with one client.
- `client=orders` reads with the named client `orders` instead: the app's
  `@Provide(name=orders)` of that type, or else the one inject generates
  (`OrdersConnModule()`, keys `boost.factory.nats.clients.orders.*`), the
  same one `@Inject(name=orders)` and the publisher `orders` get. The door
  wires the adapter's `ModuleWithNamedClient("orders")`. The name follows
  the client names (`[a-z][a-zA-Z0-9]*`), and the adapters must include one
  that reads with a client (`nats`, `cenats`, `pubsub`), else `NotValid`.
  The pubsub v1 adapter keeps its own client.
- With a list, `adapter=[pubsub, nats]`, config chooses the adapter:
  `<app>.function.adapter` (env `<APP>_FUNCTION_ADAPTER`; see
  [App names](#app-names) for a kebab-case app), default the first
  name. The door includes only the chosen adapter module, so the others and
  their clients are never built; an unknown name fails the boot with
  `NotValid` naming the key, the value and the valid names. The adapters'
  own keys (`.enabled`, the pubsub `version`) stay as they are. The app runs
  the chosen adapter with no CLI argument and no
  `boost.bootstrap.function.default`.
- The pubsub adapter on v1 (`boost.bootstrap.function.adapter.pubsub.version=v1`)
  reads with its own v1 `*pubsub.Client`, built from the
  `boost.factory.gcp.pubsub` keys; the app's default client is v2.
- Each middleware is the fx module under
  `fx/modules/bootstrap/function/middleware` of the
  [`bootstrap/function/middleware`](../bootstrap/function/middleware) of that
  name; the door hands them to `functionfx.Module` under
  `functionfx.MiddlewaresName`. One turned off in config
  (`boost.bootstrap.function.middleware.<name>.enabled`) is skipped.
  `publisher` needs the app's unnamed `publisher.Driver`: the door builds the
  `@Provide` constructor that returns it, and generation fails with NotFound
  when there is none (fx would skip the middleware silently).

### `@Job`: an app that runs once and exits

```go
package stockaudit

// Run checks the stock of the configured items.
// @Job(app=stock-audit)
func (a *Auditor) Run(ctx context.Context) error { ... }
```

| Key | Required | Meaning |
|---|---|---|
| `app` | yes | application; a job is a binary of its own |

- The handler is a [`job.Handler`](../bootstrap/job):
  `func(context.Context) error`, a function or a method. A method needs a
  provided receiver, as in `@REST`; `@Middleware` on the services it
  receives applies as in any door.
- The app is the shape of a Kubernetes CronJob: `boost.Start()`, the graph,
  the handler once, then the app stops. The door includes
  [`jobfx.Module()`](../fx/modules/bootstrap/job), which runs the handler on
  start.
- Nil exits 0. An error is logged at ERROR (`job failed: <error>`) and exits 1.
- SIGTERM cancels the handler's context and the app waits for it to return,
  up to the fx stop timeout (15s by default). Its error (`ctx.Err()` when it
  gave up) fails the stop and the app exits 1; nil exits 0; a handler still
  running at the timeout exits 1.
- An app runs one `@Job` and nothing else: a server door or a `@Function` in
  the same app fails the generation.

### `@Middleware`: plugins around every method of a service

```go
package stock

// New provides the stock service.
// @Provide(index=0)
// @Middleware(log, prometheus)
func New() Service { return &memory{} }
```

- Plugin names, at least one, no duplicates, the first is the outermost:

| Name | Plugin |
|---|---|
| `log` | [`plugins/local/wrapper/log`](../factory/local/extra/middleware/plugins/local/wrapper/log) |
| `hystrix` | [`plugins/contrib/afex/hystrix-go/v0`](../factory/local/extra/middleware/plugins/contrib/afex/hystrix-go/v0) |
| `datadog` | [`plugins/contrib/datadog/dd-trace-go/v1`](../factory/local/extra/middleware/plugins/contrib/datadog/dd-trace-go/v1) |
| `prometheus` | [`plugins/contrib/prometheus/client_golang/v1`](../factory/local/extra/middleware/plugins/contrib/prometheus/client_golang/v1) |

- It goes on a function with one `@Provide` (with or without `name`, not
  `group`) whose provided result is an exported, non-generic interface. Every
  method (embedded ones included) takes `context.Context` first and returns
  `error`, `(R, error)` or `R`, and uses only exported types.
- builder generates a decorator of the interface and applies it with a root
  `fx.Decorate`, so every consumer in the app receives it, whatever module it
  lives in. Each method runs `next` in the wrapper that fits its results
  (`ErrorWrapper`, `AnyErrorWrapper[R]`, `AnyWrapper[R]`); the service's
  methods stay plain.
- The wrapper of a method is named `<package>.<interface>.<method>`,
  lowercased (`stock.service.available`): it is the hystrix command, the span
  and metric name and the config path of each plugin. Config only turns one
  off: `boost.factory.local.extra.middleware.plugins.<plugin>.<name>.enabled`
  (default `true`).
- An app whose doors never build the constructor gets neither the decorator
  nor its plugins.
- On an implementation of a set (see
  [`inject` -- Default implementation](../inject#default-implementation)),
  the decorator applies only when config chooses that implementation, so
  every implementation may carry its own `@Middleware` of the same
  interface.

### `@Server`: the plugins of a server

```go
// Package rest holds what the REST server of the app is built with.
// @Server(type=rest, plugins=[recover, requestId, logger, errorHandler, health, prometheus])
package rest
```

- It goes in a package doc, above the `package` clause (a `doc.go`):
  everything of a server lives in its own package,
  `internal/pkg/server/<transport>/`. On a declaration it fails.
- `type` (required) is the server type, one of `rest`, `grpc`, `mcp` and
  `cloudevents` (the http adapter of `@Function`). Each type has its own
  plugins; a new server type is a new row of this table, not a new
  annotation.
- `name` is the server (default: `rest`, `grpc` or `mcp`, the type's shipped
  server; any other is a named server, see [Servers](#servers)) and `app`
  its app (default `api`). `cloudevents` takes no `name`: its plugins go to
  the `@Function` of `app` when it runs with that adapter.
- `plugins` lists the plugins in order, none twice; `plugins=[]` builds the
  server without any. Without `plugins`, and for a server with no `@Server`
  at all, it gets the default set (the plugins marked below).
- `docs` (`rest` only, with `swagger` in `plugins`) names the REST server
  whose OpenAPI spec this server serves, so the doc gets a port of its own
  (see [OpenAPI](#openapi)).
- The door imports each plugin and provides the `[]Plugin` of the server
  (the unnamed one of the shipped module, or the one named after the
  server), so the app writes no plugin code. Config only turns one off:
  `<plugins root>.<name>.enabled` (default `true`), as
  `boost.factory.echo.plugins.prometheus.enabled`.

| `rest` | Plugin (`boost.factory.echo.plugins.<name>`) | Default |
|---|---|---|
| `recover` | [`native/recover`](../factory/contrib/labstack/echo/v4/plugins/native/recover) | yes |
| `requestId` | [`native/requestid`](../factory/contrib/labstack/echo/v4/plugins/native/requestid) | yes |
| `logger` | [`local/wrapper/log`](../factory/contrib/labstack/echo/v4/plugins/local/wrapper/log) | yes |
| `errorHandler` | [`extra/error_handler`](../factory/contrib/labstack/echo/v4/plugins/extra/error_handler) | yes |
| `health` | [`local/extra/health`](../factory/contrib/labstack/echo/v4/plugins/local/extra/health) | yes |
| `jwt` | [`contrib/golang-jwt/jwt/v5`](../factory/contrib/labstack/echo/v4/plugins/contrib/golang-jwt/jwt/v5) (off until `.enabled=true`) |  |
| `apikey` | [`extra/auth/apikey`](../factory/contrib/labstack/echo/v4/plugins/extra/auth/apikey) (off until `.enabled=true`) |  |
| `header` | [`extra/auth/header`](../factory/contrib/labstack/echo/v4/plugins/extra/auth/header) (off until `.enabled=true`) |  |
| `password` | [`extra/auth/password`](../factory/contrib/labstack/echo/v4/plugins/extra/auth/password) (off until `.enabled=true`) |  |
| `oidc` | [`extra/auth/oidc`](../factory/contrib/labstack/echo/v4/plugins/extra/auth/oidc) (off until `.enabled=true`) |  |
| `saml` | [`extra/auth/saml`](../factory/contrib/labstack/echo/v4/plugins/extra/auth/saml) (off until `.enabled=true`) |  |
| `prometheus` | [`contrib/prometheus/client_golang/v1`](../factory/contrib/labstack/echo/v4/plugins/contrib/prometheus/client_golang/v1) |  |
| `otel` | [`contrib/go.opentelemetry.io/contrib/v0`](../factory/contrib/labstack/echo/v4/plugins/contrib/go.opentelemetry.io/contrib/v0) |  |
| `datadog` | [`contrib/datadog/dd-trace-go/v1`](../factory/contrib/labstack/echo/v4/plugins/contrib/datadog/dd-trace-go/v1) |  |
| `pprof` | [`contrib/hiko1129/echo-pprof/v1`](../factory/contrib/labstack/echo/v4/plugins/contrib/hiko1129/echo-pprof/v1) |  |
| `swagger` | [`contrib/swaggo/echo-swagger/v1`](../factory/contrib/labstack/echo/v4/plugins/contrib/swaggo/echo-swagger/v1) |  |
| `cors` | [`native/cors`](../factory/contrib/labstack/echo/v4/plugins/native/cors) |  |
| `gzip` | [`native/gzip`](../factory/contrib/labstack/echo/v4/plugins/native/gzip) |  |
| `bodyLimit` | [`native/bodylimit`](../factory/contrib/labstack/echo/v4/plugins/native/bodylimit) |  |
| `bodydump` | [`native/bodydump`](../factory/contrib/labstack/echo/v4/plugins/native/bodydump) |  |
| `semaphore` | [`extra/semaphore`](../factory/contrib/labstack/echo/v4/plugins/extra/semaphore) |  |
| `status` | [`local/model/restresponse`](../factory/contrib/labstack/echo/v4/plugins/local/model/restresponse) |  |
| `multiServer` | [`local/extra/multi-server`](../factory/contrib/labstack/echo/v4/plugins/local/extra/multi-server) |  |
| `bytedanceSonic` | [`contrib/bytedance/sonic/v1`](../factory/contrib/labstack/echo/v4/plugins/contrib/bytedance/sonic/v1) |  |
| `goccyGoJson` | [`contrib/goccy/go-json/v0`](../factory/contrib/labstack/echo/v4/plugins/contrib/goccy/go-json/v0) |  |

| `grpc` | Plugin (`boost.factory.grpc.server.plugins.<name>`) | Default |
|---|---|---|
| `log` | [`local/wrapper/log`](../factory/contrib/google.golang.org/grpc/v1/server/plugins/local/wrapper/log) | yes |
| `prometheus` | [`contrib/prometheus/client_golang/v1`](../factory/contrib/google.golang.org/grpc/v1/server/plugins/contrib/prometheus/client_golang/v1) |  |
| `datadog` | [`contrib/datadog/dd-trace-go/v1`](../factory/contrib/google.golang.org/grpc/v1/server/plugins/contrib/datadog/dd-trace-go/v1) |  |
| `compressor` | [`native/compressor`](../factory/contrib/google.golang.org/grpc/v1/server/plugins/native/compressor) |  |

| `mcp` | Plugin (`boost.factory.mcp.server.plugins.<name>`) | Default |
|---|---|---|
| `log` | [`local/wrapper/log`](../factory/contrib/modelcontextprotocol/go-sdk/v1/server/plugins/local/wrapper/log) | yes |
| `otel` | [`contrib/go.opentelemetry.io/otel/v1`](../factory/contrib/modelcontextprotocol/go-sdk/v1/server/plugins/contrib/go.opentelemetry.io/otel/v1) |  |

| `cloudevents` | Plugin (`boost.bootstrap.function.adapter.cloudevents.http.plugins.<name>`) | Default |
|---|---|---|
| `otel` | [`contrib/go.opentelemetry.io/contrib/v0`](../bootstrap/function/adapter/contrib/cloudevents/sdk-go/v2/core/http/plugins/contrib/go.opentelemetry.io/contrib/v0) |  |

- A `@Provide` `[]Plugin` still builds a server (see [Servers](#servers)):
  that server gets no default set, and a `@Server` for it too fails.
- A door whose server lists `otel` (or whose `@Function` runs the
  `opentelemetry` middleware) also includes
  [`otelfx.Module()`](../fx/modules/factory/contrib/go.opentelemetry.io/otel/v1):
  it starts the OpenTelemetry providers on boot and shuts them down on stop,
  so the spans and metrics reach `boost.factory.otel.endpoint` instead of a
  noop provider. The module runs once per app, however many doors include it.

### App names

An app name is kebab case, as deploys are named: it matches
`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, is not `middleware` and, without its
hyphens, is not a Go keyword or `main`. It maps to:

| App | `cmd/` and `gen/builder/` directory, binary | Go package | Config path element | Env prefix |
|---|---|---|---|---|
| `api` | `api` | `api` | `api` | `API_` |
| `orders-updater` | `orders-updater` | `ordersupdater` | `ordersUpdater` | `ORDERS__UPDATER_` |

The config element is camelCase because the env loader reads a `__` as the
hyphen of a camelCase word: `ORDERS__UPDATER_FUNCTION_ADAPTER=nats` sets
`ordersUpdater.function.adapter`, `ORDERS__UPDATER_SERVER_ADMIN_PORT` sets
`ordersUpdater.server.admin.port`. The generated main imports the package
under the alias `app`.

A server name matches `^[a-z][a-z0-9]*$` (it becomes a file, a function and
a config path element) and is not `function`.

## Generating

```go
//go:generate go run github.com/xgodev/boost/builder/cmd/builder --boost.builder.output=gen
```

| Key | Env | Default | Description |
|---|---|---|---|
| `boost.builder.path` | `BOOST_BUILDER_PATH` | `.` | directory scanned for the builder and inject annotations |
| `boost.builder.output` | `BOOST_BUILDER_OUTPUT` | `gen` | output directory; must be inside the Go module |
| `boost.builder.cmd` | `BOOST_BUILDER_CMD` | `cmd` | directory that receives `<app>/main.go` for every app; must be inside the Go module |

```
cmd/<app>/main.go                    # boost.Start() and fxfact.NewApp(<app>.Modules()...).Run()
gen/
  module.go                          # inject root module
  internal/.../*_module.go           # inject modules, one per @Provide/@Invoke/@Config, at the package's path in the project
  client/<client type import path>/<name>_<type>.go # a factory client asked by @Inject (see inject)
  builder/<app>/modules.go           # func Modules() []fx.Option
  builder/<app>/<server>_module.go   # one REST, gRPC or MCP server and its routes/services/tools
  builder/<app>/function_module.go   # the @Function handler and its adapter
  builder/<app>/job_module.go        # the @Job handler, run once
  builder/<app>/openapi/doc.go       # the OpenAPI spec registered with swag, when @Server lists swagger
  builder/middleware/<package path>/<func>_middleware.go # Decorate<Func>(): the @Middleware decorator
api/<app>/openapi.yaml               # the OpenAPI spec of the rest server (openapi-<server>.yaml for another)
```

`gen/` mirrors the project: a package in `internal/app/api/rest` gets its
module in `gen/internal/app/api/rest`, so apps whose packages live under
`internal/` ([project layout](https://github.com/golang-standards/project-layout))
compile and `gen/` reads like the project. Below `gen/builder/middleware/` and
`gen/implementation/` the leading `internal` is written `internal_`, which Go
needs there (see [inject](../inject#generating)).

`Modules()` returns the doors sorted by name, then the `@Middleware`
decorators the doors reach and, when the app has servers,
`multiserverfx.Module()`, which starts all of them. Each door includes the
inject modules of its handlers, so only what the app serves is built.
Generated files start with `// Code generated by builder; DO NOT EDIT.`; every
run removes the ones no longer produced, including the main of a removed app.

Settings are generated too: a package declares a struct marked `@Config`
whose fields carry `default` and `desc` tags, and inject registers one config
key per field and provides `*Struct` to the constructors that receive it (see
[`inject`](../inject#config)). A door that reaches such a constructor
includes the config module, so the package never imports `wrapper/config`.
Factory clients too: `@Inject(index=0, name=quote, plugins=[otel])` on a
`*resty.Client` (redis, mongo, NATS, Pub/Sub, gocql, AWS, `*sql.DB` through
godror or pgx) parameter makes
inject build that client with those plugins and its own config under
`boost.factory.resty.clients.quote` (see
[`inject`](../inject#factory-clients)), so the app writes no factory module;
a client with the `otel` plugin starts the OpenTelemetry providers too.

builder owns the main of every app: a `cmd/<app>/main.go` without that header
fails the generation instead of being overwritten. Other files under `cmd/`
(tests next to the main, other commands) are kept.

### Servers

- `rest`, `grpc` and `mcp` use the shipped
  [echo](../fx/modules/factory/contrib/labstack/echo/v4),
  [gRPC](../fx/modules/factory/contrib/google.golang.org/grpc/v1/server) and
  [MCP](../fx/modules/factory/contrib/modelcontextprotocol/go-sdk/v1/server)
  fx modules, configured under `boost.factory.echo`,
  `boost.factory.grpc.server` and `boost.factory.mcp.server`.
- Any other name is a separate server configured under
  `<app>.server.<name>` (`api.server.admin.port`): give it its own port.
- A server name serves one kind of door: REST, gRPC or MCP.
- Plugins come from the server's [`@Server`](#server-the-plugins-of-a-server)
  or, without one, from its default set. A plugin of your own comes from
  `@Provide` instead: a `[]boostecho.Plugin`
  (REST) or `[]server.Plugin` (gRPC,
  [`grpc/v1/server`](../factory/contrib/google.golang.org/grpc/v1/server);
  MCP, [`go-sdk/v1/server`](../factory/contrib/modelcontextprotocol/go-sdk/v1/server))
  provided with `name=<server>` reaches that server, `rest`, `grpc` and `mcp`
  included; one provided without `name` reaches `rest`, `grpc` or `mcp` too.
  The door includes the provider's inject module, so the generated main needs
  nothing else:

```go
// Plugins tags the admin responses.
// @Provide(name=admin, index=0)
func Plugins() []boostecho.Plugin { ... }
```

## OpenAPI

`go generate` writes the OpenAPI 3.0.3 spec of every REST server from its
`@REST` annotations, with no other code: `api/<app>/openapi.yaml` for `rest`,
`api/<app>/openapi-<server>.yaml` for another server (`api/` next to the
scanned directory). Each `@REST` is one operation:

- the path is the echo path with `:id` written `{id}` (and `*` written
  `{wildcard}`); every path parameter is a required string unless a
  `@Param(in=path)` says otherwise;
- `summary` is the first line of the handler's doc comment, `description` the
  lines after it;
- `operationId` is the method name, or `id=` of `@REST` (the package or the
  receiver is prepended when two handlers share a name);
- `tags` is the handler's package, or `tags=` of `@REST`.

Three annotations, all optional, describe the bodies and parameters; they go
on the `@REST` handler and hold for each of its routes:

```go
// Create creates an order.
// It checks the stock first.
// @REST(method=POST, path=/orders)
// @Request(type=CreateOrder)
// @Response(status=201, type=order.Order)
// @Response(status=409, description=Out of stock)
func (h *Handler) Create(c echo.Context) error { ... }

// List returns the orders.
// @REST(method=GET, path=/orders, id=listOrders, tags=[orders, read])
// @Param(in=query, name=limit, type=integer, description=most orders to return)
// @Response(type=[]order.Order)
func (h *Handler) List(c echo.Context) error { ... }
```

| Annotation | Key | Meaning |
|---|---|---|
| `@Request` | `type` | the JSON body (`requestBody`, required); one per handler |
| `@Response` | `status` | HTTP status, default `200`; repeatable, one per status |
| | `type` | the JSON body; without it the response has no body |
| | `description` | default the status text (`Created`) |
| `@Param` | `in` | `query`, `path` or `header` |
| | `name` | parameter name; a `path` one must be in the path |
| | `type` | `string` (default), `integer`, `number` or `boolean` |
| | `required` | `true` or `false` (default); a `path` parameter is always required |
| | `description` | free text |

`type` is a Go type as the handler's file writes it: a type of the
handler's package (`CreateOrder`), of a package the file imports
(`order.Order`), or a pointer, slice or map of one (`*Order`, `[]Order`,
`map[string]Order`). The schema follows `encoding/json`: the json tag names
the property, `omitempty`/`omitzero` make it optional and `-` leaves it out,
`,string` makes it a string, unexported fields are skipped and embedded
structs are promoted. `time.Time` is a `date-time` string, `[]byte` a
`byte` string, `json.RawMessage` any value (`{}`, also on Go 1.27+, where it
is an alias of `jsontext.Value`), slices are arrays, maps are objects with
`additionalProperties`, and every named struct goes to
`components/schemas` and is referenced from there.

Without `@Response` an operation answers `200` with no body. Every operation
also answers `4XX` and `5XX` with `Error`, the
[`restresponse.Error`](../model/restresponse) body the `errorHandler` plugin
writes.

With `swagger` among the plugins of the server's
[`@Server`](#server-the-plugins-of-a-server), builder also writes
`gen/builder/<app>/openapi/doc.go`, which registers the spec with
[swag](https://github.com/swaggo/swag), and the server's door includes it:
the swagger plugin serves the spec at `/swagger/doc.json` and the UI at
`/swagger/index.html`. swag holds one spec per process, so only one REST
server of an app may list `swagger`.

```go
// Package rest configures the rest server.
// @Server(type=rest, plugins=[recover, requestId, logger, errorHandler, swagger])
package rest
```

`docs=<server>` (`rest` only) serves the spec of another REST server of the
app: the server that lists `swagger` serves the spec of the server `docs`
names (default: its own). It may have no `@REST`, so the API answers on one
port and `/swagger/index.html` on another: a named server listens on
`<app>.server.<name>.port`. Only `rest` writes `api/<app>/openapi.yaml`; a
server without routes writes no spec.

```go
// @Server(type=rest, app=orders, plugins=[recover, requestId, logger, errorHandler, health])
package rest

// @Server(type=rest, name=docs, app=orders, plugins=[recover, logger, swagger], docs=rest)
package docs
```

```yaml
orders:
  server:
    docs:
      port: 8091 # the API stays on boost.factory.echo.port (8080)
```

The spec is generated like `gen/`: it starts with
`# Code generated by builder; DO NOT EDIT.`, every run removes the generated
specs no longer produced, `Stale` reports the ones that differ, and an
`openapi.yaml` written by hand fails the generation instead of being
overwritten.

## Validation

The command fails, without touching the output directory, when:

- `method` is missing or unknown, or `path` is missing;
- `@WebSocket` has no `path`;
- the same `method`+`path` is declared twice in one server (a
  `@WebSocket` counts as a `GET`), a gRPC
  `register` twice, or an MCP tool name twice;
- an MCP tool name has a character other than letters, digits, `_`, `-` and
  `.`, or more than 128;
- the handler signature does not match the door;
- a method handler has no `@Provide` of its receiver;
- the receiver of a handler method, or a `@GRPC` constructor, is one of the
  implementations of a set (`@Default`): a door is built from one
  constructor, so it takes the chosen value through a type of its own;
- `@GRPC` has no single default `@Provide`, or `register` does not resolve
  to an exported function;
- an app has two `@Function`, or `adapter` is missing or unknown, or its
  list is empty or repeats a name;
- `@Job` has no `app`, an app has two `@Job`, or a job app also has a
  server door or a `@Function`;
- `middlewares` is not written as `[a, b]`, or lists an empty, unknown or
  repeated name;
- a server is used by two kinds of door;
- `rest`, `grpc` or `mcp` gets both a `[]Plugin` with `name=<server>` and
  one without `name`: provide one of them;
- `@Server` is not in a package doc, has no `type`, an unknown one, an
  unknown or repeated plugin, `name` on `cloudevents`, names a server of
  another type or one no app has (or an app whose `@Function` does not run
  `cloudevents`), is repeated for a server, or meets a `@Provide []Plugin`
  of the same server;
- `docs=` is on a type other than `rest`, comes without `swagger` in
  `plugins`, or names a server the app does not have, one that is not REST
  or one with no `@REST`;
- an app or server name is invalid, or an annotation has an unknown key;
- the handler is unexported or in package `main`;
- `@Middleware` lists no plugin, an unknown one or one twice, is repeated,
  is on a struct, is not on a single `@Provide`, decorates a group, a type that is not an
  exported non-generic interface with methods, or a method that breaks the
  rules above, or two constructors decorate the same interface (unless they
  are implementations of the same set);
- `cmd/<app>/main.go` exists and was not generated by builder;
- `@Request`, `@Response` or `@Param` is on a function without `@REST`;
  `@Request` is repeated; a `type` does not exist or is not a type name, a
  pointer, slice or map; a `@Response` `status` is repeated or not between
  100 and 599; a `@Param` `in` or `type` is unknown, has no `name`, is
  repeated, or is `in=path` with a name the path does not have;
- two routes of a server are one OpenAPI path (`/orders/:id` and
  `/orders/:key`), or two REST servers of an app list `swagger`;
- `api/<app>/openapi.yaml` exists and was not generated by builder;
- any inject validation fails (see [`inject`](../inject#validation)).

## Library

```go
// what cmd/builder does: gen/ under the module of src, mains under cmd,
// OpenAPI specs under src/api
err := builder.Generate(ctx, src, "gen", "cmd") // empty cmd: no main

// the files Generate would write, change or remove, relative to src
// (OpenAPI specs included)
stale, err := builder.Stale(ctx, src, "gen", "cmd")
```

`Stale` writes nothing, which lets a test of the app check that `gen/`, the
mains and the OpenAPI specs are up to date:

```go
func TestGeneratedCodeIsUpToDate(t *testing.T) {
	stale, err := builder.Stale(context.Background(), ".", "gen", "cmd")
	require.NoError(t, err)
	assert.Empty(t, stale, "run go generate")
}
```

The steps underneath, for a tool of its own:

```go
modulePath, moduleDir, _ := inject.FindModule(".")
entries, _ := builder.CollectEntries(".")
g, _ := inject.NewGraphFromEntries(ctx, entries)
spec, _ := builder.NewSpec(entries, g, builder.LoadPackages(".")) // loads the interfaces @Middleware decorates
opts := builder.Options{
	GeneratorOptions: inject.GeneratorOptions{ModulePath: modulePath, ModuleDir: moduleDir, OutputDir: outputDir},
	CmdDir:           cmdDir, // empty: no main
}
doors := builder.NewGenerator(spec, opts)
files, _ := doors.Render(ctx)    // builder/<app>/... and builder/middleware/... relative to OutputDir
mains, _ := doors.RenderCmd(ctx) // <app>/main.go relative to CmdDir
specs, _ := doors.RenderAPI()    // <app>/openapi.yaml relative to the api directory (Options.APIDir for Generate)
// or doors.Generate(ctx) to write both
```

## Example

[`examples/simple`](./examples/simple) has three apps:

- `api`: REST `POST /orders` and `GET /orders/:id` on `rest` (documented
  with `@Request`/`@Response`, spec in
  [`api/api/openapi.yaml`](./examples/simple/api/api/openapi.yaml)), `GET`/`HEAD
  /live` on `admin` (built with the `X-Served-By: admin` plugin of
  `probe.Plugins`), the gRPC health service on `grpc` and the `check_stock`
  MCP tool of `stocktool` on `mcp`; `POST /orders` and `check_stock`
  check `stock.Service`, implemented by `stock/memory` (`@Default`, with
  `@Middleware(log, prometheus)`) and `stock/unlimited`, chosen by
  `builder.examples.simple.stock.implementation`
  (`BUILDER_EXAMPLES_SIMPLE_STOCK_IMPLEMENTATION`); `stock/memory` reads its
  sold-out items from its `@Config Options`
  (`builder.examples.simple.stock.memory.soldOut`, env
  `BUILDER_EXAMPLES_SIMPLE_STOCK_MEMORY_SOLD__OUT`, default `sold-out`);
- `order-worker`: the `ordercreated` function on the cloudevents, the nats or
  the pubsub adapter, chosen by `orderWorker.function.adapter`
  (`ORDER__WORKER_FUNCTION_ADAPTER`, default `cloudevents`), behind the
  `recovery` and `logger` middlewares; its handler injects the publisher with
  `drivers=[nats, pubsub]`, so the worker links no Kafka client. Its package
  is `gen/builder/order-worker`, package `orderworker`;
- `stock-audit`: the `@Job` of `stockaudit`, which asks `stock.Service` (the
  decorated memory one by default) for the items of its `@Config Options`
  (`builder.examples.simple.stockaudit.items`, default `book, pen,
  sold-out`), logs the sold-out ones and exits.

`cmd/api/main.go`, `cmd/order-worker/main.go` and `cmd/stock-audit/main.go`
are generated. Its tests call the
routes, the gRPC service and the MCP tool of the generated app, check that the handler
receives the stock decorator and that prometheus counted its call, boot the
api with `unlimited` (wired without the decorator), with an unknown name
(the boot fails) and with `SOLD__OUT=book,pen` (the env replaces the
default list), run the function handler, boot the worker with each adapter
(nats on an embedded server) and with an unknown one (the boot fails), run
the generated main with only `ORDER__WORKER_FUNCTION_ADAPTER=nats` until it records
an order published on NATS and then send it SIGTERM (it exits 0 within a
second), run it with only `ORDER__WORKER_FUNCTION_ADAPTER=pubsub`, v2 and v1, against
a `pstest` fake until it records a CloudEvent and a raw message, stays up
and exits 0 on SIGTERM, and with no subscription (the boot fails naming it),
build the worker and check with `go version -m` that it has no
`confluent-kafka-go`, boot it with the kafka driver (the boot fails listing
`nats, noop, pubsub`), run the generated main of `stock-audit` on the memory
stock (it exits 0 by itself), on the remote stock against a warehouse that
answers 500 (it logs `job failed` and exits 1) and against one that never
answers, sending SIGTERM while the job waits (the job context is cancelled
and it exits 1 within seconds), and fail when `gen/` or a main is stale.

## Non-goals

- A YAML spec: annotations are the only source, and server settings stay in
  boost config.
- Generating proto from annotations: the `.proto` in `api/` is the source,
  and code may come from it, never the reverse.
- Transport-agnostic handlers: a handler is native to its door.
- Per-route middleware and GraphQL.
- `cache` and `fallback` in `@Middleware` (they need a cache manager or a
  fallback per method), and different middlewares per method.
