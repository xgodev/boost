// Package saml is the SAML login method of the echo login chain
// (plugins/extra/auth): GET /auth/saml sends the browser to the identity
// provider (SP-initiated, HTTP-Redirect binding), POST /auth/saml/acs checks
// the signed response and ends with the session cookie, and GET
// /auth/saml/metadata serves this service provider's metadata for the
// provider's admin.
package saml

import (
	"context"
	"crypto"
	"crypto/tls"
	"encoding/xml"
	stderrors "errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	csaml "github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/log"
)

const (
	// method is the name of the saml login method.
	method       = "saml"
	loginPath    = "/auth/saml"
	acsPath      = "/auth/saml/acs"
	metadataPath = "/auth/saml/metadata"
	// relayTTL is how long a browser has to come back from the provider.
	relayTTL = 10 * time.Minute
	// httpTimeout bounds the request for the provider's metadata.
	httpTimeout = 10 * time.Second
)

// Register registers a new saml plugin for echo server.
func Register(ctx context.Context, server *echo.Server) error {
	s, err := NewSAML()
	if err != nil {
		return err
	}
	return s.Register(ctx, server)
}

// SAML represents the SAML login plugin for echo server.
type SAML struct {
	options *Options
	client  *http.Client
	sp      csaml.ServiceProvider // without the provider's metadata
	idpURL  url.URL

	mu    sync.Mutex
	ready *csaml.ServiceProvider // with the provider's metadata
}

// NewSAMLWithOptions returns a new saml plugin with options.
func NewSAMLWithOptions(options *Options) *SAML {
	return &SAML{options: options, client: &http.Client{Timeout: httpTimeout}}
}

// NewSAMLWithConfigPath returns a new saml plugin with options from config path.
func NewSAMLWithConfigPath(path string) (*SAML, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewSAMLWithOptions(o), nil
}

// NewSAML returns a new saml plugin with default options.
func NewSAML() (*SAML, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewSAMLWithOptions(o), nil
}

// Register adds the saml login to the login chain of server. The provider's
// metadata is read on the first login, so a provider down at boot does not
// stop the server.
func (s *SAML) Register(ctx context.Context, server *echo.Server) error {
	o := s.options
	if !o.Enabled {
		return nil
	}
	if o.IdpMetadataUrl == "" || o.RootUrl == "" {
		return errors.NotValidf("saml plugin needs %s and %s", root+idpMetadataURL, root+rootURL)
	}
	idp, err := url.Parse(o.IdpMetadataUrl)
	if err != nil || idp.Host == "" {
		return errors.NotValidf("saml plugin %s is not a url", root+idpMetadataURL)
	}
	base, err := url.Parse(strings.TrimSuffix(o.RootUrl, "/"))
	if err != nil || base.Host == "" {
		return errors.NotValidf("saml plugin %s is not a url", root+rootURL)
	}
	s.idpURL = *idp
	s.sp = csaml.ServiceProvider{
		EntityID:    o.EntityId,
		MetadataURL: *base.JoinPath(metadataPath),
		AcsURL:      *base.JoinPath(acsPath),
	}
	if o.Certificate != "" || o.Key != "" {
		pair, err := tls.X509KeyPair([]byte(o.Certificate), []byte(o.Key))
		if err != nil {
			return errors.Wrap(err, errors.NotValidf("saml plugin %s and %s are not a PEM certificate and its key", root+certificate, root+key))
		}
		signer, _ := pair.PrivateKey.(crypto.Signer) // intentional: every key tls.X509KeyPair parses (RSA, ECDSA, Ed25519) is a crypto.Signer
		s.sp.Certificate = pair.Leaf
		s.sp.Key = signer
	}

	h, err := auth.AddLogin(ctx, server, auth.Method{Name: method, Login: loginPath})
	if err != nil {
		return err
	}
	h.Public(acsPath, metadataPath)
	server.GET(loginPath, s.login(h))
	server.POST(acsPath, s.acs(h))
	server.GET(metadataPath, s.metadata)
	log.FromContext(ctx).Debugf("saml login enabled with %s", o.IdpMetadataUrl)
	return nil
}

