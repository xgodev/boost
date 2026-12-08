package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"cloud.google.com/go/bigtable"
	"cloud.google.com/go/bigtable/bttest"
	"cloud.google.com/go/monitoring/apiv3/v2/monitoringpb"
	"cloud.google.com/go/pubsub/pstest"
	natsserver "github.com/nats-io/nats-server/v2/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost"
	"github.com/xgodev/boost/inject"
	"github.com/xgodev/boost/inject/examples/clients/catalog"
	"github.com/xgodev/boost/inject/examples/clients/events"
	"github.com/xgodev/boost/inject/examples/clients/gen"
	"github.com/xgodev/boost/inject/examples/clients/history"
	"github.com/xgodev/boost/inject/examples/clients/ledger"
	"github.com/xgodev/boost/inject/examples/clients/orders"
	"github.com/xgodev/boost/inject/examples/clients/queues"
	"github.com/xgodev/boost/inject/examples/clients/store"
	"go.uber.org/fx"
	"google.golang.org/grpc"
)

// TestGeneratedModulesStartAndStopTheClients boots the app against an
// embedded NATS server, the Pub/Sub fake, a fake CQL node, reached by both
// gocql drivers, the in-process Bigtable emulator and a fake BigQuery REST
// API: each client works after start and is closed after stop.
func TestGeneratedModulesStartAndStopTheClients(t *testing.T) {
	opts := natsserver.DefaultTestOptions
	opts.Port = -1
	nats := natsserver.RunServer(&opts)
	defer nats.Shutdown()

	ps := pstest.NewServer()
	defer ps.Close()

	t.Setenv("BOOST_FACTORY_NATS_CLIENTS_EVENTS_URL", nats.ClientURL())
	t.Setenv("PUBSUB_EMULATOR_HOST", ps.Addr)
	t.Setenv("BOOST_FACTORY_GCP_PUBSUB_CLIENTS_ORDERS_API__OPTIONS_PROJECT__ID", "example")
	cqlPort := strconv.Itoa(startCQLNode(t))
	t.Setenv("BOOST_FACTORY_GOCQL_CLIENTS_STORE_PORT", cqlPort)
	t.Setenv("BOOST_FACTORY_GOCQL_CLIENTS_LEDGER_PORT", cqlPort)
	startBigtable(t, "example", "catalog")
	t.Setenv("BOOST_FACTORY_BIGTABLE_CLIENTS_CATALOG_PROJECT", "example")
	t.Setenv("BOOST_FACTORY_BIGTABLE_CLIENTS_CATALOG_INSTANCE", "catalog")
	bq := startBigQuery(t, "example")
	t.Setenv("BOOST_FACTORY_GCP_BIGQUERY_CLIENTS_HISTORY_API__OPTIONS_PROJECT__ID", "example")
	t.Setenv("BOOST_FACTORY_GCP_BIGQUERY_CLIENTS_HISTORY_API__OPTIONS_USE__EMULATOR", "true")
	t.Setenv("BOOST_FACTORY_GCP_BIGQUERY_CLIENTS_HISTORY_API__OPTIONS_EMULATOR__HOST", bq.URL+"/bigquery/v2/")
	mon := startMonitoring(t)
	t.Setenv("BOOST_FACTORY_GCP_MONITORING_CLIENTS_QUEUES_API__OPTIONS_USE__EMULATOR", "true")
	t.Setenv("BOOST_FACTORY_GCP_MONITORING_CLIENTS_QUEUES_API__OPTIONS_EMULATOR__HOST", mon.addr)
	boost.Start() // loads the config keys the generated modules registered

	ctx := context.Background()
	var publisher *events.Publisher
	var topics *orders.Topics
	var cluster *store.Cluster
	var ledgerCluster *ledger.Cluster
	var prices *catalog.Prices
	var sales *history.Reader
	var metrics *queues.Metrics
	app := fx.New(gen.Module(), fx.Populate(&publisher, &topics, &cluster, &ledgerCluster, &prices, &sales, &metrics), fx.NopLogger)
	require.NoError(t, app.Err())
	require.NoError(t, app.Start(ctx))

	require.NoError(t, publisher.Publish("orders.created", []byte("42")))
	require.NoError(t, topics.Create(ctx, "orders"))
	version, err := cluster.Version()
	require.NoError(t, err)
	assert.Equal(t, cqlReleaseVersion, version)
	version, err = ledgerCluster.Version()
	require.NoError(t, err)
	assert.Equal(t, cqlReleaseVersion, version)
	require.NoError(t, prices.Set(ctx, "sku-1", "9.90"))
	price, err := prices.Get(ctx, "sku-1")
	require.NoError(t, err)
	assert.Equal(t, "9.90", price)
	name, err := sales.Name(ctx)
	require.NoError(t, err)
	assert.Equal(t, "Sales history", name)
	backlog, err := metrics.Backlog(ctx, "example", "orders")
	require.NoError(t, err)
	assert.Equal(t, int64(7), backlog)
	assert.Equal(t, "projects/example", mon.name, "the request names the project read")
	assert.Contains(t, mon.filter, queues.BacklogMetric)

	require.NoError(t, app.Stop(ctx))

	assert.True(t, publisher.Closed(), "the NATS connection is closed on stop")
	assert.Error(t, topics.Create(ctx, "after-stop"), "the Pub/Sub client is closed on stop")
	assert.True(t, cluster.Closed(), "the gocql session is closed on stop")
	assert.True(t, ledgerCluster.Closed(), "the gocql v2 session is closed on stop")
	_, err = prices.Get(ctx, "sku-1")
	assert.Error(t, err, "the Bigtable client is closed on stop")
	_, err = metrics.Backlog(ctx, "example", "orders")
	assert.Error(t, err, "the Cloud Monitoring client is closed on stop")
}

