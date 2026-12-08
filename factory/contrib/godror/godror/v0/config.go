package godror

import (
	"github.com/xgodev/boost/wrapper/config"
	"time"
)

const (
	root                 = "boost.factory.godror"
	connectString        = ".connectString"
	pu                   = ".username"
	pp                   = ".password"
	maxLifetime          = ".maxLifetime"
	sessionTimeout       = ".sessionTimeout"
	waitTimeout          = ".waitTimeout"
	maxSessions          = ".maxSessions"
	minSessions          = ".minSessions"
	maxSessionsPerShard  = ".maxSessionsPerShard"
	sessionIncrement     = ".sessionIncrement"
	ping                 = ".ping"
	standaloneConnection = ".standaloneConnection"
	maxOpenConns         = ".maxOpenConns"
	maxIdleConns         = ".maxIdleConns"
	connMaxIdleTime      = ".connMaxIdleTime"
	PluginsRoot          = root + ".plugins"
)

func init() {
	ConfigAdd(root)
}

func ConfigAdd(path string) {
	config.Add(path+connectString, "localhost:1521/database?connect_timeout=2", "sets database connection string")
	config.Add(path+pu, "", "sets database username")
	config.Add(path+pp, "", "sets database password")
	config.Add(path+maxLifetime, 1*time.Hour, "sets the maximum amount of time a connection may be reused. If d <= 0, connections are reused forever")
	config.Add(path+sessionTimeout, 5*time.Minute, "sets the session timeout")
	config.Add(path+waitTimeout, 30*time.Second, "sets the wait timeout")
	config.Add(path+maxSessions, 1000, "sets the maximum sessions to the database")
	config.Add(path+minSessions, 1, "sets the minimum sessions to the database")
	config.Add(path+sessionIncrement, 1, "sets the session increment")
	config.Add(path+maxSessionsPerShard, 0, "sets the max sessions per shard")
	config.Add(path+ping, true, "pings the database while building the *sql.DB; false defers the first connection (and its error) to the first query")
	config.Add(path+standaloneConnection, false, "uses a standalone connection per *sql.DB connection instead of the godror session pool")
	config.Add(path+maxOpenConns, 0, "sets the maximum number of open connections of the *sql.DB; 0 is unlimited")
	config.Add(path+maxIdleConns, 100, "sets the maximum number of idle connections kept by the *sql.DB")
	config.Add(path+connMaxIdleTime, 5*time.Minute, "sets the maximum time a connection may stay idle before the *sql.DB closes it; 0 keeps it forever")
}
