package oidc

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	e "github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth/internal/authtest"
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

// idp is a fake OpenID provider: discovery, JWKS and a token endpoint that
// checks PKCE and answers the ID token the test gave for a code.
type idp struct {
	*httptest.Server
	key  authtest.Key
	jwks *authtest.JWKS

	mu        sync.Mutex
	down      bool
	doc       map[string]string
	challenge map[string]string         // code -> code_challenge
	claims    map[string]map[string]any // code -> id token claims
	noIDToken bool
}

func newIDP(t *testing.T) *idp {
	p := &idp{key: authtest.NewKey(t, "k1"), challenge: map[string]string{}, claims: map[string]map[string]any{}}
	p.jwks = authtest.NewJWKS(t, p.key)
	mux := http.NewServeMux()
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	p.doc = map[string]string{"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token", "jwks_uri": p.jwks.URL}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(p.doc)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		code := r.FormValue("code")
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		claims, ok := p.claims[code]
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge[code] || r.FormValue("client_id") != "svc" && r.Header.Get("Authorization") == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		delete(p.claims, code) // a code is used once
		out := map[string]any{"access_token": "at", "token_type": "Bearer"}
		if !p.noIDToken {
			out["id_token"] = p.key.Sign(t, claims)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	return p
}

func (p *idp) options() *Options {
	return &Options{Enabled: true, Issuer: p.URL, ClientId: "svc", ClientSecret: "cs", RedirectUrl: "https://svc.test/auth/oidc/callback", Scopes: []string{"openid", "email"}, Leeway: time.Second}
}

func serve(t *testing.T, plugin echo.Plugin) *echo.Server {
	t.Helper()
	srv := echo.NewServerWithOptions(context.Background(), &echo.Options{}, plugin)
	srv.Instance().HTTPErrorHandler = echo.ErrorHandlerJSON
	srv.GET("/me", func(c e.Context) error {
		id, _ := identity.FromContext(c.Request().Context())
		return c.String(http.StatusOK, id.Method+"|"+id.Subject+"|"+id.Email+"|"+id.Name)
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

// start begins a login and returns the state cookie and the query the
// browser takes to the provider.
func start(t *testing.T, srv *echo.Server, next string) (*http.Cookie, url.Values) {
	t.Helper()
	rec := get(srv, "/auth/oidc?next="+url.QueryEscape(next))
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, "/auth/oidc", cookies[0].Path)
	return cookies[0], loc.Query()
}

// grant makes the provider answer code with claims for the login q started.
func (p *idp) grant(code string, q url.Values, mod func(map[string]any)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := map[string]any{"iss": p.URL, "aud": "svc", "sub": "u-1", "email": "ana@corp.test", "email_verified": true, "name": "Ana", "nonce": q.Get("nonce"), "exp": time.Now().Add(time.Minute).Unix()}
	if mod != nil {
		mod(c)
	}
	p.claims[code] = c
	p.challenge[code] = q.Get("code_challenge")
}

func TestLogin(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	srv := serve(t, NewOIDCWithOptions(p.options()).Register)

	st, q := start(t, srv, "/chat")
	assert.Equal(t, "svc", q.Get("client_id"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.Equal(t, "https://svc.test/auth/oidc/callback", q.Get("redirect_uri"))
	assert.Equal(t, "openid email", q.Get("scope"))

	p.grant("c1", q, nil)
	rec := get(srv, "/auth/oidc/callback?code=c1&state="+q.Get("state"), st)
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	assert.Equal(t, "/chat", rec.Header().Get("Location"))

	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "boost_session" {
			session = c
		}
	}
	require.NotNil(t, session)
	assert.Equal(t, "oidc|u-1|ana@corp.test|Ana", get(srv, "/me", session).Body.String())

	var cleared bool
	for _, c := range rec.Result().Cookies() {
		cleared = cleared || c.Name == st.Name && c.MaxAge < 0
	}
	assert.True(t, cleared, "a state is used once: the cookie is cleared")
	assert.Equal(t, 401, get(srv, "/auth/oidc/callback?code=c1&state="+q.Get("state"), st).Code, "a replayed callback is refused")
	assert.JSONEq(t, `{"methods":[{"name":"oidc","url":"/auth/oidc"}]}`, get(srv, "/auth/methods").Body.String())
}

func TestCallbackRefusals(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	o := p.options()
	o.AllowedDomains = []string{"@corp.test"}
	srv := serve(t, NewOIDCWithOptions(o).Register)
	foreign := authtest.NewKey(t, "k9")

	cases := []struct {
		name  string
		query func(q url.Values) string
		mod   func(map[string]any)
		code  int
	}{
		{"wrong state", func(q url.Values) string { return "code=c&state=forged" }, nil, 401},
		{"provider error", func(q url.Values) string { return "error=access_denied&state=" + q.Get("state") }, nil, 401},
		{"unknown code", func(q url.Values) string { return "code=other&state=" + q.Get("state") }, nil, 401},
		{"wrong nonce", nil, func(c map[string]any) { c["nonce"] = "replayed" }, 401},
		{"expired token", nil, func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }, 401},
		{"foreign audience", nil, func(c map[string]any) { c["aud"] = "other" }, 401},
		{"no email", nil, func(c map[string]any) { delete(c, "email") }, 403},
		{"unverified email", nil, func(c map[string]any) { c["email_verified"] = false }, 403},
		{"domain not allowed", nil, func(c map[string]any) { c["email"] = "eve@other.test" }, 403},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, q := start(t, srv, "/")
			p.grant("c", q, tc.mod)
			query := "code=c&state=" + q.Get("state")
			if tc.query != nil {
				query = tc.query(q)
			}
			rec := get(srv, "/auth/oidc/callback?"+query, st)
			assert.Equal(t, tc.code, rec.Code, rec.Body.String())
			for _, c := range rec.Result().Cookies() {
				assert.NotEqual(t, "boost_session", c.Name)
			}
		})
	}

	t.Run("token signed by another key", func(t *testing.T) {
		st, q := start(t, srv, "/")
		p.grant("c", q, nil)
		p.mu.Lock()
		p.key, foreign = foreign, p.key
		p.mu.Unlock()
		defer func() { p.mu.Lock(); p.key = foreign; p.mu.Unlock() }()
		assert.Equal(t, 401, get(srv, "/auth/oidc/callback?code=c&state="+q.Get("state"), st).Code)
	})
	t.Run("no id token", func(t *testing.T) {
		st, q := start(t, srv, "/")
		p.grant("c", q, nil)
		p.mu.Lock()
		p.noIDToken = true
		p.mu.Unlock()
		defer func() { p.mu.Lock(); p.noIDToken = false; p.mu.Unlock() }()
		assert.Equal(t, 401, get(srv, "/auth/oidc/callback?code=c&state="+q.Get("state"), st).Code)
	})
	t.Run("no state cookie", func(t *testing.T) {
		_, q := start(t, srv, "/")
		assert.Equal(t, 401, get(srv, "/auth/oidc/callback?code=c&state="+q.Get("state")).Code)
	})
	t.Run("tampered state cookie", func(t *testing.T) {
		st, q := start(t, srv, "/")
		st.Value = "x" + st.Value
		assert.Equal(t, 401, get(srv, "/auth/oidc/callback?code=c&state="+q.Get("state"), st).Code)
	})
}

func TestProviderDownAtFirstLogin(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	p.down = true
	srv := serve(t, NewOIDCWithOptions(p.options()).Register)
	assert.Equal(t, http.StatusServiceUnavailable, get(srv, "/auth/oidc").Code)

	p.mu.Lock()
	p.down = false
	p.mu.Unlock()
	st, q := start(t, srv, "/")
	assert.NotEmpty(t, q.Get("state"), "read again once the provider answers")

	p.mu.Lock()
	p.down = true
	p.mu.Unlock()
	p.grant("c", q, nil)
	assert.Equal(t, http.StatusSeeOther, get(srv, "/auth/oidc/callback?code=c&state="+q.Get("state"), st).Code, "the document is kept")
}

func TestCallbackWithProviderDown(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	first := serve(t, NewOIDCWithOptions(p.options()).Register)
	st, q := start(t, first, "/")

	p.mu.Lock()
	p.down = true
	p.mu.Unlock()
	second := serve(t, NewOIDCWithOptions(p.options()).Register)
	assert.Equal(t, http.StatusServiceUnavailable, get(second, "/auth/oidc/callback?code=c&state="+q.Get("state"), st).Code)
}

func TestBadDiscovery(t *testing.T) {
	withSession(t)
	for name, mod := range map[string]func(p *idp){
		"another issuer":     func(p *idp) { p.doc["issuer"] = "https://other" },
		"no token endpoint":  func(p *idp) { delete(p.doc, "token_endpoint") },
		"jwks not a url":     func(p *idp) { p.doc["jwks_uri"] = "not a url" },
		"provider unreached": func(p *idp) { p.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			p := newIDP(t)
			mod(p)
			srv := serve(t, NewOIDCWithOptions(p.options()).Register)
			assert.Equal(t, http.StatusServiceUnavailable, get(srv, "/auth/oidc").Code)
		})
	}
}

