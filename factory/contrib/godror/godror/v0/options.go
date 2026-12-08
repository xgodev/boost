package godror

import (
	"github.com/xgodev/boost/wrapper/config"
	"time"
)

// Options represents a godror options.
type Options struct {
	ConnectString string
	Username      string
	// Ping pings the database while building the *sql.DB. False skips it:
	// sql.Open is lazy, so a connection error shows up on the first query.
	Ping                bool
	Password            string
	MaxLifetime         time.Duration
	SessionTimeout      time.Duration
	WaitTimeout         time.Duration
	MaxSessions         int
	SessionIncrement    int
	MinSessions         int
	MaxSessionsPerShard int
	// StandaloneConnection opens a standalone connection per *sql.DB
	// connection instead of using the godror session pool (default false).
	StandaloneConnection bool
	// MaxOpenConns, MaxIdleConns and ConnMaxIdleTime are applied on the
	// returned *sql.DB (SetMaxOpenConns, SetMaxIdleConns, SetConnMaxIdleTime).
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxIdleTime time.Duration
}

// NewOptions returns options from config file or environment vars.
func NewOptions() (*Options, error) {
	return config.NewOptionsWithPath[Options](root)
}

// NewOptionsWithPath unmarshals a given key path into options and returns it.
func NewOptionsWithPath(path string) (opts *Options, err error) {
	return config.NewOptionsWithPath[Options](root, path)
}
