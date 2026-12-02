// Package history reads the sales history kept in BigQuery through the
// "history" client.
package history

import (
	"context"

	"cloud.google.com/go/bigquery"
)

// Dataset holds the sales history tables.
const Dataset = "sales"

// Reader reads the sales history.
type Reader struct {
	client *bigquery.Client
}

// NewReader provides the reader on the history client, which inject builds
// with the log plugin.
// @Provide(index=0)
// @Inject(index=0, name=history, plugins=[log])
func NewReader(client *bigquery.Client) *Reader {
	return &Reader{client: client}
}

// Name returns the friendly name of the sales dataset.
func (r *Reader) Name(ctx context.Context) (string, error) {
	md, err := r.client.Dataset(Dataset).Metadata(ctx)
	if err != nil {
		return "", err
	}
	return md.Name, nil
}
