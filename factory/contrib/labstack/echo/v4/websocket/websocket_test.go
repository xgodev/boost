package websocket

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	e "github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/config"
)

func TestMain(m *testing.M) {
	boost.Start()
	os.Exit(m.Run())
}

// login is a method that accepts the header X-User and refuses X-User: bad.
func login(ctx context.Context, srv *echo.Server) error {
	auth.Add(ctx, srv, auth.Method{Name: "test", Missing: "missing X-User", Authenticate: func(c e.Context) (*identity.Identity, error) {
		u := c.Request().Header.Get("X-User")
		switch u {
		case "":
			return nil, nil
		case "bad":
			return nil, errors.New("refused")
		}
		return &identity.Identity{Subject: u}, nil
	}})
	return nil
}

// greet answers every message with the caller's subject and the message.
func greet(ctx context.Context, conn *websocket.Conn) error {
	id, _ := identity.FromContext(ctx)
	for {
		_, msg, err := conn.Read(ctx)
		if err != nil {
			return nil
		}
		if string(msg) == "fail" {
			return errors.New("boom")
		}
		if err := conn.Write(ctx, websocket.MessageText, []byte(id.Subject+":"+string(msg))); err != nil {
			return nil
		}
	}
}

func serve(t *testing.T, o *Options, plugins ...echo.Plugin) *httptest.Server {
	t.Helper()
	srv := echo.NewServerWithOptions(context.Background(), &echo.Options{}, plugins...)
	HandleWithOptions(srv, "/ws/:room", greet, o)
	hs := httptest.NewServer(srv.Instance())
	t.Cleanup(hs.Close)
	return hs
}

func dial(t *testing.T, hs *httptest.Server, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/ws/lobby", &websocket.DialOptions{HTTPHeader: header})
}

func roundTrip(t *testing.T, conn *websocket.Conn, msg string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, conn.Write(ctx, websocket.MessageText, []byte(msg)))
	_, got, err := conn.Read(ctx)
	return string(got), err
}

func TestLoggedIn(t *testing.T) {
	hs := serve(t, &Options{}, login)
	conn, _, err := dial(t, hs, http.Header{"X-User": {"ana"}})
	require.NoError(t, err)
	got, err := roundTrip(t, conn, "hi")
	require.NoError(t, err)
	assert.Equal(t, "ana:hi", got)
	require.NoError(t, conn.Close(websocket.StatusNormalClosure, ""))
}

func TestNotLoggedInClosesWith4401(t *testing.T) {
	hs := serve(t, &Options{}, login)
	for name, header := range map[string]http.Header{"no credentials": nil, "refused credentials": {"X-User": {"bad"}}} {
		t.Run(name, func(t *testing.T) {
			conn, _, err := dial(t, hs, header)
			require.NoError(t, err, "the handshake is accepted so the browser can read why it is closed")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _, err = conn.Read(ctx)
			assert.Equal(t, CloseUnauthorized, websocket.CloseStatus(err))
		})
	}
}

func TestOtherRoutesStill401(t *testing.T) {
	srv := echo.NewServerWithOptions(context.Background(), &echo.Options{}, login)
	srv.Instance().HTTPErrorHandler = echo.ErrorHandlerJSON
	HandleWithOptions(srv, "/ws", greet, &Options{})
	srv.GET("/api", func(c e.Context) error { return c.NoContent(200) })
	rec := httptest.NewRecorder()
	srv.Instance().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api", nil))
	assert.Equal(t, 401, rec.Code)
}

func TestHandlerErrorCloses1011(t *testing.T) {
	hs := serve(t, &Options{}, login)
	conn, _, err := dial(t, hs, http.Header{"X-User": {"ana"}})
	require.NoError(t, err)
	_, err = roundTrip(t, conn, "fail")
	assert.Equal(t, websocket.StatusInternalError, websocket.CloseStatus(err))
}

func TestHandlerEndsNormally(t *testing.T) {
	srv := echo.NewServerWithOptions(context.Background(), &echo.Options{})
	HandleWithOptions(srv, "/ws/:room", func(ctx context.Context, conn *websocket.Conn) error { return nil }, &Options{})
	hs := httptest.NewServer(srv.Instance())
	t.Cleanup(hs.Close)
	conn, _, err := dial(t, hs, nil)
	require.NoError(t, err)
	_, _, err = conn.Read(context.Background())
	assert.Equal(t, websocket.StatusNormalClosure, websocket.CloseStatus(err))
}

func TestOrigin(t *testing.T) {
	hs := serve(t, &Options{OriginPatterns: []string{"*.corp.test"}}, login)
	_, res, err := dial(t, hs, http.Header{"X-User": {"ana"}, "Origin": {"https://evil.test"}})
	require.Error(t, err)
	assert.Equal(t, http.StatusForbidden, res.StatusCode)

	conn, _, err := dial(t, hs, http.Header{"X-User": {"ana"}, "Origin": {"https://chat.corp.test"}})
	require.NoError(t, err)
	_ = conn.CloseNow()
}

func TestHandleReadsTheConfig(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_WEBSOCKET_ORIGIN__PATTERNS", "*.corp.test")
	t.Setenv("BOOST_FACTORY_ECHO_WEBSOCKET_COMPRESSION", "true")
	config.Load()
	srv := echo.NewServerWithOptions(context.Background(), &echo.Options{})
	require.NoError(t, Handle(srv, "/ws/:room", greet))
	hs := httptest.NewServer(srv.Instance())
	t.Cleanup(hs.Close)
	conn, _, err := dial(t, hs, http.Header{"Origin": {"https://chat.corp.test"}})
	require.NoError(t, err)
	_ = conn.CloseNow()

	o, err := NewOptionsWithPath("boost.factory.echo.websocket")
	require.NoError(t, err)
	assert.Equal(t, []string{"*.corp.test"}, o.OriginPatterns)
	assert.True(t, o.Compression)
}

func TestHandleReturnsTheConfigError(t *testing.T) {
	t.Cleanup(config.Load)
	t.Setenv("BOOST_FACTORY_ECHO_WEBSOCKET_COMPRESSION", "maybe")
	config.Load()
	assert.Error(t, Handle(echo.NewServerWithOptions(context.Background(), &echo.Options{}), "/ws", greet))
}
