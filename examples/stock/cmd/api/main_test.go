package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	jwtgo "github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	natsserver "github.com/nats-io/nats-server/v2/test"
	natsgo "github.com/nats-io/nats.go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost"
	stockv1 "github.com/xgodev/boost/examples/stock/api/proto/stock/v1"
	"github.com/xgodev/boost/examples/stock/gen/builder/api"
	sqlclient "github.com/xgodev/boost/examples/stock/gen/client/database/sql"
	mongoclient "github.com/xgodev/boost/examples/stock/gen/client/github.com/xgodev/boost/factory/contrib/go.mongodb.org/mongo-driver/v2"
	"github.com/xgodev/boost/examples/stock/internal/pkg/domain/service/stock/reserver"
	mongofact "github.com/xgodev/boost/factory/contrib/go.mongodb.org/mongo-driver/v2"
	grpcserver "github.com/xgodev/boost/factory/contrib/google.golang.org/grpc/v1/server"
	boostecho "github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth/apikey"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth/password"
	boostws "github.com/xgodev/boost/factory/contrib/labstack/echo/v4/websocket"
	mcpserver "github.com/xgodev/boost/factory/contrib/modelcontextprotocol/go-sdk/v1/server"
	"github.com/xgodev/boost/wrapper/config"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.uber.org/fx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// TestMain boots boost: the servers read their config.
func TestMain(m *testing.M) {
	boost.Start()
	os.Exit(m.Run())
}

func serve(srv *boostecho.Server, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	srv.Instance().ServeHTTP(rec, req)
	return rec
}

