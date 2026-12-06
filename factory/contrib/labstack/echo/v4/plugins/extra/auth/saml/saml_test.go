package saml

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"html"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	csaml "github.com/crewjam/saml"
	e "github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/config"
)

func TestMain(m *testing.M) {
	boost.Start()
	os.Exit(m.Run())
}

func withSession(t *testing.T) {
	t.Helper()
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_SECURE", "false")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_MAX__AGE", "12h")
	config.Load()
}

// keyPair returns a new RSA key and its self-signed certificate.
func keyPair(t *testing.T) (*rsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	require.NoError(t, err)
	c, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return k, c
}

func pemOf(k *rsa.PrivateKey, c *x509.Certificate) (string, string) {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})),
		string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
}

// idp is a crewjam identity provider that logs in whoever user names.
type idp struct {
	*httptest.Server
	IDP *csaml.IdentityProvider

	mu      sync.Mutex
	user    csaml.Session
	sp      *csaml.EntityDescriptor
	mdMod   func(*csaml.EntityDescriptor)
	mdError bool
}

func (p *idp) GetSession(http.ResponseWriter, *http.Request, *csaml.IdpAuthnRequest) *csaml.Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.user
	return &s
}

func (p *idp) GetServiceProvider(*http.Request, string) (*csaml.EntityDescriptor, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sp, nil
}

func newIDP(t *testing.T) *idp {
	k, c := keyPair(t)
	p := &idp{user: csaml.Session{ID: "s1", NameID: "ana@corp.test", UserEmail: "ana@corp.test", CreateTime: time.Now(), ExpireTime: time.Now().Add(time.Hour)}}
	mux := http.NewServeMux()
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	base, _ := url.Parse(p.URL)
	p.IDP = &csaml.IdentityProvider{
		Key: k, Signer: k, Certificate: c,
		MetadataURL:             *base.JoinPath("/metadata"),
		SSOURL:                  *base.JoinPath("/sso"),
		SessionProvider:         p,
		ServiceProviderProvider: p,
	}
	mux.HandleFunc("/metadata", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.mdError {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		md := p.IDP.Metadata()
		if p.mdMod != nil {
			p.mdMod(md)
		}
		out, _ := xml.Marshal(md)
		_, _ = w.Write(out)
	})
	mux.HandleFunc("/sso", p.IDP.ServeSSO)
	return p
}

func (p *idp) options() *Options {
	return &Options{Enabled: true, IdpMetadataUrl: p.URL + "/metadata", RootUrl: "https://svc.test/"}
}

func serve(t *testing.T, plugin echo.Plugin) *echo.Server {
	t.Helper()
	srv := echo.NewServerWithOptions(context.Background(), &echo.Options{}, plugin)
	srv.Instance().HTTPErrorHandler = echo.ErrorHandlerJSON
	srv.GET("/me", func(c e.Context) error {
		id, _ := identity.FromContext(c.Request().Context())
		return c.String(http.StatusOK, id.Method+"|"+id.Subject+"|"+id.Email)
	})
	return srv
}

func get(srv *echo.Server, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	srv.Instance().ServeHTTP(rec, req)
	return rec
}

func post(srv *echo.Server, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/auth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Instance().ServeHTTP(rec, req)
	return rec
}

var formField = regexp.MustCompile(`name="(SAMLResponse|RelayState)" value="([^"]*)"`)

// login runs the browser's trip: our /auth/saml, the provider's SSO and back
// with the form the provider answers, which it returns unposted.
func (p *idp) login(t *testing.T, srv *echo.Server, next string) url.Values {
	t.Helper()
	p.mu.Lock()
	md := get(srv, "/auth/saml/metadata")
	require.Equal(t, 200, md.Code)
	p.sp = &csaml.EntityDescriptor{}
	require.NoError(t, xml.Unmarshal(md.Body.Bytes(), p.sp))
	p.mu.Unlock()

	rec := get(srv, "/auth/saml?next="+url.QueryEscape(next))
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	res, err := http.Get(rec.Header().Get("Location"))
	require.NoError(t, err)
	defer res.Body.Close()
	body := new(strings.Builder)
	_, _ = (&strings.Builder{}).WriteString("")
	buf := make([]byte, 1<<20)
	for {
		n, err := res.Body.Read(buf)
		body.Write(buf[:n])
		if err != nil {
			break
		}
	}
	require.Equal(t, 200, res.StatusCode, body.String())
	form := url.Values{}
	for _, m := range formField.FindAllStringSubmatch(body.String(), -1) {
		form.Set(m[1], html.UnescapeString(m[2]))
	}
	require.NotEmpty(t, form.Get("SAMLResponse"), body.String())
	return form
}

