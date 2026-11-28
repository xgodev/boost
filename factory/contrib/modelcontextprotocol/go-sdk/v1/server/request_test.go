package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type pathOut struct {
	Path string `json:"path"`
}

// headerTransport sends a forged path header on every request.
type headerTransport struct{ base http.RoundTripper }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(requestPathHeader, "/forged")
	return h.base.RoundTrip(r)
}

func TestRequestPath_ToolSeesTheRouteItCameFrom(t *testing.T) {
	ctx := context.Background()
	srv, err := NewServerWithOptions(ctx, httpOptions(0))
	require.NoError(t, err)
	mcp.AddTool(srv.Instance(), &mcp.Tool{Name: "path"},
		func(_ context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, pathOut, error) {
			return nil, pathOut{Path: RequestPath(req)}, nil
		})

	mux := http.NewServeMux()
	mux.Handle("/mcp/", srv.Handler())
	ts := httptest.NewServer(mux)
	defer ts.Close()

	call := func(t *testing.T, endpoint string, client *http.Client) string {
		t.Helper()
		cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil)
		session, err := cli.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: client, MaxRetries: -1}, nil)
		require.NoError(t, err)
		defer session.Close()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "path"})
		require.NoError(t, err)
		require.False(t, res.IsError)
		return res.StructuredContent.(map[string]any)["path"].(string)
	}

	assert.Equal(t, "/mcp/sales", call(t, ts.URL+"/mcp/sales", nil))
	assert.Equal(t, "/mcp/stock", call(t, ts.URL+"/mcp/stock", nil))
	assert.Equal(t, "/mcp/stock", call(t, ts.URL+"/mcp/stock", &http.Client{Transport: headerTransport{http.DefaultTransport}}),
		"a header sent by the client never reaches the tool")
}

func TestRequestPath_EmptyWithoutHTTP(t *testing.T) {
	assert.Empty(t, RequestPath(nil))
	assert.Empty(t, RequestPath(&mcp.CallToolRequest{}))
}