// TestAPI builds app api from the generated Modules() once (the modules
// register themselves once per process) and calls each door without
// listening on a port. Each door works on its own items of the one memory
// stock: rest on tshirt and cap, grpc on pen, mcp on mug.
func TestAPI(t *testing.T) {
	var (
		rest    *boostecho.Server
		docs    *boostecho.Server
		grpcSrv *grpcserver.Server
		mcpSrv  *mcpserver.Server
		reserve reserver.Service
	)
	app := fx.New(append(api.Modules(), fx.NopLogger, fx.Populate(&rest, &grpcSrv, &mcpSrv, &reserve),
		fx.Invoke(fx.Annotate(func(srv *boostecho.Server) { docs = srv }, fx.ParamTags(`name:"docs"`))))...)
	require.NoError(t, app.Err())
	require.NotSame(t, rest, docs, "the docs server is its own echo instance, on its own port")

	t.Run("rest creates, finds and reserves", func(t *testing.T) {
		got := serve(rest, http.MethodGet, "/stocks/tshirt", "")
		assert.Equal(t, http.StatusOK, got.Code)
		assert.JSONEq(t, `{"sku":"tshirt","units":3}`, got.Body.String(), "the memory stock starts with its seed")

		created := serve(rest, http.MethodPost, "/stocks", `{"sku":"cap","units":1}`)
		assert.Equal(t, http.StatusCreated, created.Code)
		assert.JSONEq(t, `{"sku":"cap","units":1}`, created.Body.String())

		reserved := serve(rest, http.MethodPost, "/stocks/cap/reserve", "")
		assert.Equal(t, http.StatusOK, reserved.Code)
		assert.JSONEq(t, `{"sku":"cap","units":0}`, reserved.Body.String(), "the reservation answers what is left")
	})

	t.Run("rest answers each error kind with its status", func(t *testing.T) {
		for _, c := range []struct {
			name, method, target, body string
			status                     int
		}{
			{"unknown sku", http.MethodGet, "/stocks/nope", "", http.StatusNotFound},
			{"blank sku", http.MethodPost, "/stocks", `{"sku":"","units":1}`, http.StatusBadRequest},
			{"sku that is not a sku, created", http.MethodPost, "/stocks", `{"sku":"$gt","units":1}`, http.StatusBadRequest},
			{"sku that is not a sku, found", http.MethodGet, "/stocks/$gt", "", http.StatusBadRequest},
			{"sku that is not a sku, reserved", http.MethodPost, "/stocks/$ne/reserve", "", http.StatusBadRequest},
			{"sku in upper case", http.MethodGet, "/stocks/TSHIRT", "", http.StatusBadRequest},
			{"sku with a space", http.MethodGet, "/stocks/t%20shirt", "", http.StatusBadRequest},
			{"sku longer than 64", http.MethodGet, "/stocks/" + strings.Repeat("a", 65), "", http.StatusBadRequest},
			{"negative units", http.MethodPost, "/stocks", `{"sku":"hat","units":-1}`, http.StatusBadRequest},
			{"body that is not json", http.MethodPost, "/stocks", `{`, http.StatusBadRequest},
			{"sku already in stock", http.MethodPost, "/stocks", `{"sku":"tshirt","units":1}`, http.StatusConflict},
			{"sold out", http.MethodPost, "/stocks/cap/reserve", "", http.StatusConflict},
		} {
			t.Run(c.name, func(t *testing.T) {
				assert.Equal(t, c.status, serve(rest, c.method, c.target, c.body).Code)
			})
		}
	})

	t.Run("rest says once that an unknown sku is not in stock", func(t *testing.T) {
		var body struct {
			Message string `json:"message"`
		}
		require.NoError(t, json.Unmarshal(serve(rest, http.MethodGet, "/stocks/nope", "").Body.Bytes(), &body))
		assert.Equal(t, "nope is not in stock", body.Message)
	})

	t.Run("rest runs the plugins its @Server lists", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, serve(rest, http.MethodGet, "/health", "").Code)
		assert.Equal(t, http.StatusOK, serve(rest, http.MethodGet, "/metrics", "").Code)
		assert.NotEmpty(t, serve(rest, http.MethodGet, "/stocks/tshirt", "").Header().Get(echo.HeaderXRequestID), "requestId")
	})

	t.Run("docs serves the OpenAPI spec of the rest server", func(t *testing.T) {
		got := serve(docs, http.MethodGet, "/swagger/doc.json", "")
		require.Equal(t, http.StatusOK, got.Code)
		var spec struct {
			OpenAPI string                               `json:"openapi"`
			Paths   map[string]map[string]map[string]any `json:"paths"`
		}
		require.NoError(t, json.Unmarshal(got.Body.Bytes(), &spec))
		assert.Equal(t, "3.0.3", spec.OpenAPI)
		assert.Equal(t, "createStock", spec.Paths["/stocks"]["post"]["operationId"])
		assert.Equal(t, "findStock", spec.Paths["/stocks/{sku}"]["get"]["operationId"])
		assert.Equal(t, "reserveStock", spec.Paths["/stocks/{sku}/reserve"]["post"]["operationId"])
		assert.Equal(t, http.StatusOK, serve(docs, http.MethodGet, "/swagger/index.html", "").Code, "the swagger UI")

		assert.Equal(t, http.StatusNotFound, serve(rest, http.MethodGet, "/swagger/doc.json", "").Code, "the API port exposes no doc")
		assert.Equal(t, http.StatusNotFound, serve(rest, http.MethodGet, "/swagger/index.html", "").Code)
		assert.Equal(t, http.StatusNotFound, serve(docs, http.MethodGet, "/stocks/tshirt", "").Code, "the docs port serves no route")
	})

	t.Run("the services run in their middlewares", func(t *testing.T) {
		assert.Contains(t, reflect.TypeOf(reserve).Elem().PkgPath(), "gen/builder/middleware/",
			"every consumer receives the decorator builder generates for @Middleware")
		assert.GreaterOrEqual(t, opsTotal(t, "reserver.service.reserve"), 1.0, "the prometheus middleware counted the reservations")
		assert.GreaterOrEqual(t, opsTotal(t, "finder.service.find"), 1.0)
		assert.GreaterOrEqual(t, opsTotal(t, "creator.service.create"), 1.0)
	})

	t.Run("grpc finds and reserves", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, serve(rest, http.MethodPost, "/stocks", `{"sku":"pen","units":1}`).Code)

		lis := bufconn.Listen(1 << 20)
		go func() { _ = grpcSrv.Server().Serve(lis) }()
		t.Cleanup(grpcSrv.Server().Stop)

		conn, err := grpc.NewClient("passthrough:///bufnet",
			grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
			grpc.WithTransportCredentials(insecure.NewCredentials()))
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })

		ctx := context.Background()
		found, err := stockv1.NewStockFinderClient(conn).Find(ctx, &stockv1.FindRequest{Sku: "pen"})
		require.NoError(t, err)
		assert.Equal(t, int64(1), found.GetUnits())

		left, err := stockv1.NewStockReserverClient(conn).Reserve(ctx, &stockv1.ReserveRequest{Sku: "pen"})
		require.NoError(t, err)
		assert.Equal(t, int64(0), left.GetUnits())

		_, err = stockv1.NewStockReserverClient(conn).Reserve(ctx, &stockv1.ReserveRequest{Sku: "pen"})
		assert.Equal(t, codes.Aborted, status.Code(err), "a sold out item is a conflict: Aborted")

		_, err = stockv1.NewStockFinderClient(conn).Find(ctx, &stockv1.FindRequest{Sku: "nope"})
		assert.Equal(t, codes.NotFound, status.Code(err))
		assert.Equal(t, "nope is not in stock", status.Convert(err).Message())

		_, err = stockv1.NewStockFinderClient(conn).Find(ctx, &stockv1.FindRequest{Sku: "$gt"})
		assert.Equal(t, codes.InvalidArgument, status.Code(err), "a sku outside [a-z0-9-] never reaches the stock")
		_, err = stockv1.NewStockReserverClient(conn).Reserve(ctx, &stockv1.ReserveRequest{Sku: "$ne"})
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("mcp serves the find_stock tool", func(t *testing.T) {
		ctx := context.Background()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		serverSession, err := mcpSrv.Instance().Connect(ctx, serverTransport, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = serverSession.Close() })

		session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil).Connect(ctx, clientTransport, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = session.Close() })

		tools, err := session.ListTools(ctx, nil)
		require.NoError(t, err)
		require.Len(t, tools.Tools, 1)
		assert.Equal(t, "find_stock", tools.Tools[0].Name)
		assert.Equal(t, "Tells how many units of an item are in stock.", tools.Tools[0].Description, "the description is the handler's doc comment")

		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "find_stock", Arguments: map[string]any{"sku": "mug"}})
		require.NoError(t, err)
		assert.False(t, res.IsError)
		assert.Equal(t, map[string]any{"sku": "mug", "units": 1.0}, res.StructuredContent)

		res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "find_stock", Arguments: map[string]any{"sku": "nope"}})
		require.NoError(t, err)
		assert.True(t, res.IsError, "an unknown sku is a tool error")
		require.Len(t, res.Content, 1)
		assert.Equal(t, "nope is not in stock", res.Content[0].(*mcp.TextContent).Text)

		res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "find_stock", Arguments: map[string]any{"sku": "$gt"}})
		require.NoError(t, err)
		assert.True(t, res.IsError, "a sku outside [a-z0-9-] is a tool error")
		require.Len(t, res.Content, 1)
		assert.Equal(t, "$gt is not a sku: use 1 to 64 of a-z, 0-9 and -", res.Content[0].(*mcp.TextContent).Text)
	})

	t.Run("rest serves the websocket /stocks/watch", func(t *testing.T) {
		live := httptest.NewServer(rest.Instance())
		t.Cleanup(live.Close)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(live.URL, "http")+"/stocks/watch", nil)
		require.NoError(t, err)
		defer conn.CloseNow()
		for sku, want := range map[string]string{
			"tshirt": `{"sku":"tshirt","units":3}`,
			"nope":   `{"sku":"nope","message":"nope is not in stock"}`,
		} {
			require.NoError(t, conn.Write(ctx, websocket.MessageText, []byte(sku)))
			_, got, err := conn.Read(ctx)
			require.NoError(t, err)
			assert.JSONEq(t, want, string(got))
		}
		require.NoError(t, conn.Close(websocket.StatusNormalClosure, ""))
	})
}

