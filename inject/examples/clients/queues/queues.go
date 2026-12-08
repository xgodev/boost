// Package queues reads Pub/Sub subscription metrics from Cloud Monitoring
// through the "queues" client.
package queues

import (
	"context"
	"fmt"
	"time"

	monitoring "cloud.google.com/go/monitoring/apiv3/v2"
	"cloud.google.com/go/monitoring/apiv3/v2/monitoringpb"
	"google.golang.org/api/iterator"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// BacklogMetric is the number of unacked messages of a subscription.
const BacklogMetric = "pubsub.googleapis.com/subscription/num_undelivered_messages"

// Metrics reads subscription metrics.
type Metrics struct {
	client *monitoring.MetricClient
}

// NewMetrics provides the metrics reader on the queues client, which inject
// builds with the log plugin.
// @Provide(index=0)
// @Inject(index=0, name=queues, plugins=[log])
func NewMetrics(client *monitoring.MetricClient) *Metrics {
	return &Metrics{client: client}
}

// Backlog returns the latest number of unacked messages of subscription in
// project, over the last five minutes.
func (m *Metrics) Backlog(ctx context.Context, project, subscription string) (int64, error) {
	now := time.Now()
	it := m.client.ListTimeSeries(ctx, &monitoringpb.ListTimeSeriesRequest{
		Name: "projects/" + project,
		Filter: fmt.Sprintf(`metric.type = %q AND resource.labels.subscription_id = %q`,
			BacklogMetric, subscription),
		Interval: &monitoringpb.TimeInterval{
			StartTime: timestamppb.New(now.Add(-5 * time.Minute)),
			EndTime:   timestamppb.New(now),
		},
		View: monitoringpb.ListTimeSeriesRequest_FULL,
	})
	series, err := it.Next()
	if err == iterator.Done {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if len(series.GetPoints()) == 0 {
		return 0, nil
	}
	return series.GetPoints()[0].GetValue().GetInt64Value(), nil
}
