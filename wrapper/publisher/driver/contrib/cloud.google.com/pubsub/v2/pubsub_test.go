package pubsub

import (
	"context"
	"testing"
	"time"

	"cloud.google.com/go/pubsub/v2"
	"cloud.google.com/go/pubsub/v2/apiv1/pubsubpb"
	"cloud.google.com/go/pubsub/v2/pstest"
	v2 "github.com/cloudevents/sdk-go/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const topicID = "orders"

// newOrderedPublisher returns a publisher with OrderingKey on, talking to a
// fake Pub/Sub server that already has the topic.
func newOrderedPublisher(t *testing.T) (*client, *pstest.Server) {
	t.Helper()
	srv := pstest.NewServer()
	t.Cleanup(func() { _ = srv.Close() })
	t.Setenv("PUBSUB_EMULATOR_HOST", srv.Addr)

	ctx := context.Background()
	c, err := pubsub.NewClient(ctx, "local")
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	_, err = c.TopicAdminClient.CreateTopic(ctx, &pubsubpb.Topic{Name: "projects/local/topics/" + topicID})
	require.NoError(t, err)

	opts := &Options{
		OrderingKey:    true,
		Settings:       pubsub.DefaultPublishSettings,
		PublishTimeout: 5 * time.Second,
	}
	p := NewWithOptions(ctx, c, opts).(*client)
	t.Cleanup(p.Close)
	return p, srv
}

func orderedEvent(id string) *v2.Event {
	e := v2.NewEvent()
	e.SetID(id)
	e.SetSource("/orders")
	e.SetType("order.created")
	e.SetSubject(topicID)
	e.SetExtension("key", "bucket-1")
	_ = e.SetData(v2.ApplicationJSON, map[string]string{"id": id})
	return &e
}

// rejected is a non-retryable error, so the Pub/Sub client gives up on the
// first try and pauses the ordering key.
var rejected = status.Error(codes.InvalidArgument, "rejected")

var accepted = &pubsubpb.PublishResponse{MessageIds: []string{"m1"}}

func TestPublish_OrderedMessageIsPublished(t *testing.T) {
	p, srv := newOrderedPublisher(t)

	out, err := p.Publish(context.Background(), []*v2.Event{orderedEvent("1")})
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.NoError(t, out[0].Error)

	msgs := srv.Messages()
	require.Len(t, msgs, 1)
	require.Equal(t, "bucket-1", msgs[0].OrderingKey)
}

func TestPublish_OrderedMessageIsRetriedAfterTransientError(t *testing.T) {
	p, srv := newOrderedPublisher(t)
	srv.SetAutoPublishResponse(false)
	srv.AddPublishResponse(nil, rejected)
	srv.AddPublishResponse(accepted, nil)

	out, err := p.Publish(context.Background(), []*v2.Event{orderedEvent("1")})
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.NoError(t, out[0].Error)
}

func TestPublish_OrderingKeyIsResumedAfterFinalError(t *testing.T) {
	p, srv := newOrderedPublisher(t)
	srv.SetAutoPublishResponse(false)
	for i := 0; i < 5; i++ {
		srv.AddPublishResponse(nil, rejected)
	}
	srv.AddPublishResponse(accepted, nil)

	out, err := p.Publish(context.Background(), []*v2.Event{orderedEvent("1")})
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Error(t, out[0].Error)

	out, err = p.Publish(context.Background(), []*v2.Event{orderedEvent("2")})
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.NoError(t, out[0].Error)
}