const childEnv = "STOCK_EXAMPLE_CHILD"

// child runs test in a new process with env set: config is read once per
// process.
func child(t *testing.T, test string, env ...string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+test+"$", "-test.v")
	cmd.Env = append(append(os.Environ(), childEnv+"=1"), env...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	assert.Contains(t, string(out), "--- PASS: "+test)
}

// seedEnv sets the items the memory stock starts with
// (internal.pkg.datastore.stock.memory.seed, from its @Config Options).
const seedEnv = "INTERNAL_PKG_DATASTORE_STOCK_MEMORY_SEED"

// TestAPIConfig boots app api with the seed of the memory stock set from the
// environment.
func TestAPIConfig(t *testing.T) {
	child(t, "TestAPIConfigChild", seedEnv+"=hat=5")
}

// TestAPIConfigChild runs in the process TestAPIConfig starts.
func TestAPIConfigChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPIConfig")
	}

	var rest *boostecho.Server
	app := fx.New(append(api.Modules(), fx.NopLogger, fx.Populate(&rest))...)
	require.NoError(t, app.Err())

	assert.JSONEq(t, `{"sku":"hat","units":5}`, serve(rest, http.MethodGet, "/stocks/hat", "").Body.String())
	assert.Equal(t, http.StatusNotFound, serve(rest, http.MethodGet, "/stocks/tshirt", "").Code, "the env replaces the default seed")
}