func TestDisabledWiresNothing(t *testing.T) {
	o := (&idp{Server: &httptest.Server{URL: "https://idp"}}).options()
	o.Enabled = false
	srv := serve(t, NewOIDCWithOptions(o).Register)
	assert.Equal(t, 404, get(srv, "/auth/oidc").Code)
}

func TestRegisterRefusesABadConfig(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY", "short")
	config.Load()
	good := func() *Options {
		return &Options{Enabled: true, Issuer: "https://idp", ClientId: "svc", RedirectUrl: "https://svc.test/auth/oidc/callback"}
	}
	for name, mod := range map[string]func(*Options){
		"no issuer":             func(o *Options) { o.Issuer = "" },
		"no client":             func(o *Options) { o.ClientId = "" },
		"no redirect":           func(o *Options) { o.RedirectUrl = "" },
		"redirect elsewhere":    func(o *Options) { o.RedirectUrl = "https://svc.test/callback" },
		"redirect not a url":    func(o *Options) { o.RedirectUrl = "://x" },
		"session key too short": func(o *Options) {},
	} {
		t.Run(name, func(t *testing.T) {
			o := good()
			mod(o)
			assert.Error(t, NewOIDCWithOptions(o).Register(context.Background(), echo.NewServerWithOptions(context.Background(), &echo.Options{})))
		})
	}
}

