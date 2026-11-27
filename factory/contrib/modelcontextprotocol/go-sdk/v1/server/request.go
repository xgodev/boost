package server

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// requestPathHeader carries the HTTP request path to the tools. The go-sdk
// runs a tool on the session's context, not the request's, and hands it only
// the request headers (mcp.RequestExtra.Header), so Handler records the path
// there, overwriting any value the client sent.
const requestPathHeader = "X-Boost-Mcp-Request-Path"

// RequestPath returns the URL path of the HTTP request that carried req
// (e.g. "/mcp/sales" when Handler is mounted on "/mcp/"), so one server can
// serve several routes and each tool knows which one was called. It is empty
// over STDIO.
func RequestPath(req mcp.Request) string {
	if req == nil {
		return ""
	}
	extra := req.GetExtra()
	if extra == nil || extra.Header == nil {
		return ""
	}
	return extra.Header.Get(requestPathHeader)
}

// withRequestPath records r.URL.Path for RequestPath on a copy of the request.
func withRequestPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r2 := r.WithContext(r.Context())
		r2.Header = r.Header.Clone()
		if r2.Header == nil {
			r2.Header = http.Header{}
		}
		r2.Header.Set(requestPathHeader, r.URL.Path)
		next.ServeHTTP(w, r2)
	})
}
