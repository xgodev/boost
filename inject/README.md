# inject

`inject` generates [fx](https://github.com/uber-go/fx) modules from comment
annotations. You annotate constructors with `@Provide` and entry points with
`@Invoke`; the generator reads them with the [`annotation`](../annotation)
package, builds the dependency graph, checks it and writes one fx module per
function plus a root `Module()` that wires the whole application.

## Annotations

| Annotation | On | Meaning |
|---|---|---|
| `@Provide(index=N)` | constructor | result `N` is provided to the graph |
| `@Provide(name=X, index=N)` | constructor | result `N` is provided as the named value `X` (`name:"X"`) |
| `@Provide(group=X, index=N)` | constructor | result `N` is added to the value group `X` (`group:"X"`) |
| `@Inject(index=N)` | `@Provide`/`@Invoke` function | parameter `N` must have a provider in the graph |
| `@Inject(name=X, index=N)` | `@Provide`/`@Invoke` function | parameter `N` receives the named value `X` |
| `@Inject(group=X, index=N)` | `@Provide`/`@Invoke` function | parameter `N` (a slice `[]T`) receives every `T` of group `X` |
| `@Inject(name=X, index=N, plugins=[a, b])` | `@Provide`/`@Invoke` function | parameter `N`, a factory client (`*resty.Client`, `*nats.Conn`, `*gocql.Session`, ...), is built by the generator with the plugins `a` and `b` (see below) |
| `@Inject(index=N, drivers=[a, b])` | `@Provide`/`@Invoke` function | parameter `N`, a `*publisher.Publisher`, is built by the generator with only the drivers `a` and `b` (see [Publisher](#publisher)) |
| `@Inject(name=X, index=N, drivers=[d])` | `@Provide`/`@Invoke` function | parameter `N`, a `*sql.DB`, is built by the generator through the factory of driver `d` (`godror`, `pgx`; see [SQL databases](#sql-databases)) |
| `@Invoke` | function | the function runs when the application starts (`fx.Invoke`) |
| `@Default` | `@Provide` constructor | default implementation of a value with two or more providers; config picks one (see below) |
| `@Config` | struct | the struct's fields are config keys; the generator registers them and provides `*Struct` (see below) |

`index` is the zero-based position of the result or parameter and is always
required. A parameter without `@Inject` is linked to a default provider of
the same type when one is annotated; otherwise the application must provide
it (for example with `fx.Supply` or another fx module). Types are matched by
import path: two packages with the same name (one `boost` package per
publisher, say) declare different types.

```go
package greeting

// NewGreeter greets informally.
// @Provide(index=0)
func NewGreeter() *Greeter { return &Greeter{Prefix: "Hello"} }

// NewFormalGreeter greets formally.
// @Provide(name=formal, index=0)
func NewFormalGreeter() (*Greeter, error) { return &Greeter{Prefix: "Good morning"}, nil }
```

```go
package app

// Announce runs on start.
// @Inject(name=formal, index=0)
// @Inject(group=names, index=2)
// @Invoke
func Announce(formal, casual *greeting.Greeter, names []string, board *Board) { ... }
```

## Generating

Add a `go:generate` line to the application and run `go generate`:

```go
//go:generate go run github.com/xgodev/boost/inject/cmd/inject --boost.inject.output=gen
```

```bash
go generate ./...
```

The command starts with `boost.Start()`, so its settings are boost config keys
(flags, env vars or config files):

| Key | Env | Default | Description |
|---|---|---|---|
| `boost.inject.path` | `BOOST_INJECT_PATH` | `.` | directory scanned for annotations |
| `boost.inject.output` | `BOOST_INJECT_OUTPUT` | `gen/inject` | directory that receives the generated modules; must be inside the Go module |
| `boost.inject.graphviz` | `BOOST_INJECT_GRAPHVIZ` | (empty) | optional file that receives the dependency graph in Graphviz DOT format |

The output mirrors the project, the directory that holds it: each annotated
function's module sits at the path of its package in the project. A package
of another module mirrors its whole import path.

```
gen/
  module.go                                   # package gen: func Module() fx.Option
  greeting/newgreeter_module.go               # source in github.com/acme/app/greeting
  greeting/options_module.go                  # @Config struct Options
  internal/stock/new_module.go                # source in github.com/acme/app/internal/stock
  github.com/acme/lib/clock/new_module.go     # source in another module
```

Two renames keep the generated packages importable and apart (`GenPath`):

- an `internal` element below the first is written `internal_`. The
  generated packages import each other across `gen/`, and Go lets only the
  tree above an `internal/` directory import what is in it; a leading
  `internal/` sits right under `gen/`, so it stays. Under `gen/implementation/`
  and `gen/builder/middleware/` the leading one is written `internal_` too
  (`GenPathUnder`).
- the first element of a package of the project gets a trailing `_` when it
  is a directory the generators own (`builder`, `client`, `implementation`) or
  has a dot, as the first element of an import path has.

Each `<func>_module.go` declares `<Func>Module()`, an `fx.Module` with the
modules it depends on and `fx.Provide`/`fx.Invoke` of the function, wrapped in
`fx.Annotate` with `fx.ParamTags`/`fx.ResultTags` when names or groups are
used. Every run rewrites the output and removes generated files (those
starting with `// Code generated by inject; DO NOT EDIT.`) that are no longer
produced; other files in the output directory are kept.

The application uses the root module:

```go
func main() {
	boost.Start()

	fx.New(gen.Module()).Run()
}
```

## Default implementation

Two or more constructors may provide the same value (same type and name, no
group) when one of them is marked `@Default`: they form an implementation
set and config chooses which one is wired. The implementation is named after
its package.

```go
package memory // example.com/app/stock/memory

// @Provide(index=0)
// @Default
func New() stock.Service { ... }
```

```go
package unlimited // example.com/app/stock/unlimited

// @Provide(index=0)
func New(c *Client) stock.Service { ... }
```

The generator writes the switch in
`gen/implementation/<type import path>/<type>_implementation.go`:

```
gen/implementation/example.com/app/stock/service_implementation.go
  ServiceImplementationModule()  // includes only the chosen implementation's module
  ServiceImplementation()        // name of the chosen implementation
```

- The key is the package path of the type, relative to the Go module, plus
  the value name, plus `implementation`: `stock.implementation` (env
  `STOCK_IMPLEMENTATION`), `stock.formal.implementation` for
  `@Provide(name=formal)`. `_` splits segments and `a-b` becomes `aB`, so the
  key is always reachable from an environment variable. A type outside the
  module uses its full import path.
- Unset, the key holds the `@Default` package name.
- Only the chosen implementation's module is included: the others, and what
  only they depend on, are never built.
- An unknown name fails the boot with an error naming the key, the value and
  the valid names; it never falls back to the default.
- Every consumer and the root `Module()` include the switch instead of the
  implementations. The graph still links consumers to every implementation,
  so cycles are found whatever the config says.

"Default implementation" (`@Default`) is not "default provider" (a
`@Provide` without `name`): a set of named values has a default
implementation too.

## Config

A package that needs settings declares a struct marked `@Config`; the
generator writes the `config.Add` registration and provides `*Struct` to the
constructors that receive it. The package never imports `wrapper/config`.

```go
package resty // example.com/app/internal/pkg/client/quote/resty

// @Config
type Options struct {
	BaseURL string        `default:"http://localhost" desc:"quote API base URL"`
	Timeout time.Duration `default:"2s" desc:"call timeout"`
	Token   string        `hide:"true" desc:"API token"`
}

// @Provide(index=0)
func New(o *Options) quote.Service { ... }
```

The generator writes `gen/<import path>/options_module.go`:

```go
const optionsRoot = "internal.pkg.client.quote.resty"

func init() {
	// env INTERNAL_PKG_CLIENT_QUOTE_RESTY_BASE__URL
	config.Add(optionsRoot+".baseUrl", "http://localhost", "quote API base URL")
	// env INTERNAL_PKG_CLIENT_QUOTE_RESTY_TIMEOUT
	config.Add(optionsRoot+".timeout", 2*time.Second, "call timeout")
	// env INTERNAL_PKG_CLIENT_QUOTE_RESTY_TOKEN
	config.Add(optionsRoot+".token", "", "API token", config.WithHide())
}

func OptionsModule() fx.Option // provides *resty.Options from config.NewOptionsWithPath
```

- `@Config` takes no arguments and goes on an exported struct outside
  package `main`; at most one per package.
- Every exported field is a key, unless tagged `config:"-"`. Supported types:
  `string`, `bool`, `int`, `int8`..`int64`, `uint`, `uint8`..`uint64`,
  `float32`, `float64`, `time.Duration` and `[]string`.
- `desc` is required. `default` is optional (the zero value without it) and
  is parsed when generating: `strconv` rules for bool and numbers,
  `time.ParseDuration` for durations, a comma list for `[]string`.
  `hide:"true"` registers a secret (`config.WithHide()`). `config:"name"`
  renames the key segment; it must be lowerCamel (`^[a-z][a-zA-Z0-9]*$`).
- The root key is the package path relative to the Go module, with the
  segment rules of the implementation key (its full import path outside
  the module). The field segment is the field's words in lowerCamel
  (`BaseURL` -> `baseUrl`, `HTTPTimeout` -> `httpTimeout`), which is what
  the env loader builds from `BASE__URL`: the env var of each key is
  written next to its `config.Add`.
- Values are read when the module is built, after `boost.Start()` loaded
  flags, env vars and config files; a `[]string` env value is split by
  commas.

## Factory clients

A parameter whose type is a client a boost factory builds, with `@Inject`,
is built by the generator: one client per name, each with its own config and
the plugins its `@Inject` lists. The app writes no factory module.

```go
package resty // example.com/app/internal/pkg/client/quote/resty

// @Provide(index=0)
// @Inject(index=0, name=quote, plugins=[otel, prometheus])
func New(c *resty.Client) quote.Repository { ... }
```

The generator writes `gen/client/<client type import path>/<name>_<type>.go`
(`default_client.go` for an `@Inject` without `name`):

```go
const quoteClientRoot = "boost.factory.resty.clients.quote"

func init() {
	factory.ConfigAdd(quoteClientRoot)
	otelplugin.ConfigAdd(quoteClientRoot + ".plugins.otel")
	prometheusplugin.ConfigAdd(quoteClientRoot + ".plugins.prometheus")
}

func QuoteClientModule() fx.Option // provides *resty.Client `name:"quote"`

func newQuoteClient(ctx context.Context) (*resty.Client, error) {
	otel, err := otelplugin.NewOtelrestyWithConfigPath(quoteClientRoot + ".plugins.otel")
	...
	return factory.NewClientWithConfigPath(ctx, quoteClientRoot, otel.Register, prometheus.Register)
}
```

| Client type | Factory | Plugins |
|---|---|---|
| `*resty.Client` (`github.com/go-resty/resty/v2`) | `factory/contrib/go-resty/resty/v2` | `log`, `health`, `otel`, `datadog`, `prometheus`, `retry`, `requestid` |
| `*redis.Client`, `*redis.ClusterClient` (`github.com/redis/go-redis/v9`) | `factory/contrib/redis/go-redis/v9` | `health`, `otel`, `datadog`, `prometheus` |
| `*mongo.Conn` (`factory/contrib/go.mongodb.org/mongo-driver/v1`, `/v2`) | the same package | `health`, `otel`, `datadog`, `prometheus` |
| `*nats.Conn` (`github.com/nats-io/nats.go`) | `factory/contrib/nats-io/nats.go/v1` | `health`, `log` |
| `*pubsub.Client` (`cloud.google.com/go/pubsub/v2`) | `factory/contrib/cloud.google.com/pubsub/v2` | `log`, `datadog`, `prometheus` (gRPC client plugins) |
| `*bigtable.Client` (`cloud.google.com/go/bigtable`) | `factory/contrib/cloud.google.com/bigtable/v1` (root `boost.factory.bigtable`) | `log`, `datadog`, `prometheus` (gRPC client plugins) |
| `*bigquery.Client` (`cloud.google.com/go/bigquery`) | `factory/contrib/cloud.google.com/bigquery/v1` (root `boost.factory.gcp.bigquery`) | `log`, `datadog`, `prometheus` (gRPC client plugins) |
| `*monitoring.MetricClient` (`cloud.google.com/go/monitoring/apiv3/v2`) | `factory/contrib/cloud.google.com/monitoring/v1` (root `boost.factory.gcp.monitoring`) | `log`, `datadog`, `prometheus` (gRPC client plugins) |
| `*gocql.Session` (`github.com/gocql/gocql`) | `factory/contrib/gocql/gocql/v1` | `health` |
| `*gocql.Session` (`github.com/apache/cassandra-gocql-driver/v2`) | `factory/contrib/apache/cassandra-gocql-driver/v2` | `health` |
| `*sns.Client`, `*sqs.Client`, `*kinesis.Client` (`github.com/aws/aws-sdk-go-v2/service/...`) | `factory/contrib/aws/aws-sdk-go-v2/v1/client/<service>` (root `boost.factory.aws`) | `datadog` |
| `*kafka.Producer` (`github.com/confluentinc/confluent-kafka-go/v2/kafka`, needs cgo) | `factory/contrib/confluentinc/confluent-kafka-go/v2` | none |
| `*sql.DB` (`database/sql`), with `drivers=[godror]` or `drivers=[pgx]` | `factory/contrib/godror/godror/v0` (root `boost.factory.godror`, needs cgo) or `factory/contrib/jackc/pgx/v5` (root `boost.factory.pgx`) | `health`, `otel`, `datadog` (`factory/core/database/sql/plugins`) |

Redis, MongoDB, NATS, Pub/Sub, Bigtable, BigQuery, Cloud Monitoring, gocql, kafka and SQL clients hold connections, so their
constructor also takes `fx.Lifecycle` and closes the client when the app stops (`*mongo.Conn`
through `Conn.Close`, which disconnects its `*mongo.Client`):

```go
func newEventsConn(ctx context.Context, lc fx.Lifecycle) (*nats.Conn, error) {
	...
	c, err := factory.NewConnWithConfigPath(ctx, eventsConnRoot, health.Plugin, log.Register)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.StopHook(c.Close))
	return c, nil
}
```

- **Name.** `name=x` is the client `x`; without `name` it is the default
  client of the factory. A name is lowerCamel (`^[a-z][a-zA-Z0-9]*$`) so an
  env var reaches its keys.
- **Config.** The default client keeps the factory's root
  (`boost.factory.resty.*`); a named one lives under
  `<factory root>.clients.<name>` (`boost.factory.resty.clients.quote.host`,
  env `BOOST_FACTORY_RESTY_CLIENTS_QUOTE_HOST`) with the factory's defaults.
  Each plugin sits under the client
  (`boost.factory.resty.clients.quote.plugins.otel.enabled`, default
  `true`): the annotation chooses the plugins, config only turns one off.
- **OpenTelemetry.** The module of a client with the `otel` plugin also
  includes
  [`otelfx.Module()`](../fx/modules/factory/contrib/go.opentelemetry.io/otel/v1),
  which starts the providers on boot and shuts them down on stop (once per
  app): without it the plugin reports to a noop provider.
- **Shared.** Consumers with the same type and name share one client. Each
  may list `plugins` only if the lists are equal; a consumer without
  `plugins` takes the client as the others declare it; no list anywhere is a
  client without plugins.
- **The app wins.** When a `@Provide` of the app provides the value (same
  type and name), it is used and nothing is generated. A client parameter
  without `@Inject` is left to the app.
- Every consumer's module and the root `Module()` include
  `<Name>ClientModule()`. fx builds the client only when a consumer is
  built, so a client of an implementation that config did not choose is
  never built.

### SQL databases

A `*sql.DB` is built by the factory of the driver its `@Inject` names, so
only that driver is imported (godror needs cgo, and the Oracle client
libraries at run time):

```go
package oracle // example.com/app/internal/pkg/datastore/gold/oracle

// @Provide(index=0)
// @Inject(index=0, name=gold, drivers=[godror], plugins=[health, otel])
func New(db *sql.DB) gold.Repository { ... }
```

The generator writes `gen/client/database/sql/gold_db.go`, which provides
the `*sql.DB` `name:"gold"` from the keys under
`boost.factory.godror.clients.gold` (`connectString`, `username`,
`password`, ...; env `BOOST_FACTORY_GODROR_CLIENTS_GOLD_CONNECTSTRING`) and
closes it when the app stops:

```go
func newGoldDB(ctx context.Context, lc fx.Lifecycle) (*sql.DB, error) {
	health, err := healthplugin.NewHealthPluginWithConfigPath(goldDBRoot + ".plugins.health")
	...
	c, err := factory.NewDBWithConfigPath(ctx, goldDBRoot, health, otel)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.StopHook(c.Close))
	return c, nil
}
```

- **One driver.** `drivers` names exactly one: `godror` (Oracle) or `pgx`
  (PostgreSQL). Consumers of one `*sql.DB` name the same driver, or only one
  names it and the others take it; a `*sql.DB` no consumer names a driver
  for fails the generation.
- **The app wins.** A `*sql.DB` the app provides needs no driver, and
  `drivers` on its consumers fails the generation.
- **Ping at boot.** The factory pings the database while it builds the
  `*sql.DB`, so a database that is down fails the boot before any `@Job` or
  handler runs. With `ping=false` under the client root
  (`BOOST_FACTORY_GODROR_CLIENTS_GOLD_PING=false`) the boot does not
  connect, and the error shows up on the first query, where the app can
  handle it (an alert, a retry).
- The plugins are passed to the factory as they are (`health`, `otel`),
  since they are `sql.Plugin` values; the pool keys stay under
  `boost.factory.sql`.

## Publisher

A `*publisher.Publisher` (`github.com/xgodev/boost/wrapper/publisher`)
parameter with `@Inject` is built by the generator, with the driver one config
key names. The app writes no driver module.

```go
package boost // example.com/app/publisher/ordercreated/boost

// @Provide(index=0)
// @Inject(index=0)
func New(p *publisher.Publisher) ordercreated.Publisher { ... }
```

The generator writes `gen/client/github.com/xgodev/boost/wrapper/publisher/publisher.go`
with `PublisherModule()`, which wires the publisher and only the chosen driver
and its client:

| `boost.wrapper.publisher.driver.name` | Driver | Client |
|---|---|---|
| `noop` (default) | `wrapper/publisher/driver/extra/noop` | none |
| `nats` | `wrapper/publisher/driver/contrib/nats-io/nats.go/v1` | default `*nats.Conn` (`boost.factory.nats.*`) |
| `pubsub` | `wrapper/publisher/driver/contrib/cloud.google.com/pubsub/v2` | default `*pubsub.Client` (`boost.factory.gcp.pubsub.*`) |
| `kafka` | `wrapper/publisher/driver/contrib/confluentinc/confluent-kafka-go/v2` | default `*kafka.Producer` (`boost.factory.confluent.*`) |

- **Choice.** Env `BOOST_WRAPPER_PUBLISHER_DRIVER_NAME=nats`. An unknown
  value fails the boot with `NotValid`, naming the key, the value and the
  valid names. The key is `.driver.name`, not `.driver`: `.driver` holds the
  drivers' options.
- **Clients.** Each driver takes the default client of its factory, the
  same one an `@Inject` without `name` gets (see [Factory clients](#factory-clients)):
  the app and the publisher share it, with the plugins the app lists. The
  adapter of a builder `@Function` shares it too
  (`GeneratorOptions.DefaultClients`).
- **Drivers.** `@Inject(index=0, drivers=[nats, pubsub])` generates only
  those drivers and their clients, plus `noop`, the default; without
  `drivers` all of them are. The generated drivers are the union of what the
  consumers list, and all of them when one consumer lists none. A driver not
  generated is an unknown value for the key: the boot fails listing the
  generated ones (`valid: nats, noop, pubsub`). An app that leaves `kafka`
  out links neither `confluent-kafka-go` nor librdkafka. An unknown name,
  `drivers=[]`, or `drivers` on a parameter that is not
  `*publisher.Publisher` (or on `@Provide`) fails the generator with
  `NotValid`.
- **cgo.** The kafka client binds librdkafka through cgo, so its files build
  only with cgo (`//go:build cgo`). An app built with `CGO_ENABLED=0` still
  builds; choosing `kafka` there fails the boot with `NotSupported`. Leave
  `kafka` out of `drivers` to keep cgo and librdkafka out of the app.
- **Named.** `@Inject(index=0, name=orders)` on a `*publisher.Publisher`
  builds the publisher `orders`, in `gen/client/.../wrapper/publisher/orders`
  (`orders.PublisherModule()`, provided as `name:"orders"`). Its drivers take
  the named client `orders` of their factory (`boost.factory.nats.clients.orders.*`,
  `boost.factory.gcp.pubsub.clients.orders.*`, ...), and its driver is
  chosen by `boost.wrapper.publisher.clients.orders.driver.name`. `drivers`
  works per publisher. The name follows the client names: `[a-z][a-zA-Z0-9]*`,
  else `NotValid`.
- **The app wins.** When a `@Provide` of the app provides
  `*publisher.Publisher` (with the same name, or none), it is used and
  nothing is generated for it. `plugins` do not apply.
- The hand-written driver fx modules (`fx/modules/wrapper/publisher/...`) and
  their `.enabled` keys are unchanged; use them or `PublisherModule()`, not
  both.

## Validation

The generator fails, without touching the output directory, when:

- `index` is missing, out of range or declared twice;
- a function has both `@Provide` and `@Invoke`, or `@Inject` without either;
- `@Provide` points to an `error` result, or uses both `name` and `group`;
- `@Inject(group=...)` is on a parameter that is not a slice;
- two functions provide the same value (same type and name; groups may have
  many providers) and none is `@Default`;
- `@Default` takes arguments, is not on a function with exactly one
  `@Provide`, is on a group, or its value has no other provider;
- an implementation set has two `@Default`, a member with more than one
  `@Provide`, two members in packages with the same name, members providing
  different types, or a type that is not named (`T`, `*T`, `pkg.T`,
  `*pkg.T`);
- a consumer of an implementation set lives in a member's package (the
  switch would import itself);
- two generated config keys (of `@Config` fields or implementation
  switches) are equal, or one is the parent of another (`a.b` and `a.b.c`);
- `@Config` takes arguments, is on a function, an unexported struct or in
  package `main`, is combined with another inject annotation, or appears
  twice in a package;
- a `@Config` field is embedded, has an unsupported type, lacks `desc`, has
  a `default` that does not parse for its type or a `config` name that is
  not lowerCamel, or is unexported and tagged;
- an `@Inject` parameter has no provider and is not a factory client;
- `plugins` is on a `@Provide`, on a parameter that is not a factory client
  or that the app provides, or with `group`; lists an unknown or repeated
  plugin; or differs between two consumers of one client;
- `drivers` is on a `@Provide` or on a parameter that is neither
  `*publisher.Publisher` nor `*sql.DB`, is empty, or lists an unknown or
  repeated driver;
- a `*sql.DB` inject builds has no driver, `drivers` names more than one,
  two consumers of it name different drivers, or the app provides it;
- a client name is not lowerCamel, or two clients would be written to the
  same file (`name=default` and the unnamed client);
- the dependencies have a cycle, or a function depends on what it provides;
- an annotated function is unexported or in package `main` (the generated
  code must import it);
- the output directory is not inside the Go module.

Annotations other than `@Config` on structs, and annotations on methods,
are ignored with a warning.

## Library

The command is a thin wrapper over the package API, which can be used to
build other generators or to check that the generated code is up to date:

```go
modulePath, moduleDir, _ := inject.FindModule(".")
entries, _ := inject.CollectEntries(".")
g, _ := inject.NewGraphFromEntries(ctx, entries)
files, _ := inject.NewGenerator(g, inject.GeneratorOptions{
	ModulePath: modulePath,
	ModuleDir:  moduleDir,
	OutputDir:  outputDir, // absolute
}).Render(ctx) // or Generate(ctx) to write them
```

`WriteGraphviz`/`ExportInjectGraphToGraphviz` export the graph in DOT format.

Generators built on top of inject (such as [`builder`](../builder)) reuse:

| Function | Purpose |
|---|---|
| `GeneratorOptions.BaseImport()` | import path of the output dir |
| `GenPath(base, importPath)` / `GenPathUnder(base, sub, importPath)` | directory under the output dir (or its `sub` dir) that mirrors a package: its path in the project, the whole import path for another module |
| `ModuleOf(base, entry)` | import and module call (`gen_x_hash.NewXModule()`, `gen_x_hash.OptionsModule()` for a `@Config`) of a component |
| `ConfigKey(modulePath, importPath)` / `ConfigEnv(root, segment)` | root config key of a package's `@Config` and the env var of one of its keys |
| `ProviderFor(g, entry, tp)` | component and result index providing the default value of a type written in the file of `entry` |
| `Provider(g, pkg, tp)` | deprecated: as `ProviderFor`, but matches types by package name |
| `Alias(prefix, name, path)` | collision-free import alias (`prefix_name_hash`) |
| `Clients(g)` / `Client.Module(base)` | factory clients the generator builds, and the import and module call of one |
| `GeneratorOptions.DefaultClients` / `ClientModule(base, id)` | client types (`github.com/nats-io/nats.go.Conn`) whose default client is generated for the caller to wire, and the import and module call of one (`client_nats_hash.DefaultConnModule()`) |
| `GeneratorOptions.NamedClients` / `NamedClientModule(base, id, name)` | the same for named clients (`ClientRef{ID, Name}`, `client_nats_hash.OrdersConnModule()`) |
| `DefaultClientProvider(g, id)` / `ClientProvider(g, id, name)` | component providing the default (or the named) client of a type, with an ungrouped `@Provide` |
| `Publishers(g)` | publishers the generator builds: the unnamed one, then the named ones by name |
| `ExecuteTemplate(tmpl, name, data)` | executes a template and gofmt's the output |
| `WriteGenerated(ctx, dir, files, header)` | writes files and removes stale ones starting with `header` |

See [`examples/simple`](./examples/simple),
[`examples/publisher`](./examples/publisher) and
[`examples/samename`](./examples/samename) (two `@Config Options` in packages
named `boost`): their tests run the generated application and fail when
`gen/` is stale.
[`examples/clients`](./examples/clients) injects a NATS conn, a Pub/Sub
client, gocql v1 and v2 sessions, a Bigtable client, a BigQuery client
(`history`) and a Cloud Monitoring metric client (`queues`); its test starts
the app against an embedded NATS server, the Pub/Sub emulator, a fake
Cassandra node, the in-process Bigtable emulator (`bttest`), a fake BigQuery
REST API (reached through
`boost.factory.gcp.bigquery.clients.history.apiOptions.useEmulator` and
`emulatorHost`) and a fake Cloud Monitoring gRPC API (through the same keys
under `boost.factory.gcp.monitoring.clients.queues`), and checks the clients are closed when the app stops.

## Limitations

- Each generated `<Func>Module()` returns its options only on the first call
  (`sync.Once`), so a constructor reached by several modules is registered
  once. Build the fx application once per process.
- fx provides every non-error result of a constructor, whatever `@Provide`
  declares; `@Provide` only tells the generator which results to track.
- The scan also loads the packages imported by the scanned code, which makes
  a run take a few seconds on large dependency trees.
