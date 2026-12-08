package apikey

import (
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/wrapper/config"
)

const (
	root        = echo.PluginsRoot + ".apikey"
	enabled     = ".enabled"
	header      = ".header"
	keys        = ".keys"
	actAsHeader = ".actAsHeader"
	skipPaths   = ".skipPaths"
)

func init() {
	ConfigAdd(root)
}

// ConfigAdd registers the apikey plugin keys under path.
func ConfigAdd(path string) {
	config.Add(path+enabled, false, "enable/disable api key login")
	config.Add(path+header, "X-Api-Key", "request header carrying the api key")
	config.Add(path+keys, []string{}, "accepted keys as <name>:<sha256 of the key in hex>, one per calling system")
	config.Add(path+actAsHeader, "", "request header naming the user the calling system acts for; empty turns it off")
	config.Add(path+skipPaths, []string{"/health", "/ready", "/live"}, "request paths that need no login")
}
