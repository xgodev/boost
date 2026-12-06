package password

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

const sessionKey = "0123456789abcdef0123456789abcdef"

func withSession(t *testing.T) {
	t.Helper()
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY", sessionKey)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_SECURE", "false")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_MAX__AGE", "12h")
	config.Load()
}

// fast is a cheap hash, so the tests do not pay the production cost.
func fast(password string) string {
	return hash(password, []byte("0123456789abcdef"), 1024, 8, 1)
}

func options() *Options {
	return &Options{
		Enabled:   true,
		Users:     []string{"ana@corp.test:" + fast("pw-ana"), "bob@corp.test:" + fast("pw-bob")},
		Basic:     true,
		Form:      true,
		SkipPaths: []string{"/health"},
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
		return c.String(http.StatusOK, id.Method+"|"+id.Subject+"|"+id.Email)
	}
	srv.GET("/me", who)
	srv.GET("/health", who)
	return srv
}

func do(srv *echo.Server, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.Instance().ServeHTTP(rec, req)
	return rec
}

func basicReq(user, pw string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req.SetBasicAuth(user, pw)
	return req
}

func formReq(v url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, loginPath, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestBasic(t *testing.T) {
	withSession(t)
	srv := serve(t, NewPasswordWithOptions(options()).Register)

	rec := do(srv, basicReq("ana@corp.test", "pw-ana"))
	assert.Equal(t, 200, rec.Code)
	assert.Equal(t, "password|ana@corp.test|ana@corp.test", rec.Body.String())
	assert.Equal(t, 200, do(srv, basicReq("BOB@corp.test", "pw-bob")).Code, "the email is case-insensitive")

	for name, req := range map[string]*http.Request{
		"wrong password": basicReq("ana@corp.test", "pw-bob"),
		"unknown user":   basicReq("eve@corp.test", "pw-ana"),
	} {
		rec := do(srv, req)
		assert.Equal(t, 401, rec.Code, name)
		assert.Contains(t, rec.Body.String(), refused, name)
	}
	assert.Equal(t, "anonymous", do(srv, httptest.NewRequest(http.MethodGet, "/health", nil)).Body.String())
}

func TestForm(t *testing.T) {
	withSession(t)
	srv := serve(t, NewPasswordWithOptions(options()).Register)

	rec := do(srv, formReq(url.Values{"email": {"ana@corp.test"}, "password": {"pw-ana"}, "next": {"/chat"}}))
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	assert.Equal(t, "/chat", rec.Header().Get("Location"))
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.True(t, cookies[0].HttpOnly)

	me := httptest.NewRequest(http.MethodGet, "/me", nil)
	me.AddCookie(cookies[0])
	assert.Equal(t, "password|ana@corp.test|ana@corp.test", do(srv, me).Body.String())

	rec = do(srv, formReq(url.Values{"email": {"ana@corp.test"}, "password": {"pw-ana"}, "next": {"https://evil.test"}}))
	assert.Equal(t, "/", rec.Header().Get("Location"), "never sent to another site")

	rec = do(srv, formReq(url.Values{"email": {"ana@corp.test"}, "password": {"nope"}}))
	assert.Equal(t, 401, rec.Code)
	assert.Empty(t, rec.Result().Cookies())

	methods := do(srv, httptest.NewRequest(http.MethodGet, "/auth/methods", nil))
	assert.JSONEq(t, `{"methods":[{"name":"password","url":"/auth/password","form":true}]}`, methods.Body.String())
}

func TestBasicOnly(t *testing.T) {
	o := options()
	o.Form = false
	srv := serve(t, NewPasswordWithOptions(o).Register)
	assert.Equal(t, 200, do(srv, basicReq("ana@corp.test", "pw-ana")).Code)
	rec := do(srv, formReq(url.Values{"email": {"ana@corp.test"}, "password": {"pw-ana"}}))
	assert.Equal(t, 401, rec.Code, "no form: the post is just an unauthenticated request")
	assert.Empty(t, rec.Result().Cookies())
	rec = do(srv, httptest.NewRequest(http.MethodGet, "/me", nil))
	assert.Equal(t, 401, rec.Code)
	assert.Contains(t, rec.Body.String(), "missing basic credentials")
}

func TestFormOnlyIgnoresBasic(t *testing.T) {
	withSession(t)
	o := options()
	o.Basic = false
	srv := serve(t, NewPasswordWithOptions(o).Register)
	assert.Equal(t, 401, do(srv, basicReq("ana@corp.test", "pw-ana")).Code)
}

func TestUsersFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users")
	require.NoError(t, os.WriteFile(path, []byte("# local users\n\ncarol@corp.test:"+fast("pw-carol")+"\n"), 0o600))
	o := options()
	o.Users, o.File, o.Form = nil, path, false
	srv := serve(t, NewPasswordWithOptions(o).Register)
	assert.Equal(t, 200, do(srv, basicReq("carol@corp.test", "pw-carol")).Code)
}

