package jwt

import (
	"context"
	"strings"

	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/log"
)

// Register registers a new jwt plugin for echo server.
func Register(ctx context.Context, server *echo.Server) error {
	h, err := NewJWT()
	if err != nil {
		return err
	}
	return h.Register(ctx, server)
}

// JWT represents the jwt authentication plugin for echo server.
type JWT struct {
	options *Options
}

// NewJWTWithOptions returns a new jwt plugin with options.
func NewJWTWithOptions(options *Options) *JWT {
	return &JWT{options: options}
}

// NewJWTWithConfigPath returns a new jwt plugin with options from config path.
func NewJWTWithConfigPath(path string) (*JWT, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewJWTWithOptions(o), nil
}

// NewJWT returns a new jwt plugin with default options.
func NewJWT() (*JWT, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewJWTWithOptions(o), nil
}

// Register registers this jwt plugin for echo server: it joins the login
// chain of the server (plugins/extra/auth), so every request outside the
// skip paths needs a valid Bearer token or the credentials of another
// enabled login method. The JWKS is fetched in the background until ctx
// ends; a JWKS not reachable at boot is not an error, it is fetched again on
// the first unknown kid.
func (i *JWT) Register(ctx context.Context, server *echo.Server) error {
	if !i.options.Enabled {
		return nil
	}

	logger := log.FromContext(ctx)

	if i.options.JwksUrl == "" || i.options.Issuer == "" || i.options.Audience == "" {
		return errors.NotValidf("jwt plugin needs %s, %s and %s", root+jwksURL, root+issuer, root+audience)
	}

	logger.Trace("enabling jwt middleware in echo")

	v, err := auth.NewVerifier(ctx, auth.VerifierOptions{
		JwksURL:  i.options.JwksUrl,
		Issuer:   i.options.Issuer,
		Audience: i.options.Audience,
		Leeway:   i.options.Leeway,
	})
	if err != nil {
		return errors.Wrap(err, errors.Internalf("jwt plugin could not read the JWKS %s", i.options.JwksUrl))
	}

	auth.Add(ctx, server, auth.Method{
		Name:         method,
		Authenticate: authenticate(v),
		Missing:      "missing bearer token",
		SkipPaths:    i.options.SkipPaths,
	})

	logger.Debug("jwt middleware successfully enabled in echo")

	return nil
}

// method is the name of the jwt login method.
const method = "jwt"

// authenticate reads the Bearer token: a request with no Authorization
// header, or another scheme, carries no token for this method.
func authenticate(v *auth.Verifier) func(e.Context) (*identity.Identity, error) {
	return func(c e.Context) (*identity.Identity, error) {
		req := c.Request()
		scheme, raw, found := strings.Cut(req.Header.Get(e.HeaderAuthorization), " ")
		if !found || !strings.EqualFold(scheme, "Bearer") {
			return nil, nil
		}
		if raw == "" {
			return nil, errors.Unauthorizedf("missing bearer token")
		}

		claims, err := v.Verify(req.Context(), raw)
		if err != nil {
			log.FromContext(req.Context()).Debugf("jwt rejected: %v", err)
			return nil, errors.Unauthorizedf("invalid token")
		}

		c.SetRequest(req.WithContext(ContextWithClaims(req.Context(), Claims(claims))))
		return &identity.Identity{
			Subject: auth.Claim(claims, "sub"),
			Email:   auth.Claim(claims, "email"),
			Name:    auth.Claim(claims, "name"),
			Method:  method,
			Claims:  claims,
		}, nil
	}
}
