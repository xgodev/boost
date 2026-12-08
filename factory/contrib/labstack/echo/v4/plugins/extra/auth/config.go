package auth

import (
	"time"

	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/wrapper/config"
)

const (
	sessionRoot     = echo.PluginsRoot + ".session"
	sessionName     = ".name"
	sessionKey      = ".key"
	sessionMaxAge   = ".maxAge"
	sessionSecure   = ".secure"
	sessionRedirect = ".redirect"
)

func init() {
	SessionConfigAdd(sessionRoot)
}

// SessionConfigAdd registers the browser session keys under path.
func SessionConfigAdd(path string) {
	config.Add(path+sessionName, "boost_session", "name of the browser session cookie")
	config.Add(path+sessionKey, "", "secret (32 bytes or more) that signs the session cookie; required when an interactive login (oidc, saml, password) is on")
	config.Add(path+sessionMaxAge, 12*time.Hour, "how long a browser session lasts after the login")
	config.Add(path+sessionSecure, true, "send the session cookie over HTTPS only; false only for local development over http")
	config.Add(path+sessionRedirect, "/", "where the browser goes after a login or logout without a next parameter")
}
