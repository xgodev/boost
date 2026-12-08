package godror

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestOptionsPoolDefaults(t *testing.T) {
	o, err := NewOptions()
	if err != nil {
		t.Fatalf("NewOptions() error = %v", err)
	}
	if o.StandaloneConnection {
		t.Error("StandaloneConnection = true, want false (godror session pool by default)")
	}
	if o.MaxOpenConns != 0 {
		t.Errorf("MaxOpenConns = %d, want 0 (unlimited)", o.MaxOpenConns)
	}
	if o.MaxIdleConns != 100 {
		t.Errorf("MaxIdleConns = %d, want 100", o.MaxIdleConns)
	}
	if o.ConnMaxIdleTime != 5*time.Minute {
		t.Errorf("ConnMaxIdleTime = %v, want 5m", o.ConnMaxIdleTime)
	}
}

func TestConnectionParamsUsesTheSessionPoolByDefault(t *testing.T) {
	p := connectionParams(&Options{})
	if !p.StandaloneConnection.Valid || p.StandaloneConnection.Bool {
		t.Fatalf("StandaloneConnection = %+v, want {Valid:true Bool:false}", p.StandaloneConnection)
	}
}

func TestConnectionParamsStandaloneConnectionOption(t *testing.T) {
	p := connectionParams(&Options{StandaloneConnection: true})
	if !p.StandaloneConnection.Valid || !p.StandaloneConnection.Bool {
		t.Fatalf("StandaloneConnection = %+v, want {Valid:true Bool:true}", p.StandaloneConnection)
	}
}

func TestSQLOptionsAppliesThePoolOptions(t *testing.T) {
	s, err := sqlOptions(&Options{MaxOpenConns: 7, MaxIdleConns: 3, ConnMaxIdleTime: 42 * time.Second, Ping: false})
	if err != nil {
		t.Fatalf("sqlOptions() error = %v", err)
	}
	if s.MaxOpenConns != 7 {
		t.Errorf("MaxOpenConns = %d, want 7", s.MaxOpenConns)
	}
	if s.MaxIdletime != 3 {
		t.Errorf("MaxIdleConns = %d, want 3", s.MaxIdletime)
	}
	if s.ConnMaxIdletime != 42*time.Second {
		t.Errorf("ConnMaxIdleTime = %v, want 42s", s.ConnMaxIdletime)
	}
	if !s.SkipPing {
		t.Error("SkipPing = false, want true with ping=false")
	}
}

func TestNewDBWithConfigPathAppliesThePoolOptions(t *testing.T) {
	loadClient(t, root+".clients.pool", map[string]string{
		"BOOST_FACTORY_GODROR_CLIENTS_POOL_CONNECT__STRING":        fmt.Sprintf("127.0.0.1:%d/db?connect_timeout=2", closedPort(t)),
		"BOOST_FACTORY_GODROR_CLIENTS_POOL_PING":                   "false",
		"BOOST_FACTORY_GODROR_CLIENTS_POOL_STANDALONE__CONNECTION": "true",
		"BOOST_FACTORY_GODROR_CLIENTS_POOL_MAX__OPEN__CONNS":       "9",
		"BOOST_FACTORY_GODROR_CLIENTS_POOL_MAX__IDLE__CONNS":       "4",
		"BOOST_FACTORY_GODROR_CLIENTS_POOL_CONN__MAX__IDLE__TIME":  "30s",
	})

	o, err := NewOptionsWithPath(root + ".clients.pool")
	if err != nil {
		t.Fatalf("NewOptionsWithPath() error = %v", err)
	}
	if !o.StandaloneConnection || o.MaxOpenConns != 9 || o.MaxIdleConns != 4 || o.ConnMaxIdleTime != 30*time.Second {
		t.Fatalf("options = %+v, want standaloneConnection=true maxOpenConns=9 maxIdleConns=4 connMaxIdleTime=30s", o)
	}

	db, err := NewDBWithOptions(context.Background(), o)
	if err != nil {
		t.Fatalf("NewDBWithOptions() error = %v", err)
	}
	defer db.Close()

	if got := db.Stats().MaxOpenConnections; got != 9 {
		t.Errorf("db.Stats().MaxOpenConnections = %d, want 9", got)
	}
}
