package monitoring

import (
	"context"

	monitoring "cloud.google.com/go/monitoring/apiv3/v2"
	apiv1 "github.com/xgodev/boost/factory/contrib/cloud.google.com/api/v0"
	grpcv1 "github.com/xgodev/boost/factory/contrib/cloud.google.com/grpc/v1"
	clientgrpc "github.com/xgodev/boost/factory/contrib/google.golang.org/grpc/v1/client"
	"github.com/xgodev/boost/wrapper/log"
	"google.golang.org/api/option"
)

// NewClient creates a Cloud Monitoring metric client using the default
// configuration.
func NewClient(ctx context.Context, plugins ...clientgrpc.Plugin) (*monitoring.MetricClient, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewClientWithOptions(ctx, o, plugins...)
}

// NewClientWithConfigPath creates a Cloud Monitoring metric client using the
// configuration under path.
func NewClientWithConfigPath(ctx context.Context, path string, plugins ...clientgrpc.Plugin) (*monitoring.MetricClient, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewClientWithOptions(ctx, o, plugins...)
}

// NewClientWithOptions creates a Cloud Monitoring metric client from Options.
// The projectId of apiOptions is the quota project of the requests; the
// project read is the one named by each request (projects/<id>).
func NewClientWithOptions(ctx context.Context, o *Options, plugins ...clientgrpc.Plugin) (*monitoring.MetricClient, error) {
	clientOpts := apiv1.ApplyAPIOptions(ctx, &o.APIOptions)
	for _, dop := range grpcv1.ApplyDialOptions(ctx, &o.GRPCOptions, plugins...) {
		clientOpts = append(clientOpts, option.WithGRPCDialOption(dop))
	}
	if o.APIOptions.ProjectID != "" {
		clientOpts = append(clientOpts, option.WithQuotaProject(o.APIOptions.ProjectID))
	}

	log.FromContext(ctx).Debugf("creating Cloud Monitoring metric client for project %s", o.APIOptions.ProjectID)
	return monitoring.NewMetricClient(ctx, clientOpts...)
}