// startBigtable starts the in-process Bigtable emulator (bttest), points the
// SDK at it through BIGTABLE_EMULATOR_HOST and creates the prices table in
// project and instance.
func startBigtable(t *testing.T, project, instance string) {
	t.Helper()
	srv, err := bttest.NewServer("localhost:0")
	require.NoError(t, err)
	t.Cleanup(srv.Close)
	t.Setenv("BIGTABLE_EMULATOR_HOST", srv.Addr)

	ctx := context.Background()
	admin, err := bigtable.NewAdminClient(ctx, project, instance)
	require.NoError(t, err)
	defer func() { _ = admin.Close() }()
	require.NoError(t, admin.CreateTable(ctx, catalog.Table))
	require.NoError(t, admin.CreateColumnFamily(ctx, catalog.Table, catalog.Family))
}

// startBigQuery starts a fake of the BigQuery REST API that knows only the
// sales dataset of project.
func startBigQuery(t *testing.T, project string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /bigquery/v2/projects/"+project+"/datasets/"+history.Dataset, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"datasetReference":{"projectId":%q,"datasetId":%q},"friendlyName":"Sales history"}`, project, history.Dataset)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// TestGeneratedCodeIsUpToDate fails when gen/ differs from what the
// generator produces for the annotations in this example. Run go generate.
func TestGeneratedCodeIsUpToDate(t *testing.T) {
	ctx := context.Background()

	modulePath, moduleDir, err := inject.FindModule(".")
	require.NoError(t, err)

	entries, err := inject.CollectEntries(".")
	require.NoError(t, err)

	g, err := inject.NewGraphFromEntries(ctx, entries)
	require.NoError(t, err)

	out, err := filepath.Abs("gen")
	require.NoError(t, err)

	files, err := inject.NewGenerator(g, inject.GeneratorOptions{
		ModulePath: modulePath,
		ModuleDir:  moduleDir,
		OutputDir:  out,
	}).Render(ctx)
	require.NoError(t, err)

	onDisk := map[string]string{}
	require.NoError(t, filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(out, p)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(p)
		onDisk[filepath.ToSlash(rel)] = string(content)
		return err
	}))

	const hint = "gen/ is stale: run go generate ./inject/examples/clients"
	for name, src := range files {
		assert.Equal(t, string(src), onDisk[name], "%s: %s", name, hint)
		delete(onDisk, name)
	}
	assert.Empty(t, onDisk, "files not produced by the generator: %s", hint)
}

// fakeMonitoring is a Cloud Monitoring metric service that answers every
// ListTimeSeries with one point of value 7 and keeps what it was asked.
type fakeMonitoring struct {
	monitoringpb.UnimplementedMetricServiceServer
	addr         string
	name, filter string
}

func (f *fakeMonitoring) ListTimeSeries(_ context.Context, req *monitoringpb.ListTimeSeriesRequest) (*monitoringpb.ListTimeSeriesResponse, error) {
	f.name, f.filter = req.GetName(), req.GetFilter()
	return &monitoringpb.ListTimeSeriesResponse{TimeSeries: []*monitoringpb.TimeSeries{{
		Points: []*monitoringpb.Point{{Value: &monitoringpb.TypedValue{Value: &monitoringpb.TypedValue_Int64Value{Int64Value: 7}}}},
	}}}, nil
}

// startMonitoring starts the fake Cloud Monitoring gRPC API on a local port.
func startMonitoring(t *testing.T) *fakeMonitoring {
	t.Helper()
	lis, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	fake := &fakeMonitoring{addr: lis.Addr().String()}
	monitoringpb.RegisterMetricServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return fake
}
