package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/config"
)

const testKey = "0123456789abcdef0123456789abcdef"

func TestMain(m *testing.M) {
	boost.Start()
	os.Exit(m.Run())
}

// withSession sets the session config for the test.
func withSession(t *testing.T, key string) {
	t.Helper()
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY", key)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_SECURE", "false")
	// the loaded config keeps what an earlier test set: set every key read
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_MAX__AGE", "12h")
	config.Load()
}

// header is a method that accepts the header X-Test: ok and refuses any
// other value.
func header(name string) Method {
	return Method{
		Name: name,
		Authenticate: func(c e.Context) (*identity.Identity, error) {
			switch c.Request().Header.Get("X-" + name) {
			case "":
				return nil, nil
			case "ok":
				return &identity.Identity{Subject: name + "-user"}, nil
			default:
				return nil, errors.Unauthorizedf("bad %s", name)
			}
		},
		Missing:   "missing " + name,
		SkipPaths: []string{"/health"},
	}
}

func newServer(t *testing.T) *echo.Server {
	t.Helper()
	srv := echo.NewServerWithOptions(context.Background(), &echo.Options{})
	srv.Instance().HTTPErrorHandler = echo.ErrorHandlerJSON
	who := func(c e.Context) error {
		id, ok := identity.FromContext(c.Request().Context())
		if !ok {
			return c.String(http.StatusOK, "anonymous")
		}
		return c.String(http.StatusOK, id.Method+":"+id.Subject)
	}
	srv.GET("/me", who)
	srv.GET("/health", who)
	srv.GET("/ws", func(c e.Context) error {
		return c.String(http.StatusOK, map[bool]string{true: "refused", false: "accepted"}[Refused(c.Request().Context())])
	})
	return srv
}

func do(srv *echo.Server, method, path string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	srv.Instance().ServeHTTP(rec, req)
	return rec
}

