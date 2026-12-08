package oidc

import (
	"time"

	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/wrapper/config"
)

const (
	root           = echo.PluginsRoot + ".oidc"
	enabled        = ".enabled"
	issuer         = ".issuer"
	clientID       = ".clientId"
	clientSecret   = ".clientSecret"
	redirectURL    = ".redirectUrl"
	scopes         = ".scopes"
	leeway         = ".leeway"
	allowedDomains = ".allowedDomains"
)

func init() {
	ConfigAdd(root)
}

// ConfigAdd registers the oidc plugin keys under path.
func ConfigAdd(path string) {
	config.Add(path+enabled, false, "enable/disable browser login with an OpenID Connect provider")
	config.Add(path+issuer, "", "issuer url of the provider; its /.well-known/openid-configuration is read on the first login")
	config.Add(path+clientID, "", "client id registered at the provider")
	config.Add(path+clientSecret, "", "client secret registered at the provider; empty for a public client (PKCE only)")
	config.Add(path+redirectURL, "", "public url of this server's /auth/oidc/callback, as registered at the provider")
	config.Add(path+scopes, []string{"openid", "email", "profile"}, "scopes asked of the provider")
	config.Add(path+leeway, 30*time.Second, "clock skew tolerated on exp, nbf and iat of the ID token")
	config.Add(path+allowedDomains, []string{}, "email domains allowed to log in; empty allows any")
}
