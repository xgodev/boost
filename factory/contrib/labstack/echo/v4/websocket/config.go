package websocket

import "github.com/xgodev/boost/wrapper/config"

const (
	root           = "boost.factory.echo.websocket"
	originPatterns = ".originPatterns"
	compression    = ".compression"
)

func init() {
	ConfigAdd(root)
}

// ConfigAdd registers the websocket keys under path.
func ConfigAdd(path string) {
	config.Add(path+originPatterns, []string{}, "host patterns of other origins allowed to open a WebSocket (e.g. *.example.com); the server's own origin is always allowed")
	config.Add(path+compression, false, "compress messages (permessage-deflate) when the client offers it")
}
