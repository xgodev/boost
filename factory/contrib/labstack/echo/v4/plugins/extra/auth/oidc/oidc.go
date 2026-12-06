// Package oidc is the OpenID Connect login method of the echo login chain
// (plugins/extra/auth): GET /auth/oidc sends the browser to the provider
// (authorization code with PKCE, state and nonce in a signed cookie), and
// GET /auth/oidc/callback checks the ID token as the jwt plugin checks a
// bearer token and ends with the session cookie.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/log"
	"golang.org/x/oauth2"
)

const (
	// method is the name of the oidc login method.
	method = "oidc"
	// loginPath starts the login; callbackPath is where the provider sends
	// the browser back. The state cookie is sent on both.
	loginPath    = "/auth/oidc"
	callbackPath = "/auth/oidc/callback"
	// stateTTL is how long a browser has to come back from the provider.
	stateTTL = 10 * time.Minute
	// httpTimeout bounds every request to the provider.
	httpTimeout = 10 * time.Second
)

// Register registers a new oidc plugin for echo server.
func Register(ctx context.Context, server *echo.Server) error {
	o, err := NewOIDC()
	if err != nil {
		return err
	}
	return o.Register(ctx, server)
}

// OIDC represents the OpenID Connect login plugin for echo server.
type OIDC struct {
	options *Options
	client  *http.Client

	mu       sync.Mutex
	provider *provider
}

// provider is what the discovery document of the issuer gives.
type provider struct {
	config   *oauth2.Config
	verifier *auth.Verifier
}

// NewOIDCWithOptions returns a new oidc plugin with options.
func NewOIDCWithOptions(options *Options) *OIDC {
	return &OIDC{options: options, client: &http.Client{Timeout: httpTimeout}}
}

// NewOIDCWithConfigPath returns a new oidc plugin with options from config path.
func NewOIDCWithConfigPath(path string) (*OIDC, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewOIDCWithOptions(o), nil
}

// NewOIDC returns a new oidc plugin with default options.
func NewOIDC() (*OIDC, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewOIDCWithOptions(o), nil
}

// Register adds the oidc login to the login chain of server. The provider
// is read on the first login, so a provider down at boot does not stop the
// server.
func (p *OIDC) Register(ctx context.Context, server *echo.Server) error {
	o := p.options
	if !o.Enabled {
		return nil
	}
	if o.Issuer == "" || o.ClientId == "" || o.RedirectUrl == "" {
		return errors.NotValidf("oidc plugin needs %s, %s and %s", root+issuer, root+clientID, root+redirectURL)
	}
	if u, err := url.Parse(o.RedirectUrl); err != nil || u.Path != callbackPath {
		return errors.NotValidf("oidc plugin %s must be the public url of %s", root+redirectURL, callbackPath)
	}
	h, err := auth.AddLogin(ctx, server, auth.Method{Name: method, Login: loginPath})
	if err != nil {
		return err
	}
	h.Public(callbackPath)
	server.GET(loginPath, p.login(ctx, h))
	server.GET(callbackPath, p.callback(ctx, h))
	log.FromContext(ctx).Debugf("oidc login enabled with %s", o.Issuer)
	return nil
}