func session(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == "boost_session" {
			return c
		}
	}
	return nil
}

func TestLogin(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	srv := serve(t, NewSAMLWithOptions(p.options()).Register)

	rec := post(srv, p.login(t, srv, "/chat"))
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	assert.Equal(t, "/chat", rec.Header().Get("Location"))
	ck := session(rec)
	require.NotNil(t, ck)
	assert.Equal(t, "saml|ana@corp.test|ana@corp.test", get(srv, "/me", ck).Body.String())
	assert.JSONEq(t, `{"methods":[{"name":"saml","url":"/auth/saml"}]}`, get(srv, "/auth/methods").Body.String())
}

func TestEmailAttribute(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	p.user.NameID = "u-42"
	o := p.options()
	o.EmailAttribute = "mail"
	srv := serve(t, NewSAMLWithOptions(o).Register)

	ck := session(post(srv, p.login(t, srv, "/")))
	require.NotNil(t, ck)
	assert.Equal(t, "saml|u-42|ana@corp.test", get(srv, "/me", ck).Body.String())
}

func TestEmailAttributeMissing(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	o := p.options()
	o.EmailAttribute = "corpEmail"
	srv := serve(t, NewSAMLWithOptions(o).Register)
	assert.Equal(t, 403, post(srv, p.login(t, srv, "/")).Code)
}

func TestACSRefusals(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	o := p.options()
	o.AllowedDomains = []string{"corp.test"}
	srv := serve(t, NewSAMLWithOptions(o).Register)

	tamper := func(f url.Values) {
		raw, _ := base64.StdEncoding.DecodeString(f.Get("SAMLResponse"))
		f.Set("SAMLResponse", base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(string(raw), "ana@corp.test", "eve@corp.test"))))
	}
	cases := []struct {
		name string
		user func(*csaml.Session)
		form func(url.Values)
		code int
	}{
		{"bad signature", nil, tamper, 401},
		{"not base64", nil, func(f url.Values) { f.Set("SAMLResponse", "%%%") }, 401},
		{"no relay state", nil, func(f url.Values) { f.Del("RelayState") }, 401},
		{"forged relay state", nil, func(f url.Values) { f.Set("RelayState", "x"+f.Get("RelayState")) }, 401},
		{"domain not allowed", func(s *csaml.Session) { s.NameID = "eve@other.test" }, nil, 403},
		{"no email", func(s *csaml.Session) { s.NameID = "u-42" }, nil, 403},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			saved := p.user
			defer func() { p.user = saved }()
			if tc.user != nil {
				tc.user(&p.user)
			}
			f := p.login(t, srv, "/")
			if tc.form != nil {
				tc.form(f)
			}
			rec := post(srv, f)
			assert.Equal(t, tc.code, rec.Code, rec.Body.String())
			assert.Nil(t, session(rec))
		})
	}

	t.Run("response of another login", func(t *testing.T) {
		first := p.login(t, srv, "/")
		second := p.login(t, srv, "/")
		first.Set("RelayState", second.Get("RelayState"))
		assert.Equal(t, 401, post(srv, first).Code)
	})
	t.Run("not a form", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/auth/saml/acs", strings.NewReader("%zz"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		srv.Instance().ServeHTTP(rec, req)
		assert.Equal(t, 400, rec.Code)
	})
}

func TestProviderMetadata(t *testing.T) {
	withSession(t)
	t.Run("down, then read once it answers", func(t *testing.T) {
		p := newIDP(t)
		p.mdError = true
		srv := serve(t, NewSAMLWithOptions(p.options()).Register)
		assert.Equal(t, http.StatusServiceUnavailable, get(srv, "/auth/saml").Code)
		p.mdError = false
		assert.Equal(t, http.StatusFound, get(srv, "/auth/saml").Code)
	})
	t.Run("down at the acs", func(t *testing.T) {
		p := newIDP(t)
		first := serve(t, NewSAMLWithOptions(p.options()).Register)
		f := p.login(t, first, "/")
		p.mdError = true
		second := serve(t, NewSAMLWithOptions(p.options()).Register)
		assert.Equal(t, http.StatusServiceUnavailable, post(second, f).Code)
	})
	t.Run("no redirect binding", func(t *testing.T) {
		p := newIDP(t)
		p.mdMod = func(md *csaml.EntityDescriptor) {
			for i := range md.IDPSSODescriptors {
				md.IDPSSODescriptors[i].SingleSignOnServices = []csaml.Endpoint{{Binding: csaml.HTTPPostBinding, Location: p.URL + "/sso"}}
			}
		}
		srv := serve(t, NewSAMLWithOptions(p.options()).Register)
		assert.Equal(t, http.StatusServiceUnavailable, get(srv, "/auth/saml").Code)
	})
}

