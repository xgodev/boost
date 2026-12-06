package header

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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

func serve(t *testing.T, plugin echo.Plugin) *echo.Server {
	t.Helper()
	srv := echo.NewServerWithOptions(context.Background(), &echo.Options{}, plugin)
	srv.Instance().HTTPErrorHandler = echo.ErrorHandlerJSON
	who := func(c e.Context) error {
		id, ok := identity.FromContext(c.Request().Context())
		if !ok {
			return c.String(http.StatusOK, "anonymous")
		}
		return c.String(http.StatusOK, strings.Join([]string{id.Method, id.Subject, id.Email, id.Name}, "|"))
	}
	srv.GET("/me", who)
	srv.GET("/health", who)
	return srv
}

func call(srv *echo.Server, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	srv.Instance().ServeHTTP(rec, req)
	return rec
}

func secretOptions() *Options {
	return &Options{
		Enabled:      true,
		Header:       "X-Forwarded-Email",
		SecretHeader: "X-Proxy-Secret",
		Secret:       "s3cret",
		SkipPaths:    []string{"/health"},
	}
}

func TestSecret(t *testing.T) {
	srv := serve(t, NewHeaderWithOptions(secretOptions()).Register)
	cases := []struct {
		name    string
		path    string
		headers []string
		code    int
		want    string
	}{
		{"proxy with the secret", "/me", []string{"X-Forwarded-Email", "ana@corp.test", "X-Proxy-Secret", "s3cret"}, 200, "header|ana@corp.test|ana@corp.test|"},
		{"prefix stripped", "/me", []string{"X-Forwarded-Email", "accounts.google.com:ana@corp.test", "X-Proxy-Secret", "s3cret"}, 200, "header|ana@corp.test|ana@corp.test|"},
		{"wrong secret", "/me", []string{"X-Forwarded-Email", "ana@corp.test", "X-Proxy-Secret", "nope"}, 401, ""},
		{"no secret", "/me", []string{"X-Forwarded-Email", "ana@corp.test"}, 401, ""},
		{"no header", "/me", nil, 401, ""},
		{"skip path", "/health", nil, 200, "anonymous"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := call(srv, tc.path, tc.headers...)
			assert.Equal(t, tc.code, rec.Code, rec.Body.String())
			if tc.code == 200 {
				assert.Equal(t, tc.want, rec.Body.String())
			}
		})
	}
	assert.Contains(t, call(srv, "/me").Body.String(), "missing X-Forwarded-Email")
}

func TestJWT(t *testing.T) {
	k, foreign := authtest.NewKey(t, "k1"), authtest.NewKey(t, "k9")
	jwks := authtest.NewJWKS(t, k)
	o := &Options{Enabled: true, Header: "X-Forwarded-Email", JwtHeader: "X-Proxy-Assertion", JwksUrl: jwks.URL, Issuer: "https://proxy", Audience: "svc", Leeway: time.Second}
	srv := serve(t, NewHeaderWithOptions(o).Register)

	claims := func(mod func(map[string]any)) map[string]any {
		c := map[string]any{"iss": "https://proxy", "aud": "svc", "sub": "u-1", "email": "ana@corp.test", "name": "Ana", "exp": time.Now().Add(time.Minute).Unix()}
		if mod != nil {
			mod(c)
		}
		return c
	}
	good := k.Sign(t, claims(nil))

	cases := []struct {
		name    string
		headers []string
		code    int
		want    string
	}{
		{"valid", []string{"X-Forwarded-Email", "ana@corp.test", "X-Proxy-Assertion", good}, 200, "header|u-1|ana@corp.test|Ana"},
		{"bearer prefix", []string{"X-Forwarded-Email", "ANA@corp.test", "X-Proxy-Assertion", "Bearer " + good}, 200, "header|u-1|ANA@corp.test|Ana"},
		{"no sub nor email in token", []string{"X-Forwarded-Email", "ana@corp.test", "X-Proxy-Assertion", k.Sign(t, claims(func(c map[string]any) { delete(c, "sub"); delete(c, "email") }))}, 200, "header|ana@corp.test|ana@corp.test|Ana"},
		{"email differs from token", []string{"X-Forwarded-Email", "bob@corp.test", "X-Proxy-Assertion", good}, 401, ""},
		{"no token", []string{"X-Forwarded-Email", "ana@corp.test"}, 401, ""},
		{"expired", []string{"X-Forwarded-Email", "ana@corp.test", "X-Proxy-Assertion", k.Sign(t, claims(func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }))}, 401, ""},
		{"foreign key", []string{"X-Forwarded-Email", "ana@corp.test", "X-Proxy-Assertion", foreign.Sign(t, claims(nil))}, 401, ""},
		{"wrong audience", []string{"X-Forwarded-Email", "ana@corp.test", "X-Proxy-Assertion", k.Sign(t, claims(func(c map[string]any) { c["aud"] = "other" }))}, 401, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := call(srv, "/me", tc.headers...)
			assert.Equal(t, tc.code, rec.Code, rec.Body.String())
			if tc.code == 200 {
				assert.Equal(t, tc.want, rec.Body.String())
			}
		})
	}
}