// provider returns the service provider with the identity provider's
// metadata, reading it once it answers.
func (s *SAML) provider(ctx context.Context) (*csaml.ServiceProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready != nil {
		return s.ready, nil
	}
	md, err := samlsp.FetchMetadata(ctx, s.client, s.idpURL)
	if err != nil {
		return nil, errors.Wrap(err, errors.ServiceUnavailablef("saml provider metadata %s could not be read", s.idpURL.String()))
	}
	sp := s.sp
	sp.IDPMetadata = md
	s.ready = &sp
	return s.ready, nil
}

// relay is what the login carries through the provider in the RelayState:
// a SAML response is posted cross-site, where a SameSite cookie is not sent.
type relay struct {
	ID   string `json:"i"`
	Next string `json:"x"`
}

func (s *SAML) login(h *auth.Handle) e.HandlerFunc {
	return func(c e.Context) error {
		sp, err := s.provider(c.Request().Context())
		if err != nil {
			return err
		}
		sso := sp.GetSSOBindingLocation(csaml.HTTPRedirectBinding)
		if sso == "" {
			return errors.ServiceUnavailablef("saml provider has no HTTP-Redirect single sign-on")
		}
		req, _ := sp.MakeAuthenticationRequest(sso, csaml.HTTPRedirectBinding, csaml.HTTPPostBinding) // intentional: it fails only with an AcsIndex or a request signature, neither set here
		state, _ := h.Seal(method, relay{ID: req.ID, Next: h.Next(c.QueryParam("next"))}, relayTTL)   // intentional: a relay of strings always marshals
		to, _ := req.Redirect(state, sp)                                                              // intentional: it fails only on a sso that is not a url, which FetchMetadata refuses, or with a relay length limit, not set here
		return c.Redirect(http.StatusFound, to.String())
	}
}

func (s *SAML) acs(h *auth.Handle) e.HandlerFunc {
	return func(c e.Context) error {
		req := c.Request()
		logger := log.FromContext(req.Context())
		if err := req.ParseForm(); err != nil {
			return errors.BadRequestf("saml response is not a form")
		}
		var r relay
		if err := h.Open(method, req.PostForm.Get("RelayState"), &r); err != nil {
			logger.Infof("saml relay state refused: %v", err)
			return errors.Unauthorizedf("saml login expired, start again")
		}
		sp, err := s.provider(req.Context())
		if err != nil {
			return err
		}
		assertion, err := sp.ParseResponse(req, []string{r.ID})
		if err != nil {
			var invalid *csaml.InvalidResponseError
			if stderrors.As(err, &invalid) {
				err = invalid.PrivateErr
			}
			logger.Infof("saml response refused: %v", err)
			return errors.Unauthorizedf("invalid saml response")
		}
		id, err := s.identity(assertion)
		if err != nil {
			logger.Infof("saml login refused: %v", err)
			return err
		}
		return h.Login(c, *id, r.Next)
	}
}

func (s *SAML) metadata(c e.Context) error {
	out, _ := xml.MarshalIndent(s.sp.Metadata(), "", "  ") // intentional: the metadata crewjam builds always marshals
	return c.Blob(http.StatusOK, "application/samlmetadata+xml", out)
}

// identity is the user the assertion names, when the login allows them.
func (s *SAML) identity(a *csaml.Assertion) (*identity.Identity, error) {
	var subject string
	if a.Subject != nil && a.Subject.NameID != nil {
		subject = a.Subject.NameID.Value
	}
	mail := subject
	if s.options.EmailAttribute != "" {
		mail = attribute(a, s.options.EmailAttribute)
	}
	if !strings.Contains(mail, "@") {
		return nil, errors.Forbiddenf("the saml assertion carries no email")
	}
	if !allowed(mail, s.options.AllowedDomains) {
		return nil, errors.Forbiddenf("email %s is not of an allowed domain", mail)
	}
	id := &identity.Identity{Subject: mail, Email: mail, Method: method}
	if subject != "" {
		id.Subject = subject
	}
	return id, nil
}

// attribute returns the first value of the assertion attribute name, matched
// by Name or FriendlyName.
func attribute(a *csaml.Assertion, name string) string {
	for _, st := range a.AttributeStatements {
		for _, at := range st.Attributes {
			if (at.Name == name || at.FriendlyName == name) && len(at.Values) > 0 {
				return at.Values[0].Value
			}
		}
	}
	return ""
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