func TestMetadata(t *testing.T) {
	withSession(t)
	k, c := keyPair(t)
	cert, key := pemOf(k, c)
	o := &Options{Enabled: true, IdpMetadataUrl: "https://idp.test/metadata", RootUrl: "https://svc.test", EntityId: "urn:svc", Certificate: cert, Key: key}
	srv := serve(t, NewSAMLWithOptions(o).Register)

	rec := get(srv, "/auth/saml/metadata")
	require.Equal(t, 200, rec.Code)
	assert.Equal(t, "application/samlmetadata+xml", rec.Header().Get("Content-Type"))
	body := rec.Body.String()
	assert.Contains(t, body, `entityID="urn:svc"`)
	assert.Contains(t, body, "https://svc.test/auth/saml/acs")
	assert.Contains(t, body, base64.StdEncoding.EncodeToString(c.Raw)[:40])
}

func TestDisabledWiresNothing(t *testing.T) {
	o := &Options{IdpMetadataUrl: "https://idp.test/metadata", RootUrl: "https://svc.test"}
	srv := serve(t, NewSAMLWithOptions(o).Register)
	assert.Equal(t, 404, get(srv, "/auth/saml/metadata").Code)
}

func TestRegisterRefusesABadConfig(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY", "short")
	config.Load()
	k, c := keyPair(t)
	cert, key := pemOf(k, c)
	ecKey := "-----BEGIN EC PRIVATE KEY-----\nMHcCAQEEIBXZ\n-----END EC PRIVATE KEY-----\n"
	for name, mod := range map[string]func(*Options){
		"no metadata url":         func(o *Options) { o.IdpMetadataUrl = "" },
		"no root url":             func(o *Options) { o.RootUrl = "" },
		"metadata not a url":      func(o *Options) { o.IdpMetadataUrl = "idp" },
		"root not a url":          func(o *Options) { o.RootUrl = "svc" },
		"metadata unparseable":    func(o *Options) { o.IdpMetadataUrl = "://x" },
		"root unparseable":        func(o *Options) { o.RootUrl = "://x" },
		"certificate without key": func(o *Options) { o.Certificate = cert },
		"key of another cert":     func(o *Options) { k2, _ := keyPair(t); _, o.Key = pemOf(k2, c); o.Certificate = cert },
		"bad key":                 func(o *Options) { o.Certificate, o.Key = cert, ecKey },
		"session key too short":   func(o *Options) { o.Certificate, o.Key = cert, key },
	} {
		t.Run(name, func(t *testing.T) {
			o := &Options{Enabled: true, IdpMetadataUrl: "https://idp.test/metadata", RootUrl: "https://svc.test"}
			mod(o)
			assert.Error(t, NewSAMLWithOptions(o).Register(context.Background(), echo.NewServerWithOptions(context.Background(), &echo.Options{})))
		})
	}
}

func TestAllowed(t *testing.T) {
	assert.True(t, allowed("a@x.test", nil))
	assert.True(t, allowed("a@X.test", []string{"@x.test"}))
	assert.False(t, allowed("a@x.test.evil", []string{"x.test"}))
}

func TestRegisterReadsTheConfig(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SAML_ENABLED", "true")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SAML_IDP__METADATA__URL", p.URL+"/metadata")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SAML_ROOT__URL", "https://svc.test")
	config.Load()

	srv := serve(t, Register)
	require.NotNil(t, session(post(srv, p.login(t, srv, "/"))))
}

func TestNewSAMLWithConfigPath(t *testing.T) {
	ConfigAdd("app.sso")
	t.Cleanup(config.Load)
	t.Setenv("APP_SSO_ENTITY__ID", "urn:app")
	config.Load()

	s, err := NewSAMLWithConfigPath("app.sso")
	require.NoError(t, err)
	assert.Equal(t, "urn:app", s.options.EntityId)
}

func TestConstructorsReturnTheConfigError(t *testing.T) {
	ConfigAdd("app.broken")
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SAML_ENABLED", "maybe")
	t.Setenv("APP_BROKEN_ENABLED", "maybe")
	config.Load()

	_, err := NewSAML()
	assert.Error(t, err)
	_, err = NewSAMLWithConfigPath("app.broken")
	assert.Error(t, err)
	assert.Error(t, Register(context.Background(), &echo.Server{}))
}
