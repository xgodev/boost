package leaderelection

import (
	"time"

	"github.com/xgodev/boost"
	"github.com/xgodev/boost/wrapper/config"
)

// Options configures the Lease election.
type Options struct {
	Namespace     string
	Name          string
	LeaseDuration time.Duration
	RenewDeadline time.Duration
	RetryPeriod   time.Duration
}

// NewOptions returns options from the default config path.
func NewOptions() (*Options, error) {
	return withDefaults(config.NewOptionsWithPath[Options](root))
}

// NewOptionsWithPath returns options from path, falling back to the root defaults.
func NewOptionsWithPath(path string) (*Options, error) {
	return withDefaults(config.NewOptionsWithPath[Options](root, path))
}

func withDefaults(o *Options, err error) (*Options, error) {
	if err != nil {
		return nil, err
	}
	if o.Name == "" {
		o.Name = boost.ApplicationName()
	}
	return o, nil
}
