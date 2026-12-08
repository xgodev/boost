# godror Factory

## Overview

Builds a `*sql.DB` for Oracle through [godror](https://github.com/godror/godror),
with the `database/sql` plugins of `factory/core/database/sql/plugins`
(`health`, `otel`, `datadog`). godror needs cgo to build and the Oracle
client libraries (Instant Client) at run time.

## Usage

```go
boost.Start()

db, err := godror.NewDB(ctx)                                 // root boost.factory.godror
db, err := godror.NewDBWithConfigPath(ctx, "app.db.orders")  // another root, same keys
```

In a builder app, `@Inject(index=N, drivers=[godror])` builds it (see
[`inject/README.md`](../../../../../inject/README.md#sql-databases)).

## Configuration

| Key | Default | Description |
|---|---|---|
| `boost.factory.godror.connectString` | `localhost:1521/database?connect_timeout=2` | connection string |
| `boost.factory.godror.username` | `""` | database user (used only with `password`) |
| `boost.factory.godror.password` | `""` | database password (used only with `username`) |
| `boost.factory.godror.maxLifetime` | `1h` | maximum time a session may be reused |
| `boost.factory.godror.sessionTimeout` | `5m` | session timeout |
| `boost.factory.godror.waitTimeout` | `30s` | wait timeout |
| `boost.factory.godror.maxSessions` | `1000` | maximum sessions |
| `boost.factory.godror.minSessions` | `1` | minimum sessions |
| `boost.factory.godror.sessionIncrement` | `1` | session increment |
| `boost.factory.godror.maxSessionsPerShard` | `0` | maximum sessions per shard |
| `boost.factory.godror.ping` | `true` | pings the database while building the `*sql.DB`; `false` skips it (see [Ping](#ping)) |
| `boost.factory.godror.standaloneConnection` | `false` | `true` opens a standalone connection per `*sql.DB` connection instead of using the godror session pool (see [Session pool](#session-pool)) |
| `boost.factory.godror.maxOpenConns` | `0` | `db.SetMaxOpenConns`; `0` is unlimited |
| `boost.factory.godror.maxIdleConns` | `100` | `db.SetMaxIdleConns` |
| `boost.factory.godror.connMaxIdleTime` | `5m` | `db.SetConnMaxIdleTime`; `0` keeps idle connections forever |

`maxOpenConns`, `maxIdleConns` and `connMaxIdleTime` replace, for this
factory, the same keys of `database/sql` under `boost.factory.sql`.

### Session pool

By default the factory uses the godror session pool
(`StandaloneConnection=false`), so `maxSessions`, `minSessions`,
`sessionIncrement` and `waitTimeout` take effect. godror creates standalone
connections one at a time behind a global lock: with
`standaloneConnection=true` and many concurrent queries, every new connection
waits for that lock.

`*sql.DB` keeps up to `maxIdleConns` idle connections (`database/sql`
defaults to 2, which closes connections after use under any real
concurrency) and closes the ones idle for more than `connMaxIdleTime`, so a
connection killed by a network drop is not reused forever
(`ORA-03113` / `DPI-1080: connection was closed`).

```
BOOST_FACTORY_GODROR_CLIENTS_GOLD_MAX__OPEN__CONNS=50
BOOST_FACTORY_GODROR_CLIENTS_GOLD_CONN__MAX__IDLE__TIME=2m
```

### Ping

By default `NewDB*` pings the database and returns its error, so a database
that is down or a wrong password fails the build of the `*sql.DB`. With
`ping=false` it does not ping: the pool is lazy, so the first connection,
and its error, happen on the first query (or `db.PingContext`).

In a builder app the `*sql.DB` is built while the app boots, so a failed ping
stops the boot before a `@Job` or handler runs. Set `ping=false` when the app
must handle that error itself (for example, to send an alert):

```
BOOST_FACTORY_GODROR_CLIENTS_GOLD_PING=false
```

The key works on the root and under `clients.<name>`, like every other key.
