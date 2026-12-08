package monitoring

import (
	"context"
	"sync"

	gmonitoring "cloud.google.com/go/monitoring/apiv3/v2"
	"github.com/xgodev/boost/factory/contrib/cloud.google.com/monitoring/v1"
	clientgrpc "github.com/xgodev/boost/factory/contrib/google.golang.org/grpc/v1/client"
	contextfx "github.com/xgodev/boost/fx/modules/core/context"
	"go.uber.org/fx"
)

var once sync.Once

type params struct {
	fx.In
	Lifecycle fx.Lifecycle
	Plugins   []clientgrpc.Plugin `optional:"true"`
}

// Module provides the Cloud Monitoring *MetricClient of
// boost.factory.gcp.monitoring and closes it when the app stops.
func Module() fx.Option {
	options := fx.Options()

	once.Do(func() {
		options = fx.Options(
			contextfx.Module(),
			fx.Provide(func(ctx context.Context, p params) (*gmonitoring.MetricClient, error) {
				client, err := monitoring.NewClient(ctx, p.Plugins...)
				if err != nil {
					return nil, err
				}
				p.Lifecycle.Append(fx.StopHook(client.Close))
				return client, nil
			}),
		)
	})

	return options
}
