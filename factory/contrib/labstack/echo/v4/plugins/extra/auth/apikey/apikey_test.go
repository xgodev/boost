package apikey

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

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

func options() *Options {
	return &Options{
		Enabled:     true,
		Header:      "X-Api-Key",
		Keys:        []string{Hash("billing", "secret-1"), Hash("crm", "secret-2")},
		ActAsHeader: "X-Act-As",
		SkipPaths:   []string{"/health"},
	}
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
		return c.String(http.StatusOK, strings.Join([]string{id.Method, id.Client, id.Subject, id.Email}, "|"))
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

func TestAPIKey(t *testing.T) {
	srv := serve(t, NewAPIKeyWithOptions(options()).Register)

	cases := []struct {
		name    string
		path    string
		headers []string
		code    int
		want    string
	}{
		{"valid key", "/me", []string{"X-Api-Key", "secret-1"}, 200, "apikey|billing|billing|"},
		{"second key", "/me", []string{"X-Api-Key", "secret-2"}, 200, "apikey|crm|crm|"},
		{"acts for a user", "/me", []string{"X-Api-Key", "secret-2", "X-Act-As", "ana@corp.test"}, 200, "apikey|crm|ana@corp.test|ana@corp.test"},
		{"acts for a user id", "/me", []string{"X-Api-Key", "secret-2", "X-Act-As", "u-7"}, 200, "apikey|crm|u-7|"},
		{"skip path", "/health", nil, 200, "anonymous"},
		{"no key", "/me", nil, 401, ""},
		{"wrong key", "/me", []string{"X-Api-Key", "secret-3"}, 401, ""},
		{"the hash is not the key", "/me", []string{"X-Api-Key", strings.TrimPrefix(Hash("billing", "secret-1"), "billing:")}, 401, ""},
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
}

func TestActAsOff(t *testing.T) {
	o := options()
	o.ActAsHeader = ""
	srv := serve(t, NewAPIKeyWithOptions(o).Register)
	assert.Equal(t, "apikey|crm|crm|", call(srv, "/me", "X-Api-Key", "secret-2", "X-Act-As", "ana@corp.test").Body.String())
}

func TestDisabledWiresNothing(t *testing.T) {
	o := options()
	o.Enabled = false
	srv := serve(t, NewAPIKeyWithOptions(o).Register)
	assert.Equal(t, "anonymous", call(srv, "/me").Body.String())
}

func TestRegisterRefusesABadConfig(t *testing.T) {
	for name, mod := range map[string]func(*Options){
		"no header":    func(o *Options) { o.Header = "" },
		"no keys":      func(o *Options) { o.Keys = nil },
		"no name":      func(o *Options) { o.Keys = []string{strings.TrimPrefix(Hash("x", "y"), "x")} },
		"not hex":      func(o *Options) { o.Keys = []string{"x:zz"} },
		"short hash":   func(o *Options) { o.Keys = []string{"x:abcd"} },
		"no separator": func(o *Options) { o.Keys = []string{"x"} },
	} {
		t.Run(name, func(t *testing.T) {
			o := options()
			mod(o)
			assert.Error(t, NewAPIKeyWithOptions(o).Register(context.Background(), &echo.Server{}))
		})
	}
}

func TestRegisterReadsTheConfig(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_APIKEY_ENABLED", "true")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_APIKEY_KEYS", Hash("billing", "secret-1")+","+Hash("crm", "secret-2"))
	config.Load()

	srv := serve(t, Register)
	assert.Equal(t, 401, call(srv, "/me").Code)
	assert.Equal(t, "anonymous", call(srv, "/health").Body.String(), "/health is skipped by default")
	assert.Equal(t, "apikey|crm|crm|", call(srv, "/me", "X-Api-Key", "secret-2").Body.String())
}

func TestNewAPIKeyWithConfigPath(t *testing.T) {
	ConfigAdd("app.keys")
	t.Cleanup(config.Load)
	t.Setenv("APP_KEYS_HEADER", "X-Key")
	config.Load()

	a, err := NewAPIKeyWithConfigPath("app.keys")
	require.NoError(t, err)
	assert.Equal(t, "X-Key", a.options.Header)
}

func TestConstructorsReturnTheConfigError(t *testing.T) {
	ConfigAdd("app.broken")
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_APIKEY_ENABLED", "maybe")
	t.Setenv("APP_BROKEN_ENABLED", "maybe")
	config.Load()

	_, err := NewAPIKey()
	assert.Error(t, err)
	_, err = NewAPIKeyWithConfigPath("app.broken")
	assert.Error(t, err)
	assert.Error(t, Register(context.Background(), &echo.Server{}))
}
