package godror

import (
	"context"
	"database/sql"

	"github.com/godror/godror"
	sqll "github.com/xgodev/boost/factory/core/database/sql"
	"github.com/xgodev/boost/factory/core/time"
	"github.com/xgodev/boost/wrapper/log"
)

// NewDBWithConfigPath returns a new sql DB with options from config path.
func NewDBWithConfigPath(ctx context.Context, path string, plugins ...sqll.Plugin) (*sql.DB, error) {
	opts, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewDBWithOptions(ctx, opts, plugins...)
}

// connectionParams builds the godror connection params from the options.
// It uses the godror session pool unless StandaloneConnection is set: a
// standalone connection is created one at a time behind a global lock in
// godror, which serializes every new connection under concurrency.
func connectionParams(o *Options) godror.ConnectionParams {
	var params godror.ConnectionParams
	params.ConnectString = o.ConnectString
	if o.Username != "" && o.Password != "" {
		params.Username, params.Password = o.Username, godror.NewPassword(o.Password)
	}
	params.SessionTimeout = o.SessionTimeout
	params.MaxLifeTime = o.MaxLifetime
	params.MaxSessions = o.MaxSessions
	params.MinSessions = o.MinSessions
	params.MaxSessionsPerShard = o.MaxSessionsPerShard
	params.Timezone = time.Location()
	params.WaitTimeout = o.WaitTimeout
	params.SessionIncrement = o.SessionIncrement
	params.StandaloneConnection = sql.NullBool{Valid: true, Bool: o.StandaloneConnection}
	return params
}

// sqlOptions returns the database/sql options with the pool options of the
// godror factory (maxOpenConns, maxIdleConns, connMaxIdleTime and ping).
func sqlOptions(o *Options) (*sqll.Options, error) {
	sqlOpts, err := sqll.NewOptions()
	if err != nil {
		return nil, err
	}
	sqlOpts.MaxOpenConns = o.MaxOpenConns
	sqlOpts.MaxIdletime = o.MaxIdleConns
	sqlOpts.ConnMaxIdletime = o.ConnMaxIdleTime
	sqlOpts.SkipPing = !o.Ping
	return sqlOpts, nil
}

// NewDBWithOptions returns a new sql DB with options.
func NewDBWithOptions(ctx context.Context, o *Options, plugins ...sqll.Plugin) (db *sql.DB, err error) {

	logger := log.FromContext(ctx)

	connector := godror.NewConnector(connectionParams(o))

	sqlOpts, err := sqlOptions(o)
	if err != nil {
		return nil, err
	}

	db, err = sqll.NewDBWithOptions(ctx, connector, sqlOpts, plugins...)
	if err != nil {
		return nil, err
	}

	if !o.Ping {
		logger.Info("Oracle (godror) pool created; ping skipped (ping=false)")
		return db, nil
	}

	logger.Info("Connected to Oracle (godror) server")

	return db, err
}

// NewDB returns a new DB.
func NewDB(ctx context.Context, plugins ...sqll.Plugin) (*sql.DB, error) {

	logger := log.FromContext(ctx)

	o, err := NewOptions()
	if err != nil {
		logger.Fatalf(err.Error())
	}

	return NewDBWithOptions(ctx, o, plugins...)
}
