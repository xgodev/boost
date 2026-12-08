// Package watcher serves the WebSocket /stocks/watch.
package watcher

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/coder/websocket"
	"github.com/xgodev/boost/examples/stock/internal/pkg/domain/service/stock/finder"
	"github.com/xgodev/boost/examples/stock/internal/pkg/server/rest/model"
)

// Handler answers the stock of each sku a client sends on a socket.
type Handler struct {
	svc finder.Service
}

// New provides the handler to the generated rest door.
// @Provide(index=0)
func New(svc finder.Service) *Handler {
	return &Handler{svc: svc}
}

// failure is the answer to a sku the finder refused.
type failure struct {
	Sku     string `json:"sku"`
	Message string `json:"message"`
}

// Watch reads a sku per text message (spaces around it trimmed) and answers its stock as JSON, until
// the client closes the socket. Behind a login method of the rest server,
// only a logged-in client opens it.
// @WebSocket(path=/stocks/watch)
func (h *Handler) Watch(ctx context.Context, conn *websocket.Conn) error {
	for {
		_, msg, err := conn.Read(ctx)
		if err != nil {
			return nil // the client closed the socket
		}
		sku := strings.TrimSpace(string(msg)) // a terminal client sends the line break
		var answer any
		if s, err := h.svc.Find(ctx, sku); err != nil {
			answer = failure{Sku: sku, Message: err.Error()}
		} else {
			answer = model.FromEntity(s)
		}
		body, _ := json.Marshal(answer) // intentional: both answers are plain structs of strings and ints
		if err := conn.Write(ctx, websocket.MessageText, body); err != nil {
			return err
		}
	}
}