func TestSecretAndJWT(t *testing.T) {
	k := authtest.NewKey(t, "k1")
	jwks := authtest.NewJWKS(t, k)
	o := secretOptions()
	o.JwtHeader, o.JwksUrl, o.Issuer, o.Audience = "X-Proxy-Assertion", jwks.URL, "https://proxy", "svc"
	srv := serve(t, NewHeaderWithOptions(o).Register)
	tok := k.Sign(t, map[string]any{"iss": "https://proxy", "aud": "svc", "sub": "u-1", "exp": time.Now().Add(time.Minute).Unix()})

	assert.Equal(t, 200, call(srv, "/me", "X-Forwarded-Email", "ana@corp.test", "X-Proxy-Secret", "s3cret", "X-Proxy-Assertion", tok).Code)
	assert.Equal(t, 401, call(srv, "/me", "X-Forwarded-Email", "ana@corp.test", "X-Proxy-Assertion", tok).Code, "the token does not replace the secret")
}

func TestDisabledWiresNothing(t *testing.T) {
	o := secretOptions()
	o.Enabled = false
	srv := serve(t, NewHeaderWithOptions(o).Register)
	assert.Equal(t, "anonymous", call(srv, "/me", "X-Forwarded-Email", "ana@corp.test").Body.String())
}

func TestRegisterRefusesABadConfig(t *testing.T) {
	for name, mod := range map[string]func(*Options){
		"no header":                 func(o *Options) { o.Header = "" },
		"neither secret nor jwt":    func(o *Options) { o.Secret = "" },
		"secret without its header": func(o *Options) { o.SecretHeader = "" },
		"jwt without jwks":          func(o *Options) { o.JwtHeader, o.Issuer, o.Audience = "X-A", "i", "a" },
		"jwt without issuer":        func(o *Options) { o.JwtHeader, o.JwksUrl, o.Audience = "X-A", "http://x", "a" },
		"jwt without audience":      func(o *Options) { o.JwtHeader, o.JwksUrl, o.Issuer = "X-A", "http://x", "i" },
		"jwks that is not a url":    func(o *Options) { o.JwtHeader, o.JwksUrl, o.Issuer, o.Audience = "X-A", "not a url", "i", "a" },
	} {
		t.Run(name, func(t *testing.T) {
			o := secretOptions()
			mod(o)
			assert.Error(t, NewHeaderWithOptions(o).Register(context.Background(), &echo.Server{}))
		})
	}
}

func TestRegisterReadsTheConfig(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_HEADER_ENABLED", "true")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_HEADER_SECRET", "s3cret")
	config.Load()

	srv := serve(t, Register)
	assert.Equal(t, 401, call(srv, "/me", "X-Forwarded-Email", "ana@corp.test").Code)
	assert.Equal(t, "anonymous", call(srv, "/health").Body.String(), "/health is skipped by default")
	assert.Equal(t, "header|ana@corp.test|ana@corp.test|", call(srv, "/me", "X-Forwarded-Email", "ana@corp.test", "X-Proxy-Secret", "s3cret").Body.String())
}

func TestNewHeaderWithConfigPath(t *testing.T) {
	ConfigAdd("app.proxy")
	t.Cleanup(config.Load)
	t.Setenv("APP_PROXY_HEADER", "X-User")
	config.Load()

	h, err := NewHeaderWithConfigPath("app.proxy")
	require.NoError(t, err)
	assert.Equal(t, "X-User", h.options.Header)
}

func TestConstructorsReturnTheConfigError(t *testing.T) {
	ConfigAdd("app.broken")
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_HEADER_ENABLED", "maybe")
	t.Setenv("APP_BROKEN_ENABLED", "maybe")
	config.Load()

	_, err := NewHeader()
	assert.Error(t, err)
	_, err = NewHeaderWithConfigPath("app.broken")
	assert.Error(t, err)
	assert.Error(t, Register(context.Background(), &echo.Server{}))
}
