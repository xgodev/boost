package header

import (
	"time"

	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/wrapper/config"
)

const (
	root         = echo.PluginsRoot + ".header"
	enabled      = ".enabled"
	header       = ".header"
	secretHeader = ".secretHeader"
	secret       = ".secret"
	jwtHeader    = ".jwtHeader"
	jwksURL      = ".jwksUrl"
	issuer       = ".issuer"
	audience     = ".audience"
	leeway       = ".leeway"
	skipPaths    = ".skipPaths"
)

func init() {
	ConfigAdd(root)
}

// ConfigAdd registers the header plugin keys under path.
func ConfigAdd(path string) {
	config.Add(path+enabled, false, "enable/disable login by a header a trusted proxy sets")
	config.Add(path+header, "X-Forwarded-Email", "request header the proxy sets with the user's email")
	config.Add(path+secretHeader, "X-Proxy-Secret", "request header carrying the secret shared with the proxy")
	config.Add(path+secret, "", "secret shared with the proxy; empty turns the check off")
	config.Add(path+jwtHeader, "", "request header carrying the JWT the proxy signs; empty turns the check off")
	config.Add(path+jwksURL, "", "url of the JWKS holding the proxy's public keys")
	config.Add(path+issuer, "", "issuer (iss) the proxy's JWT must carry")
	config.Add(path+audience, "", "audience (aud) the proxy's JWT must carry")
	config.Add(path+leeway, 30*time.Second, "clock skew tolerated on exp, nbf and iat of the proxy's JWT")
	config.Add(path+skipPaths, []string{"/health", "/ready", "/live"}, "request paths that need no login")
}