func TestDisabledWiresNothing(t *testing.T) {
	o := options()
	o.Enabled = false
	srv := serve(t, NewPasswordWithOptions(o).Register)
	assert.Equal(t, "anonymous", do(srv, basicReq("ana@corp.test", "nope")).Body.String())
}

func TestRegisterRefusesABadConfig(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY", "short")
	config.Load()
	for name, mod := range map[string]func(*Options){
		"neither basic nor form": func(o *Options) { o.Basic, o.Form = false, false },
		"no users":               func(o *Options) { o.Users = nil },
		"missing file":           func(o *Options) { o.File = filepath.Join(t.TempDir(), "none") },
		"no separator":           func(o *Options) { o.Users = []string{"ana"} },
		"no email":               func(o *Options) { o.Users = []string{":" + fast("x")} },
		"not scrypt":             func(o *Options) { o.Users = []string{"ana@corp.test:bcrypt$x"} },
		"bad N":                  func(o *Options) { o.Users = []string{"ana@corp.test:scrypt$x$8$1$c2FsdA$a2V5"} },
		"N not a power of two":   func(o *Options) { o.Users = []string{"ana@corp.test:scrypt$1000$8$1$c2FsdA$a2V5"} },
		"bad salt":               func(o *Options) { o.Users = []string{"ana@corp.test:scrypt$1024$8$1$!!$a2V5"} },
		"bad key":                func(o *Options) { o.Users = []string{"ana@corp.test:scrypt$1024$8$1$c2FsdA$"} },
		"form without session":   func(o *Options) {},
	} {
		t.Run(name, func(t *testing.T) {
			o := options()
			mod(o)
			assert.Error(t, NewPasswordWithOptions(o).Register(context.Background(), echo.NewServerWithOptions(context.Background(), &echo.Options{})))
		})
	}
}

func TestHash(t *testing.T) {
	h := Hash("pw")
	assert.True(t, strings.HasPrefix(h, "scrypt$32768$8$1$"), h)
	assert.NotEqual(t, h, Hash("pw"), "every hash has its own salt")
	d, err := parse(h)
	require.NoError(t, err)
	assert.True(t, d.matches("pw"))
	assert.False(t, d.matches("pW"))
	assert.False(t, decoy().matches("decoy-not"))
}

func TestRegisterReadsTheConfig(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_PASSWORD_ENABLED", "true")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_PASSWORD_FORM", "false")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_PASSWORD_USERS", "ana@corp.test:"+fast("pw-ana"))
	config.Load()

	srv := serve(t, Register)
	assert.Equal(t, 200, do(srv, basicReq("ana@corp.test", "pw-ana")).Code)
	assert.Equal(t, "anonymous", do(srv, httptest.NewRequest(http.MethodGet, "/health", nil)).Body.String(), "/health is skipped by default")
}

func TestNewPasswordWithConfigPath(t *testing.T) {
	ConfigAdd("app.users")
	t.Cleanup(config.Load)
	t.Setenv("APP_USERS_FILE", "/run/secrets/users")
	config.Load()

	p, err := NewPasswordWithConfigPath("app.users")
	require.NoError(t, err)
	assert.Equal(t, "/run/secrets/users", p.options.File)
}

func TestConstructorsReturnTheConfigError(t *testing.T) {
	ConfigAdd("app.broken")
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_PASSWORD_ENABLED", "maybe")
	t.Setenv("APP_BROKEN_ENABLED", "maybe")
	config.Load()

	_, err := NewPassword()
	assert.Error(t, err)
	_, err = NewPasswordWithConfigPath("app.broken")
	assert.Error(t, err)
	assert.Error(t, Register(context.Background(), &echo.Server{}))
}
