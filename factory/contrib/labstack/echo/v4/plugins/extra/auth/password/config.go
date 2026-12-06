package password

import (
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/wrapper/config"
)

const (
	root      = echo.PluginsRoot + ".password"
	enabled   = ".enabled"
	users     = ".users"
	file      = ".file"
	basic     = ".basic"
	form      = ".form"
	skipPaths = ".skipPaths"
)

func init() {
	ConfigAdd(root)
}

// ConfigAdd registers the password plugin keys under path.
func ConfigAdd(path string) {
	config.Add(path+enabled, false, "enable/disable login by email and password of local users")
	config.Add(path+users, []string{}, "local users as <email>:<hash>, the hash made by password.Hash")
	config.Add(path+file, "", "file (a mounted secret) with one <email>:<hash> per line, added to users")
	config.Add(path+basic, true, "accept HTTP Basic credentials, for APIs and scripts")
	config.Add(path+form, true, "serve the browser form login POST /auth/password, which needs the session key")
	config.Add(path+skipPaths, []string{"/health", "/ready", "/live"}, "request paths that need no login")
}
