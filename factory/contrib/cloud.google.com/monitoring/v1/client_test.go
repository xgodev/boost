package monitoring

import (
	"context"
	"net"
	"testing"

	"cloud.google.com/go/monitoring/apiv3/v2/monitoringpb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost/wrapper/config"
	koanf "github.com/xgodev/boost/wrapper/config/contrib/knadh/koanf/v1"
	"google.golang.org/grpc"
)

type fakeMetrics struct {
	monitoringpb.UnimplementedMetricServiceServer
	name string
}

func (f *fakeMetrics) ListTimeSeries(_ context.Context, req *monitoringpb.ListTimeSeriesRequest) (*monitoringpb.ListTimeSeriesResponse, error) {
	f.name = req.GetName()
	return &monitoringpb.ListTimeSeriesResponse{TimeSeries: []*monitoringpb.TimeSeries{{
		Points: []*monitoringpb.Point{{Value: &monitoringpb.TypedValue{Value: &monitoringpb.TypedValue_Int64Value{Int64Value: 3}}}},
	}}}, nil
}

// TestNewClientWithConfigPath builds a named client from the keys under
// boost.factory.gcp.monitoring.clients.queues and reads a time series from a
// fake Cloud Monitoring API reached through the emulator keys.
func TestNewClientWithConfigPath(t *testing.T) {
	lis, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	fake := &fakeMetrics{}
	monitoringpb.RegisterMetricServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	const path = root + ".clients.queues"
	ConfigAdd(path)
	t.Setenv("BOOST_FACTORY_GCP_MONITORING_CLIENTS_QUEUES_API__OPTIONS_PROJECT__ID", "billing")
	t.Setenv("BOOST_FACTORY_GCP_MONITORING_CLIENTS_QUEUES_API__OPTIONS_USE__EMULATOR", "true")
	t.Setenv("BOOST_FACTORY_GCP_MONITORING_CLIENTS_QUEUES_API__OPTIONS_EMULATOR__HOST", lis.Addr().String())
	config.Set(koanf.New())
	config.Load()

	o, err := NewOptionsWithPath(path)
	require.NoError(t, err)
	assert.Equal(t, "billing", o.APIOptions.ProjectID)

	ctx := context.Background()
	client, err := NewClientWithConfigPath(ctx, path)
	require.NoError(t, err)
	defer func() { _ = client.Close() }()

	series, err := client.ListTimeSeries(ctx, &monitoringpb.ListTimeSeriesRequest{Name: "projects/example"}).Next()
	require.NoError(t, err)
	assert.Equal(t, int64(3), series.GetPoints()[0].GetValue().GetInt64Value())
	assert.Equal(t, "projects/example", fake.name)
}