// metricsEnv turns off the prometheus plugin the @Server of the rest server
// lists (boost.factory.echo.plugins.prometheus.enabled).
const metricsEnv = "BOOST_FACTORY_ECHO_PLUGINS_PROMETHEUS_ENABLED"

// TestAPIPluginOff boots app api with config turning off one plugin of its
// @Server: the others stay.
func TestAPIPluginOff(t *testing.T) {
	child(t, "TestAPIPluginOffChild", metricsEnv+"=false")
}

// TestAPIPluginOffChild runs in the process TestAPIPluginOff starts.
func TestAPIPluginOffChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPIPluginOff")
	}

	var rest *boostecho.Server
	app := fx.New(append(api.Modules(), fx.NopLogger, fx.Populate(&rest))...)
	require.NoError(t, app.Err())

	assert.Equal(t, http.StatusNotFound, serve(rest, http.MethodGet, "/metrics", "").Code, "prometheus is off")
	assert.Equal(t, http.StatusOK, serve(rest, http.MethodGet, "/health", "").Code, "health stays")
}

// jwtEnv turns on the jwt plugin the @Server of the rest server lists
// (boost.factory.echo.plugins.jwt.enabled, off by default).
const jwtEnv = "BOOST_FACTORY_ECHO_PLUGINS_JWT_ENABLED"

// TestAPIJWT boots app api with the jwt plugin on: a route outside the skip
// paths needs a Bearer token signed by a key of the JWKS.
func TestAPIJWT(t *testing.T) {
	child(t, "TestAPIJWTChild", jwtEnv+"=true")
}