func TestAllowed(t *testing.T) {
	assert.True(t, allowed("a@x.test", nil))
	assert.True(t, allowed("a@X.test", []string{"y.test", "x.test"}))
	assert.False(t, allowed("a@x.test.evil", []string{"x.test"}))
	assert.False(t, allowed("a", []string{"x.test"}))
}

func TestRegisterReadsTheConfig(t *testing.T) {
	withSession(t)
	p := newIDP(t)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_OIDC_ENABLED", "true")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_OIDC_ISSUER", p.URL)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_OIDC_CLIENT__ID", "svc")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_OIDC_REDIRECT__URL", "https://svc.test/auth/oidc/callback")
	config.Load()

	srv := serve(t, Register)
	_, q := start(t, srv, "/")
	assert.Equal(t, "openid email profile", q.Get("scope"), "default scopes")
}

func TestNewOIDCWithConfigPath(t *testing.T) {
	ConfigAdd("app.sso")
	t.Cleanup(config.Load)
	t.Setenv("APP_SSO_CLIENT__ID", "app")
	config.Load()

	o, err := NewOIDCWithConfigPath("app.sso")
	require.NoError(t, err)
	assert.Equal(t, "app", o.options.ClientId)
}

func TestConstructorsReturnTheConfigError(t *testing.T) {
	ConfigAdd("app.broken")
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_OIDC_ENABLED", "maybe")
	t.Setenv("APP_BROKEN_ENABLED", "maybe")
	config.Load()

	_, err := NewOIDC()
	assert.Error(t, err)
	_, err = NewOIDCWithConfigPath("app.broken")
	assert.Error(t, err)
	assert.Error(t, Register(context.Background(), &echo.Server{}))
}
