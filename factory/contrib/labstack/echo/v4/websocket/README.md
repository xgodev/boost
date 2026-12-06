# websocket — WebSocket routes on echo

Serves a WebSocket route on a boost echo server, with
[`github.com/coder/websocket`](https://github.com/coder/websocket). The
handshake is an ordinary `GET`, so it goes through the server's plugins:
with a [login method](../plugins/extra/auth) on, only a logged-in client
opens the socket, and the handler reads who it is from the context.

## Config

Root `boost.factory.echo.websocket`:

| Key | Default | |
|---|---|---|
| `.originPatterns` | `[]` | host patterns of other origins allowed to open a socket (e.g. `*.example.com`); the server's own origin is always allowed, any other answers `403` |
| `.compression` | `false` | compress messages (permessage-deflate) when the client offers it |

Env var: `BOOST_FACTORY_ECHO_WEBSOCKET_ORIGIN__PATTERNS=app.example.com,*.example.com`.

## Use

```go
err := websocket.Handle(srv, "/chat", func(ctx context.Context, conn *ws.Conn) error {
	id, _ := identity.FromContext(ctx) // who opened the socket
	for {
		typ, msg, err := conn.Read(ctx)
		if err != nil {
			return nil // the client left
		}
		if err := conn.Write(ctx, typ, msg); err != nil {
			return err
		}
	}
})
```

`HandleWithOptions(srv, path, h, o)` takes the options in code. With the
builder, `@WebSocket(path=/chat)` on a method of that signature does the
same ([builder](../../../../../builder#websocket-a-websocket-route-on-echo)).

## Close codes

| Code | When |
|---|---|
| `1000` | the handler returned `nil` |
| `1011` | the handler returned an error (logged) |
| `4401` (`CloseUnauthorized`) | no login method accepted the handshake: a browser cannot read the status of a refused upgrade, so the socket opens and closes at once with this code |