// TestAPIJWTChild runs in the process TestAPIJWT starts. It serves the JWKS
// of one RSA key on httptest and points the plugin at it.
func TestAPIJWTChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPIJWT")
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	b64 := base64.RawURLEncoding.EncodeToString
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes()),
		}}}))
	}))
	defer jwks.Close()
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_JWT_JWKS__URL", jwks.URL)
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_JWT_ISSUER", "https://login.stock")
	t.Setenv("BOOST_FACTORY_ECHO_PLUGINS_JWT_AUDIENCE", "stock-api")
	config.Load()

	var rest *boostecho.Server
	app := fx.New(append(api.Modules(), fx.NopLogger, fx.Populate(&rest))...)
	require.NoError(t, app.Err())

	tok := jwtgo.NewWithClaims(jwtgo.SigningMethodRS256, jwtgo.MapClaims{
		"sub": "account-42", "iss": "https://login.stock", "aud": "stock-api",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	tok.Header["kid"] = "k1"
	signed, err := tok.SignedString(key)
	require.NoError(t, err)

	withToken := func(target, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
		rec := httptest.NewRecorder()
		rest.Instance().ServeHTTP(rec, req)
		return rec
	}

	assert.Equal(t, http.StatusUnauthorized, serve(rest, http.MethodGet, "/stocks/tshirt", "").Code, "no token")
	assert.Equal(t, http.StatusUnauthorized, withToken("/stocks/tshirt", signed+"x").Code, "bad signature")
	assert.JSONEq(t, `{"sku":"tshirt","units":3}`, withToken("/stocks/tshirt", signed).Body.String())
	assert.Equal(t, http.StatusOK, serve(rest, http.MethodGet, "/health", "").Code, "/health needs no token")
}

// loginEnv turns on two login methods the @Server of the rest server lists,
// together: an api key for systems and email and password for people, whose
// form login keeps a browser session signed with the session key.
var loginEnv = []string{
	"BOOST_FACTORY_ECHO_PLUGINS_APIKEY_ENABLED=true",
	"BOOST_FACTORY_ECHO_PLUGINS_APIKEY_KEYS=" + apikey.Hash("billing", "billing-key"),
	"BOOST_FACTORY_ECHO_PLUGINS_PASSWORD_ENABLED=true",
	"BOOST_FACTORY_ECHO_PLUGINS_PASSWORD_USERS=ana@stock.test:" + password.Hash("ana-password"),
	"BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY=" + strings.Repeat("k", 32),
}

// TestAPILogin boots app api with the apikey and password plugins on: a
// route outside the skip paths takes either, a browser logs in by the form
// and keeps a session, and the websocket opens only for a logged-in client.
func TestAPILogin(t *testing.T) {
	child(t, "TestAPILoginChild", loginEnv...)
}

// TestAPILoginChild runs in the process TestAPILogin starts.
func TestAPILoginChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPILogin")
	}

	var rest *boostecho.Server
	app := fx.New(append(api.Modules(), fx.NopLogger, fx.Populate(&rest))...)
	require.NoError(t, app.Err())

	call := func(method, target, body string, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		rest.Instance().ServeHTTP(rec, req)
		return rec
	}

	assert.Equal(t, http.StatusUnauthorized, call(http.MethodGet, "/stocks/tshirt", "").Code, "no login")
	assert.Equal(t, http.StatusOK, call(http.MethodGet, "/health", "").Code, "/health needs no login")
	assert.Equal(t, http.StatusOK, call(http.MethodGet, "/stocks/tshirt", "", "X-Api-Key", "billing-key").Code, "api key")
	assert.Equal(t, http.StatusUnauthorized, call(http.MethodGet, "/stocks/tshirt", "", "X-Api-Key", "other").Code, "unknown api key")
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("ana@stock.test:ana-password"))
	assert.Equal(t, http.StatusOK, call(http.MethodGet, "/stocks/tshirt", "", echo.HeaderAuthorization, basic).Code, "http basic")

	methods := call(http.MethodGet, "/auth/methods", "")
	require.Equal(t, http.StatusOK, methods.Code)
	assert.Contains(t, methods.Body.String(), `"url":"/auth/password"`, "the login page finds the form")

	form := call(http.MethodPost, "/auth/password", "email=ana@stock.test&password=ana-password&next=/stocks/tshirt",
		echo.HeaderContentType, echo.MIMEApplicationForm)
	require.Equal(t, http.StatusSeeOther, form.Code, form.Body.String())
	assert.Equal(t, "/stocks/tshirt", form.Header().Get(echo.HeaderLocation))
	cookie := strings.Split(form.Header().Get(echo.HeaderSetCookie), ";")[0]
	require.True(t, strings.HasPrefix(cookie, "boost_session="), cookie)
	assert.JSONEq(t, `{"sku":"tshirt","units":3}`, call(http.MethodGet, "/stocks/tshirt", "", echo.HeaderCookie, cookie).Body.String(), "the session")
	assert.Equal(t, http.StatusUnauthorized, call(http.MethodPost, "/auth/password", "email=ana@stock.test&password=wrong",
		echo.HeaderContentType, echo.MIMEApplicationForm).Code, "wrong password")

	live := httptest.NewServer(rest.Instance())
	defer live.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(live.URL, "http") + "/stocks/watch"

	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{echo.HeaderCookie: {cookie}}})
	require.NoError(t, err)
	require.NoError(t, conn.Write(ctx, websocket.MessageText, []byte("tshirt")))
	_, got, err := conn.Read(ctx)
	require.NoError(t, err)
	assert.JSONEq(t, `{"sku":"tshirt","units":3}`, string(got), "the session opens the socket")
	require.NoError(t, conn.Close(websocket.StatusNormalClosure, ""))

	anon, _, err := websocket.Dial(ctx, url, nil)
	require.NoError(t, err, "a browser cannot read a refused upgrade: the socket opens and closes")
	_, _, err = anon.Read(ctx)
	assert.Equal(t, boostws.CloseUnauthorized, websocket.CloseStatus(err), "no login closes with 4401")
}