// discover reads the provider's discovery document once it answers.
func (p *OIDC) discover(ctx context.Context, rctx context.Context) (*provider, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.provider != nil {
		return p.provider, nil
	}
	o := p.options
	iss := strings.TrimSuffix(o.Issuer, "/")
	req, _ := http.NewRequestWithContext(rctx, http.MethodGet, iss+"/.well-known/openid-configuration", nil) // intentional: the issuer is a url and the method valid
	res, err := p.client.Do(req)
	if err != nil {
		return nil, errors.Wrap(err, errors.ServiceUnavailablef("oidc provider %s did not answer", iss))
	}
	defer res.Body.Close()
	var doc struct {
		Issuer        string `json:"issuer"`
		Authorization string `json:"authorization_endpoint"`
		Token         string `json:"token_endpoint"`
		JwksURI       string `json:"jwks_uri"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&doc) != nil {
		return nil, errors.ServiceUnavailablef("oidc provider %s gave no discovery document", iss)
	}
	if strings.TrimSuffix(doc.Issuer, "/") != iss || doc.Authorization == "" || doc.Token == "" || doc.JwksURI == "" {
		return nil, errors.ServiceUnavailablef("oidc provider %s gave a discovery document of another issuer or without endpoints", iss)
	}
	v, err := auth.NewVerifier(ctx, auth.VerifierOptions{JwksURL: doc.JwksURI, Issuer: doc.Issuer, Audience: o.ClientId, Leeway: o.Leeway})
	if err != nil {
		return nil, errors.Wrap(err, errors.ServiceUnavailablef("oidc provider %s gave a bad jwks_uri", iss))
	}
	p.provider = &provider{
		config: &oauth2.Config{
			ClientID:     o.ClientId,
			ClientSecret: o.ClientSecret,
			RedirectURL:  o.RedirectUrl,
			Scopes:       o.Scopes,
			Endpoint:     oauth2.Endpoint{AuthURL: doc.Authorization, TokenURL: doc.Token},
		},
		verifier: v,
	}
	return p.provider, nil
}

// state is what the login carries in its cookie to the callback.
type state struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Next     string `json:"x"`
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // intentional: crypto/rand does not fail
	return base64.RawURLEncoding.EncodeToString(b)
}

func (p *OIDC) login(ctx context.Context, h *auth.Handle) e.HandlerFunc {
	return func(c e.Context) error {
		pr, err := p.discover(ctx, c.Request().Context())
		if err != nil {
			return err
		}
		st := state{State: random(), Nonce: random(), Verifier: oauth2.GenerateVerifier(), Next: h.Next(c.QueryParam("next"))}
		_ = h.SetState(c, method, loginPath, st, stateTTL) // intentional: a state of strings always marshals
		return c.Redirect(http.StatusFound, pr.config.AuthCodeURL(st.State,
			oauth2.S256ChallengeOption(st.Verifier), oauth2.SetAuthURLParam("nonce", st.Nonce)))
	}
}

func (p *OIDC) callback(ctx context.Context, h *auth.Handle) e.HandlerFunc {
	return func(c e.Context) error {
		rctx := c.Request().Context()
		logger := log.FromContext(rctx)
		var st state
		if err := h.TakeState(c, method, loginPath, &st); err != nil {
			logger.Infof("oidc callback refused: %v", err)
			return errors.Unauthorizedf("oidc login expired, start again")
		}
		if subtle.ConstantTimeCompare([]byte(c.QueryParam("state")), []byte(st.State)) != 1 {
			return errors.Unauthorizedf("oidc state does not match")
		}
		if msg := c.QueryParam("error"); msg != "" {
			logger.Infof("oidc provider refused the login: %s %s", msg, c.QueryParam("error_description"))
			return errors.Unauthorizedf("oidc provider refused the login: %s", msg)
		}
		pr, err := p.discover(ctx, rctx)
		if err != nil {
			return err
		}
		tok, err := pr.config.Exchange(context.WithValue(rctx, oauth2.HTTPClient, p.client), c.QueryParam("code"), oauth2.VerifierOption(st.Verifier))
		if err != nil {
			logger.Infof("oidc code exchange failed: %v", err)
			return errors.Unauthorizedf("oidc code exchange failed")
		}
		raw, _ := tok.Extra("id_token").(string) // intentional: a missing id_token reads as empty and is refused below
		claims, err := pr.verifier.Verify(rctx, raw)
		if err != nil {
			logger.Infof("oidc id token refused: %v", err)
			return errors.Unauthorizedf("invalid id token")
		}
		if subtle.ConstantTimeCompare([]byte(auth.Claim(claims, "nonce")), []byte(st.Nonce)) != 1 {
			return errors.Unauthorizedf("oidc nonce does not match")
		}
		id, err := p.identity(claims)
		if err != nil {
			logger.Infof("oidc login refused: %v", err)
			return err
		}
		return h.Login(c, *id, st.Next)
	}
}

// identity is the user the ID token names, when the login allows them.
func (p *OIDC) identity(claims map[string]any) (*identity.Identity, error) {
	mail := auth.Claim(claims, "email")
	if mail == "" {
		return nil, errors.Forbiddenf("the id token carries no email")
	}
	if verified, ok := claims["email_verified"].(bool); ok && !verified {
		return nil, errors.Forbiddenf("email %s is not verified", mail)
	}
	if !allowed(mail, p.options.AllowedDomains) {
		return nil, errors.Forbiddenf("email %s is not of an allowed domain", mail)
	}
	return &identity.Identity{
		Subject: auth.Claim(claims, "sub"),
		Email:   mail,
		Name:    auth.Claim(claims, "name"),
		Method:  method,
	}, nil
}

// allowed reports whether mail is of one of domains, any domain when there are none.
func allowed(mail string, domains []string) bool {
	if len(domains) == 0 {
		return true
	}
	_, domain, _ := strings.Cut(mail, "@")
	for _, d := range domains {
		if strings.EqualFold(domain, strings.TrimPrefix(d, "@")) {
			return true
		}
	}
	return false
}
