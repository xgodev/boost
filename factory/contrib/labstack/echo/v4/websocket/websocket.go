// Package websocket serves WebSocket routes on a boost echo server, behind
// its login chain (plugins/extra/auth): the handshake is authenticated like
// any request (the session cookie, a bearer token, an api key), the handler
// finds the caller in the context (model/identity), and a handshake no
// method accepts is closed with 4401, since a browser cannot read the status
// of a refused upgrade.
package websocket

import (
	"context"

	"github.com/coder/websocket"
	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth"
	"github.com/xgodev/boost/wrapper/log"
)

// CloseUnauthorized closes a socket whose handshake the login chain refused.
const CloseUnauthorized websocket.StatusCode = 4401

// Handler serves one WebSocket connection; ctx carries the caller's
// identity and ends when the client goes away. The socket is closed when it
// returns: normally on nil, with 1011 on an error.
type Handler func(ctx context.Context, conn *websocket.Conn) error

// Handle serves h on GET path of server, with the options from config.
func Handle(server *echo.Server, path string, h Handler) error {
	o, err := NewOptions()
	if err != nil {
		return err
	}
	HandleWithOptions(server, path, h, o)
	return nil
}

// HandleWithOptions serves h on GET path of server.
func HandleWithOptions(server *echo.Server, path string, h Handler, o *Options) {
	auth.WebSocketRoute(server, path)
	server.GET(path, func(c e.Context) error {
		accept := &websocket.AcceptOptions{OriginPatterns: o.OriginPatterns, CompressionMode: websocket.CompressionDisabled}
		if o.Compression {
			accept.CompressionMode = websocket.CompressionContextTakeover
		}
		conn, err := websocket.Accept(c.Response(), c.Request(), accept)
		if err != nil {
			return nil // Accept has answered the handshake
		}
		ctx := c.Request().Context()
		logger := log.FromContext(ctx)
		if auth.Refused(ctx) {
			logger.Debugf("websocket %s refused: not logged in", path)
			_ = conn.Close(CloseUnauthorized, "unauthorized") // intentional: the client may be gone
			return nil
		}
		if err := h(ctx, conn); err != nil {
			logger.Errorf("websocket %s: %v", path, err)
			_ = conn.Close(websocket.StatusInternalError, "internal error") // intentional: the client may be gone
			return nil
		}
		_ = conn.Close(websocket.StatusNormalClosure, "") // intentional: the client may be gone
		return nil
	})
}
