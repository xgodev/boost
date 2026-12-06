// Package header is the trusted proxy login method of the echo login chain
// (plugins/extra/auth): a proxy in front of the service (IAP, oauth2-proxy,
// Cloudflare Access) logs the user in and passes the email in a header. The
// header is believed only with proof that the proxy set it: a secret shared
// with the proxy, or a JWT the proxy signs, or both.
package header

import (
	"context"
	"crypto/subtle"
	"strings"

	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/log"
)

// method is the name of the header login method.
const method = "header"

// Register registers a new header plugin for echo server.
func Register(ctx context.Context, server *echo.Server) error {
	h, err := NewHeader()
	if err != nil {
		return err
	}
	return h.Register(ctx, server)
}

// Header represents the trusted proxy header login plugin for echo server.
type Header struct {
	options *Options
}

// NewHeaderWithOptions returns a new header plugin with options.
func NewHeaderWithOptions(options *Options) *Header {
	return &Header{options: options}
}

// NewHeaderWithConfigPath returns a new header plugin with options from config path.
func NewHeaderWithConfigPath(path string) (*Header, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewHeaderWithOptions(o), nil
}

// NewHeader returns a new header plugin with default options.
func NewHeader() (*Header, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewHeaderWithOptions(o), nil
}

// Register adds the header method to the login chain of server. It refuses
// to start without a way to tell the proxy's requests from anyone's: a
// header anyone can set is no login.
func (h *Header) Register(ctx context.Context, server *echo.Server) error {
	o := h.options
	if !o.Enabled {
		return nil
	}
	if o.Header == "" {
		return errors.NotValidf("header plugin needs %s", root+header)
	}
	if o.Secret == "" && o.JwtHeader == "" {
		return errors.NotValidf("header plugin needs %s or %s: without them anyone could set %s", root+secret, root+jwtHeader, o.Header)
	}
	if o.Secret != "" && o.SecretHeader == "" {
		return errors.NotValidf("header plugin needs %s with %s", root+secretHeader, root+secret)
	}

	var v *auth.Verifier
	if o.JwtHeader != "" {
		if o.JwksUrl == "" || o.Issuer == "" || o.Audience == "" {
			return errors.NotValidf("header plugin needs %s, %s and %s with %s", root+jwksURL, root+issuer, root+audience, root+jwtHeader)
		}
		var err error
		if v, err = auth.NewVerifier(ctx, auth.VerifierOptions{JwksURL: o.JwksUrl, Issuer: o.Issuer, Audience: o.Audience, Leeway: o.Leeway}); err != nil {
			return err
		}
	}

	auth.Add(ctx, server, auth.Method{
		Name:         method,
		Authenticate: h.authenticate(v),
		Missing:      "missing " + o.Header,
		SkipPaths:    o.SkipPaths,
	})
	log.FromContext(ctx).Debugf("header login enabled on %s", o.Header)
	return nil
}

// email reads the user's email from the header. A value with a prefix
// (IAP sends accounts.google.com:ana@corp.test) keeps what follows the last
// colon.
func email(value string) string {
	if i := strings.LastIndex(value, ":"); i >= 0 {
		return value[i+1:]
	}
	return value
}

func (h *Header) authenticate(v *auth.Verifier) func(e.Context) (*identity.Identity, error) {
	o := h.options
	return func(c e.Context) (*identity.Identity, error) {
		req := c.Request()
		mail := email(req.Header.Get(o.Header))
		if mail == "" {
			return nil, nil
		}

		if o.Secret != "" && subtle.ConstantTimeCompare([]byte(req.Header.Get(o.SecretHeader)), []byte(o.Secret)) != 1 {
			return nil, errors.Unauthorizedf("untrusted proxy")
		}

		id := &identity.Identity{Subject: mail, Email: mail, Method: method}
		if v != nil {
			raw := req.Header.Get(o.JwtHeader)
			if scheme, token, ok := strings.Cut(raw, " "); ok && strings.EqualFold(scheme, "Bearer") {
				raw = token
			}
			claims, err := v.Verify(req.Context(), raw)
			if err != nil {
				log.FromContext(req.Context()).Debugf("proxy jwt rejected: %v", err)
				return nil, errors.Unauthorizedf("untrusted proxy")
			}
			if tokenMail := auth.Claim(claims, "email"); tokenMail != "" && !strings.EqualFold(tokenMail, mail) {
				return nil, errors.Unauthorizedf("untrusted proxy")
			}
			id.Subject = orDefault(auth.Claim(claims, "sub"), mail)
			id.Name = auth.Claim(claims, "name")
			id.Claims = claims
		}
		return id, nil
	}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
