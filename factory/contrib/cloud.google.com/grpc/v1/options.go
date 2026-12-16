package grpc

import (
	"github.com/xgodev/boost/wrapper/config"
	"time"
)

// Options holds shared gRPC client configuration.
type Options struct {
	TLS struct {
		Enabled bool `config:"enabled"`
		// Deprecated: never applied, and the key is no longer registered.
		CertFile string `config:"certFile"`
		// Deprecated: never applied, and the key is no longer registered.
		KeyFile string `config:"keyFile"`
		// Deprecated: never applied, and the key is no longer registered.
		CAFile             string `config:"caFile"`
		InsecureSkipVerify bool   `config:"insecureSkipVerify"`
	} `config:"tls"`
	// Deprecated: never applied, and the key is no longer registered.
	InitialWindowSize int `config:"initialWindowSize"`
	// Deprecated: never applied, and the key is no longer registered.
	InitialConnWindowSize int `config:"initialConnWindowSize"`
	// Deprecated: never applied, and the key is no longer registered.
	HostOverwrite string `config:"hostOverwrite"`
	// Deprecated: never applied, and the connectParams.backoff.* keys are no
	// longer registered.
	Backoff struct {
		BaseDelay  time.Duration `config:"baseDelay"`
		Multiplier float64       `config:"multiplier"`
		Jitter     float64       `config:"jitter"`
		MaxDelay   time.Duration `config:"maxDelay"`
	} `config:"backoff"`
	// Deprecated: never applied, and the connectParams.minConnectTimeout key
	// is no longer registered.
	MinConnectTimeout time.Duration `config:"minConnectTimeout"`
	// Deprecated: never applied, and the keepalive.* keys are no longer
	// registered. The SDK clients set their own keepalive.
	Keepalive struct {
		Time                time.Duration `config:"time"`
		Timeout             time.Duration `config:"timeout"`
		PermitWithoutStream bool          `config:"permitWithoutStream"`
	} `config:"keepalive"`
}

// NewOptionsWithPath loads Options from the specified config root.
func NewOptionsWithPath(path string) (*Options, error) {
	return config.NewOptionsWithPath[Options](path)
}