const (
	// driverEnv chooses the driver of the publisher that announces the
	// reservations (boost.wrapper.publisher.driver.name, noop by default).
	driverEnv  = "BOOST_WRAPPER_PUBLISHER_DRIVER_NAME"
	natsURLEnv = "BOOST_FACTORY_NATS_URL"
)

// TestAPIPublisher boots app api with the nats driver on a NATS server this
// test runs: a reservation is announced as a stock.reserved CloudEvent.
func TestAPIPublisher(t *testing.T) {
	opts := natsserver.DefaultTestOptions
	opts.Port = -1
	srv := natsserver.RunServer(&opts)
	t.Cleanup(srv.Shutdown)

	child(t, "TestAPIPublisherChild", driverEnv+"=nats", natsURLEnv+"="+srv.ClientURL())
}

// TestAPIPublisherChild runs in the process TestAPIPublisher starts.
func TestAPIPublisherChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPIPublisher")
	}

	conn, err := natsgo.Connect(os.Getenv(natsURLEnv))
	require.NoError(t, err)
	t.Cleanup(conn.Close)
	sub, err := conn.SubscribeSync("stock.reserved")
	require.NoError(t, err)

	var rest *boostecho.Server
	app := fx.New(append(api.Modules(), fx.NopLogger, fx.Populate(&rest))...)
	require.NoError(t, app.Err())
	require.Equal(t, http.StatusOK, serve(rest, http.MethodPost, "/stocks/tshirt/reserve", "").Code)

	msg, err := sub.NextMsg(5 * time.Second)
	require.NoError(t, err, "the reservation was not announced on stock.reserved")
	var event struct {
		Type string `json:"type"`
		Data struct {
			SKU   string `json:"sku"`
			Units int64  `json:"units"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(msg.Data, &event), "%s", msg.Data)
	assert.Equal(t, "stock.reserved", event.Type)
	assert.Equal(t, "tshirt", event.Data.SKU)
	assert.Equal(t, int64(2), event.Data.Units)
}

const (
	// repositoryEnv chooses the implementation of the stock repository
	// (internal.pkg.domain.repository.stock.implementation, memory by default).
	repositoryEnv = "INTERNAL_PKG_DOMAIN_REPOSITORY_STOCK_IMPLEMENTATION"
	mongoURIEnv   = "BOOST_FACTORY_MONGO_URI"
	oracleEnv     = "BOOST_FACTORY_GODROR_CONNECTSTRING"
	oracleTable   = "INTERNAL_PKG_DATASTORE_STOCK_ORACLE_TABLE"
)

// TestAPIMongo boots app api on the mongodb stock. It needs a MongoDB:
// BOOST_FACTORY_MONGO_URI=mongodb://localhost:27017/stock go test ./...
func TestAPIMongo(t *testing.T) {
	if os.Getenv(mongoURIEnv) == "" {
		t.Skip(mongoURIEnv + " is not set")
	}
	child(t, "TestAPIMongoChild", repositoryEnv+"=mongodb",
		"INTERNAL_PKG_DATASTORE_STOCK_MONGODB_COLLECTION=stock_"+time.Now().Format("20060102150405.000000000"))
	child(t, "TestAPIMongoStopChild")
}

// TestAPIMongoStopChild runs in the process TestAPIMongo starts: the
// generated mongo client disconnects when the app stops.
func TestAPIMongoStopChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPIMongo")
	}

	var conn *mongofact.Conn
	app := fx.New(mongoclient.DefaultConnModule(), fx.NopLogger, fx.Populate(&conn))
	require.NoError(t, app.Err())
	ctx := context.Background()
	require.NoError(t, app.Start(ctx))
	require.NoError(t, conn.Client.Ping(ctx, nil), "the client is connected while the app runs")
	require.NoError(t, app.Stop(ctx))

	assert.ErrorIs(t, conn.Client.Ping(ctx, nil), mongo.ErrClientDisconnected, "the app disconnects the client when it stops")
}

// TestAPIMongoChild runs in the process TestAPIMongo starts, on a collection
// of its own.
func TestAPIMongoChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPIMongo")
	}

	var rest *boostecho.Server
	app := fx.New(append(api.Modules(), fx.NopLogger, fx.Populate(&rest))...)
	require.NoError(t, app.Err())

	assert.Equal(t, http.StatusNotFound, serve(rest, http.MethodGet, "/stocks/cap", "").Code)
	assert.Equal(t, http.StatusCreated, serve(rest, http.MethodPost, "/stocks", `{"sku":"cap","units":1}`).Code)
	assert.Equal(t, http.StatusConflict, serve(rest, http.MethodPost, "/stocks", `{"sku":"cap","units":1}`).Code)
	assert.JSONEq(t, `{"sku":"cap","units":0}`, serve(rest, http.MethodPost, "/stocks/cap/reserve", "").Body.String())
	assert.Equal(t, http.StatusConflict, serve(rest, http.MethodPost, "/stocks/cap/reserve", "").Code)
	assert.Equal(t, http.StatusNotFound, serve(rest, http.MethodPost, "/stocks/nope/reserve", "").Code)
}

// TestAPIOracle boots app api on the oracle stock. It needs an Oracle
// database and its client libraries:
// BOOST_FACTORY_GODROR_CONNECTSTRING=localhost:1521/FREEPDB1 BOOST_FACTORY_GODROR_USERNAME=stock BOOST_FACTORY_GODROR_PASSWORD=stock go test ./...
func TestAPIOracle(t *testing.T) {
	if os.Getenv(oracleEnv) == "" {
		t.Skip(oracleEnv + " is not set")
	}
	child(t, "TestAPIOracleChild", repositoryEnv+"=oracle", oracleTable+"=stock_"+time.Now().Format("20060102150405"))
	child(t, "TestAPIOracleStopChild")
}

// TestAPIOracleStopChild runs in the process TestAPIOracle starts: the
// generated *sql.DB is closed when the app stops.
func TestAPIOracleStopChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPIOracle")
	}

	var db *sql.DB
	app := fx.New(sqlclient.DefaultDBModule(), fx.NopLogger, fx.Populate(&db))
	require.NoError(t, app.Err())
	ctx := context.Background()
	require.NoError(t, app.Start(ctx))
	require.NoError(t, db.PingContext(ctx), "the db is open while the app runs")
	require.NoError(t, app.Stop(ctx))

	assert.ErrorContains(t, db.PingContext(ctx), "sql: database is closed", "the app closes the db when it stops")
}

// TestAPIOracleChild runs in the process TestAPIOracle starts, on a table of
// its own that it creates and drops.
func TestAPIOracleChild(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("run by TestAPIOracle")
	}

	var (
		rest *boostecho.Server
		db   *sql.DB
	)
	app := fx.New(append(api.Modules(), fx.NopLogger, fx.Populate(&rest, &db))...)
	require.NoError(t, app.Err())

	ctx := context.Background()
	table := os.Getenv(oracleTable)
	_, err := db.ExecContext(ctx, "CREATE TABLE "+table+" (sku VARCHAR2(64) PRIMARY KEY, units NUMBER(19) NOT NULL)")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := db.ExecContext(ctx, "DROP TABLE "+table+" PURGE")
		assert.NoError(t, err)
	})

	assert.Equal(t, http.StatusNotFound, serve(rest, http.MethodGet, "/stocks/cap", "").Code)
	assert.Equal(t, http.StatusCreated, serve(rest, http.MethodPost, "/stocks", `{"sku":"cap","units":1}`).Code)
	assert.Equal(t, http.StatusConflict, serve(rest, http.MethodPost, "/stocks", `{"sku":"cap","units":1}`).Code)
	assert.JSONEq(t, `{"sku":"cap","units":0}`, serve(rest, http.MethodPost, "/stocks/cap/reserve", "").Body.String())
	assert.Equal(t, http.StatusConflict, serve(rest, http.MethodPost, "/stocks/cap/reserve", "").Code)
	assert.Equal(t, http.StatusNotFound, serve(rest, http.MethodPost, "/stocks/nope/reserve", "").Code)
}

// opsTotal returns the ops_total the prometheus middleware counted for the
// wrapper name.
func opsTotal(t *testing.T, name string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if family.GetName() != "ops_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "name" && label.GetValue() == name {
					return metric.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}