func message(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	var body struct{ Message string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body.Message
}

func TestChain(t *testing.T) {
	srv := newServer(t)
	Add(context.Background(), srv, header("a"))

	assert.Equal(t, "missing a", message(t, do(srv, "GET", "/me", nil)), "one method: its own message")
	assert.Equal(t, "a:a-user", do(srv, "GET", "/me", map[string]string{"X-a": "ok"}).Body.String())
	assert.Equal(t, "bad a", message(t, do(srv, "GET", "/me", map[string]string{"X-a": "no"})))
	assert.Equal(t, "anonymous", do(srv, "GET", "/health", nil).Body.String(), "skip path")

	b := header("b")
	b.SkipPaths = []string{"/other"}
	Add(context.Background(), srv, b)
	assert.Equal(t, missingCredentials, message(t, do(srv, "GET", "/me", nil)), "two methods: a generic message")
	assert.Equal(t, "b:b-user", do(srv, "GET", "/me", map[string]string{"X-b": "ok"}).Body.String())
	assert.Equal(t, "bad a", message(t, do(srv, "GET", "/me", map[string]string{"X-a": "no", "X-b": "ok"})),
		"the first method that finds its credentials decides")
	assert.Equal(t, "anonymous", do(srv, "GET", "/health", nil).Body.String(), "skip paths add up")
}

func TestMethodKeepsItsOwnName(t *testing.T) {
	srv := newServer(t)
	m := header("a")
	inner := m.Authenticate
	m.Authenticate = func(c e.Context) (*identity.Identity, error) {
		id, err := inner(c)
		if id != nil {
			id.Method = "custom"
		}
		return id, err
	}
	Add(context.Background(), srv, m)
	assert.Equal(t, "custom:a-user", do(srv, "GET", "/me", map[string]string{"X-a": "ok"}).Body.String())
}

func TestWebSocketRouteIsMarkedRefused(t *testing.T) {
	srv := newServer(t)
	WebSocketRoute(srv, "/ws")
	Add(context.Background(), srv, header("a"))

	assert.Equal(t, "refused", do(srv, "GET", "/ws", nil).Body.String())
	assert.Equal(t, "refused", do(srv, "GET", "/ws", map[string]string{"X-a": "no"}).Body.String())
	assert.Equal(t, "accepted", do(srv, "GET", "/ws", map[string]string{"X-a": "ok"}).Body.String())
	assert.False(t, Refused(context.Background()))
}

func TestLoginNeedsASessionKey(t *testing.T) {
	withSession(t, "short")
	_, err := AddLogin(context.Background(), newServer(t), Method{Name: "x", Login: "/auth/x"})
	assert.ErrorContains(t, err, "32 bytes")
}

func TestLoginReturnsTheConfigError(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_SESSION_MAX__AGE", "soon")
	config.Load()
	_, err := AddLogin(context.Background(), newServer(t), Method{Name: "x", Login: "/auth/x"})
	assert.Error(t, err)
}

func TestSessionNeedsAPositiveMaxAge(t *testing.T) {
	_, err := newSession(&SessionOptions{Key: testKey})
	assert.Error(t, err)
}

func TestSession(t *testing.T) {
	withSession(t, testKey)
	srv := newServer(t)
	h, err := AddLogin(context.Background(), srv, Method{Name: "pw", Login: "/auth/pw", Form: true})
	require.NoError(t, err)
	_, err = AddLogin(context.Background(), srv, Method{Name: "idp", Login: "/auth/idp"})
	require.NoError(t, err)
	srv.GET("/auth/pw", func(c e.Context) error {
		return h.Login(c, identity.Identity{Subject: "u-1", Email: "u@x.test", Method: "pw", Claims: map[string]any{"big": "x"}}, c.QueryParam("next"))
	})
	srv.GET("/auth/idp/callback", func(c e.Context) error { return c.NoContent(http.StatusOK) })
	h.Public("/auth/idp/callback")

	assert.Equal(t, "not logged in", message(t, do(srv, "GET", "/me", nil)))
	assert.Equal(t, http.StatusOK, do(srv, "GET", "/auth/idp/callback", nil).Code, "a public route of a method")

	methods := do(srv, "GET", "/auth/methods", nil)
	assert.Equal(t, http.StatusOK, methods.Code)
	assert.JSONEq(t, `{"methods":[{"name":"pw","url":"/auth/pw","form":true},{"name":"idp","url":"/auth/idp"}]}`, methods.Body.String())

	login := do(srv, "GET", "/auth/pw?next=/chat", nil)
	assert.Equal(t, http.StatusSeeOther, login.Code)
	assert.Equal(t, "/chat", login.Header().Get("Location"))
	cookie := login.Result().Cookies()[0]
	assert.Equal(t, "boost_session", cookie.Name)
	assert.True(t, cookie.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	assert.Equal(t, int((12 * time.Hour).Seconds()), cookie.MaxAge)

	assert.Equal(t, "pw:u-1", do(srv, "GET", "/me", nil, cookie).Body.String())
	me := do(srv, "GET", "/auth/me", nil, cookie)
	assert.JSONEq(t, `{"subject":"u-1","email":"u@x.test","method":"pw"}`, me.Body.String(), "claims stay out of the session")

	tampered := *cookie
	tampered.Value = strings.Replace(cookie.Value, ".", "x.", 1)
	assert.Equal(t, "not logged in", message(t, do(srv, "GET", "/me", nil, &tampered)))

	logout := do(srv, "POST", "/auth/logout", nil, cookie)
	assert.Equal(t, http.StatusNoContent, logout.Code)
	assert.Equal(t, -1, logout.Result().Cookies()[0].MaxAge)
	logout = do(srv, "GET", "/auth/logout", nil)
	assert.Equal(t, http.StatusSeeOther, logout.Code)
	assert.Equal(t, "/", logout.Header().Get("Location"))
}

func TestMeWithoutLogin(t *testing.T) {
	rec := httptest.NewRecorder()
	c := e.New().NewContext(httptest.NewRequest("GET", "/auth/me", nil), rec)
	assert.Error(t, me(c))
}

func TestSealAndOpen(t *testing.T) {
	s, err := newSession(&SessionOptions{Key: testKey, MaxAge: time.Hour})
	require.NoError(t, err)
	other, _ := newSession(&SessionOptions{Key: strings.Repeat("z", 32), MaxAge: time.Hour})

	sealed, err := s.seal("p", map[string]string{"a": "b"}, time.Minute)
	require.NoError(t, err)
	var got map[string]string
	require.NoError(t, s.open("p", sealed, &got))
	assert.Equal(t, "b", got["a"])

	_, err = s.seal("p", make(chan int), time.Minute)
	assert.Error(t, err, "a value JSON cannot hold")

	body, _, _ := strings.Cut(sealed, ".")
	forge := func(raw string) string {
		b := base64url(raw)
		return b + "." + base64url(string(s.mac("p", b)))
	}
	expired, _ := s.seal("p", 1, -time.Minute)
	for name, bad := range map[string]string{
		"no dot":            "abc",
		"bad base64 sig":    body + ".!!",
		"other purpose":     mustSeal(t, s, "q"),
		"other key":         mustSeal(t, other, "p"),
		"expired":           expired,
		"envelope not json": forge("not json"),
		"value not json":    forge(`{"e":99999999999,"v":"str"}`),
	} {
		assert.Error(t, s.open("p", bad, &got), name)
	}
}

func mustSeal(t *testing.T, s *session, purpose string) string {
	t.Helper()
	v, err := s.seal(purpose, map[string]string{}, time.Minute)
	require.NoError(t, err)
	return v
}

func TestState(t *testing.T) {
	withSession(t, testKey)
	srv := newServer(t)
	h, err := AddLogin(context.Background(), srv, Method{Name: "idp", Login: "/auth/idp"})
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	c := srv.Instance().NewContext(httptest.NewRequest("GET", "/auth/idp", nil), rec)
	require.NoError(t, h.SetState(c, "idp", "/auth/idp", map[string]string{"state": "s1"}, time.Minute))
	ck := rec.Result().Cookies()[0]
	assert.Equal(t, "boost_session_idp", ck.Name)
	assert.Equal(t, "/auth/idp", ck.Path)

	req := httptest.NewRequest("GET", "/auth/idp/callback", nil)
	req.AddCookie(ck)
	rec = httptest.NewRecorder()
	c = srv.Instance().NewContext(req, rec)
	var got map[string]string
	require.NoError(t, h.TakeState(c, "idp", "/auth/idp", &got))
	assert.Equal(t, "s1", got["state"])
	assert.Equal(t, -1, rec.Result().Cookies()[0].MaxAge, "a state is used once")

	c = srv.Instance().NewContext(httptest.NewRequest("GET", "/", nil), httptest.NewRecorder())
	assert.Error(t, h.TakeState(c, "idp", "/auth/idp", &got), "no cookie")
	assert.Error(t, h.SetState(c, "idp", "/", make(chan int), time.Minute))
}

func TestSealExported(t *testing.T) {
	withSession(t, testKey)
	h, err := AddLogin(context.Background(), newServer(t), Method{Name: "idp", Login: "/auth/idp"})
	require.NoError(t, err)
	sealed, err := h.Seal("relay", "next", time.Minute)
	require.NoError(t, err)
	var got string
	require.NoError(t, h.Open("relay", sealed, &got))
	assert.Equal(t, "next", got)
}

func TestNext(t *testing.T) {
	withSession(t, testKey)
	h, err := AddLogin(context.Background(), newServer(t), Method{Name: "idp", Login: "/auth/idp"})
	require.NoError(t, err)
	for next, want := range map[string]string{
		"/chat?x=1":           "/chat?x=1",
		"":                    "/",
		"https://evil.test/":  "/",
		"//evil.test/":        "/",
		"/\\evil.test/":       "/",
		"javascript:alert(1)": "/",
	} {
		assert.Equal(t, want, h.Next(next), next)
	}
}

func base64url(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}
