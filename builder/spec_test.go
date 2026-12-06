package builder

import (
	"context"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost/annotation"
	"github.com/xgodev/boost/inject"
	"github.com/xgodev/boost/model/errors"
)

const testModule = "example.com/app"

// fileImports is the import block every test entry is declared under.
var fileImports = map[string]string{
	"context":     "context",
	"echo":        "github.com/labstack/echo/v4",
	"cloudevents": "github.com/cloudevents/sdk-go/v2",
	"event":       "github.com/cloudevents/sdk-go/v2/event",
	"healthpb":    "google.golang.org/grpc/health/grpc_health_v1",
	"mcp":         "github.com/modelcontextprotocol/go-sdk/mcp",
	"websocket":   "github.com/coder/websocket",
	"orders":      testModule + "/orders",
}

// decl builds the entry of a function (recv "") or method declared in
// package pkg of testModule.
func decl(pkg, recv, name string, params, results []string, anns ...annotation.Annotation) annotation.Entry {
	entry := annotation.Entry{
		Path:        testModule + "/" + pkg,
		Package:     path.Base(pkg),
		Struct:      recv,
		Func:        annotation.EntryFunc{Name: name},
		Annotations: anns,
		Imports:     fileImports,
	}
	for _, p := range params {
		entry.Func.Parameters = append(entry.Func.Parameters, annotation.EntryFuncType{Type: p})
	}
	for _, r := range results {
		entry.Func.Results = append(entry.Func.Results, annotation.EntryFuncType{Type: r})
	}
	return entry
}

func ann(name, value string) annotation.Annotation { return annotation.NewAnnotation(name, value) }

var (
	echoHandler  = []string{"echo.Context"}
	errResult    = []string{"error"}
	eventParams  = []string{"context.Context", "cloudevents.Event"}
	eventResults = []string{"*cloudevents.Event", "error"}
	toolParams   = []string{"context.Context", "*mcp.CallToolRequest", "StockInput"}
	toolResults  = []string{"*mcp.CallToolResult", "StockOutput", "error"}
	socketParams = []string{"context.Context", "*websocket.Conn"}
)

// validEntries declares two REST servers, a gRPC service, two MCP servers
// and a function app.
func validEntries() []annotation.Entry {
	checkStock := decl("orders", "Handler", "CheckStock", toolParams, toolResults, ann("MCP", ""))
	checkStock.Header = annotation.EntryHeader{Title: "tells how many units of a product are in stock.", Description: "It reads the stock service."}
	return []annotation.Entry{
		decl("orders", "", "New", nil, []string{"*Handler"}, ann("Provide", "index=0")),
		decl("orders", "Handler", "Create", echoHandler, errResult, ann("REST", "method=post, path=/orders")),
		decl("orders", "Handler", "Get", echoHandler, errResult, ann("REST", "method=GET, path=/orders/:id")),
		decl("orders", "Handler", "Watch", socketParams, errResult, ann("WebSocket", "path=/orders/watch")),
		decl("orders", "Handler", "Chat", socketParams, errResult, ann("WebSocket", "path=/orders/chat")),
		checkStock,
		decl("orders", "Handler", "ListHTTPOrders", toolParams, toolResults, ann("MCP", "")),
		decl("probe", "", "Status", toolParams, toolResults, ann("MCP", "name=probe.status, server=ops")),
		decl("probe", "", "Live", echoHandler, errResult,
			ann("REST", "method=GET, path=/live, server=admin"),
			ann("REST", "method=HEAD, path=/live, server=admin")),
		decl("health", "", "NewServer", nil, []string{"*Server"},
			ann("Provide", "index=0"), ann("GRPC", "register=healthpb.RegisterHealthServer")),
		decl("events", "", "New", nil, []string{"Handler"}, ann("Provide", "index=0")),
		decl("events", "Handler", "Handle", []string{"context.Context", "event.Event"}, eventResults,
			ann("Function", "adapter=nats, app=worker, middlewares=[recovery, logger]")),
	}
}

func newTestSpec(t *testing.T, entries []annotation.Entry) (*Spec, error) {
	t.Helper()
	g, err := inject.NewGraphFromEntries(context.Background(), entries)
	require.NoError(t, err)
	return NewSpec(entries, g, nil)
}

func routeNames(routes []Route) (out []string) {
	for _, r := range routes {
		name := r.Handler.Entry.Func.Name
		if r.Handler.Entry.Struct != "" {
			name = r.Handler.Entry.Struct + "." + name
		}
		out = append(out, r.Method+" "+r.Path+" "+r.Handler.Entry.Package+"."+name)
	}
	return out
}

func TestNewSpec(t *testing.T) {
	spec, err := newTestSpec(t, append(validEntries(), validEntries()...)) // duplicates are collapsed
	require.NoError(t, err)

	require.Len(t, spec.Apps, 2)
	api, worker := spec.Apps[0], spec.Apps[1]
	assert.Equal(t, "api", api.Name)
	assert.Equal(t, "worker", worker.Name)

	require.Len(t, api.Servers, 5)
	admin, grpcSrv, mcpSrv, ops, rest := api.Servers[0], api.Servers[1], api.Servers[2], api.Servers[3], api.Servers[4]

	assert.Equal(t, Server{App: "api", Name: "admin", Kind: KindREST, Routes: admin.Routes, Builtin: admin.Builtin}, admin)
	assert.Equal(t, []string{"GET /live probe.Live", "HEAD /live probe.Live"}, routeNames(admin.Routes))
	assert.Nil(t, admin.Routes[0].Handler.Receiver, "a package function needs no provider")

	assert.Equal(t, "rest", rest.Name)
	assert.Equal(t, KindREST, rest.Kind)
	assert.Equal(t, []string{"POST /orders orders.Handler.Create", "GET /orders/:id orders.Handler.Get"}, routeNames(rest.Routes),
		"routes are sorted by path, then method; the method is upper-cased")
	require.Len(t, rest.Sockets, 2)
	assert.Equal(t, "/orders/chat", rest.Sockets[0].Path, "sockets are sorted by path")
	assert.Equal(t, "Chat", rest.Sockets[0].Handler.Entry.Func.Name)
	assert.Equal(t, "/orders/watch", rest.Sockets[1].Path)
	require.NotNil(t, rest.Sockets[0].Handler.Receiver)
	assert.Equal(t, testModule+"/orders.New", rest.Sockets[0].Handler.Receiver.Provider.Key())
	assert.Empty(t, admin.Sockets)
	recv := rest.Routes[0].Handler.Receiver
	require.NotNil(t, recv)
	assert.Equal(t, "*Handler", recv.Type)
	assert.Equal(t, testModule+"/orders.New", recv.Provider.Key())

	assert.Equal(t, "grpc", grpcSrv.Name)
	assert.Equal(t, KindGRPC, grpcSrv.Kind)
	require.Len(t, grpcSrv.Services, 1)
	assert.Equal(t, "healthpb.RegisterHealthServer", grpcSrv.Services[0].Register)
	assert.Equal(t, testModule+"/health.NewServer", grpcSrv.Services[0].Provider.Key())
	assert.Equal(t, 0, grpcSrv.Services[0].Index)

	assert.Equal(t, "mcp", mcpSrv.Name)
	assert.Equal(t, KindMCP, mcpSrv.Kind)
	require.Len(t, mcpSrv.Tools, 2)
	assert.Equal(t, "check_stock", mcpSrv.Tools[0].Name, "the tool is named after the handler in snake case")
	assert.Equal(t, "Tells how many units of a product are in stock.\nIt reads the stock service.", mcpSrv.Tools[0].Description,
		"the description is the doc comment of the handler")
	require.NotNil(t, mcpSrv.Tools[0].Handler.Receiver)
	assert.Equal(t, testModule+"/orders.New", mcpSrv.Tools[0].Handler.Receiver.Provider.Key())
	assert.Equal(t, "list_http_orders", mcpSrv.Tools[1].Name, "an acronym is one word")
	assert.Empty(t, mcpSrv.Tools[1].Description)

	assert.Equal(t, KindMCP, ops.Kind)
	require.Len(t, ops.Tools, 1)
	assert.Equal(t, "probe.status", ops.Tools[0].Name, "name= overrides the tool name")
	assert.Nil(t, ops.Tools[0].Handler.Receiver)

	assert.Empty(t, worker.Servers)
	require.NotNil(t, worker.Function)
	assert.Equal(t, "nats", worker.Function.Adapter)
	assert.Empty(t, worker.Function.Alternatives, "a single adapter has no alternative")
	assert.Equal(t, []string{"recovery", "logger"}, worker.Function.Middlewares, "the middlewares keep their order, the outermost first")
	assert.Equal(t, "Handle", worker.Function.Handler.Entry.Func.Name)
	require.NotNil(t, worker.Function.Handler.Receiver)
	assert.Equal(t, "Handler", worker.Function.Handler.Receiver.Type, "a value provider serves a value receiver")
	assert.Nil(t, api.Function)
}

func TestNewSpec_FunctionAdapters(t *testing.T) {
	for _, adapter := range []string{"azure", "cenats", "cloudevents", "kafka", "kafkago", "lambda", "nats", "pubsub"} {
		t.Run(adapter, func(t *testing.T) {
			spec, err := newTestSpec(t, []annotation.Entry{
				decl("events", "", "Handle", eventParams, eventResults, ann("Function", "adapter="+adapter)),
			})
			require.NoError(t, err)
			require.NotNil(t, spec.Apps[0].Function)
			assert.Equal(t, adapter, spec.Apps[0].Function.Adapter)
			assert.Empty(t, spec.Apps[0].Function.Alternatives)
			assert.Empty(t, spec.Apps[0].Function.Middlewares)
		})
	}
}

func TestNewSpec_FunctionAdapterList(t *testing.T) {
	tests := []struct {
		name         string
		value        string
		adapter      string
		alternatives []string
	}{
		{"list", "adapter=[pubsub, nats, cenats]", "pubsub", []string{"nats", "cenats"}},
		{"list of one", "adapter=[nats]", "nats", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := newTestSpec(t, []annotation.Entry{
				decl("events", "", "Handle", eventParams, eventResults, ann("Function", tt.value)),
			})
			require.NoError(t, err)
			fn := spec.Apps[0].Function
			require.NotNil(t, fn)
			assert.Equal(t, tt.adapter, fn.Adapter, "the first name is the default")
			assert.Equal(t, tt.alternatives, fn.Alternatives, "the others keep their order")
		})
	}
}

func TestNewSpec_ReceiverProvidedByAnotherPackage(t *testing.T) {
	entries := []annotation.Entry{
		decl("wiring", "", "NewOrders", nil, []string{"*orders.Handler"}, ann("Provide", "index=0")),
		decl("orders", "Handler", "Create", echoHandler, errResult, ann("REST", "method=POST, path=/orders")),
	}

	spec, err := newTestSpec(t, entries)
	require.NoError(t, err)
	recv := spec.Apps[0].Servers[0].Routes[0].Handler.Receiver
	require.NotNil(t, recv)
	assert.Equal(t, testModule+"/wiring.NewOrders", recv.Provider.Key())
	assert.Equal(t, "*Handler", recv.Type)
}

// jobEntries declare a job of the app the @Job value names, run by a
// method whose receiver New provides.
func jobEntries(value string) []annotation.Entry {
	return []annotation.Entry{
		decl("sweep", "", "New", nil, []string{"*Sweeper"}, ann("Provide", "index=0")),
		decl("sweep", "Sweeper", "Run", []string{"context.Context"}, errResult, ann("Job", value)),
	}
}

func TestNewSpec_Job(t *testing.T) {
	spec, err := newTestSpec(t, append(validEntries(), jobEntries("app=order-sweeper")...))
	require.NoError(t, err)

	require.Len(t, spec.Apps, 3)
	api, sweeper := spec.Apps[0], spec.Apps[1]
	assert.Equal(t, "order-sweeper", sweeper.Name)
	require.NotNil(t, sweeper.Job)
	assert.Equal(t, "Run", sweeper.Job.Handler.Entry.Func.Name)
	require.NotNil(t, sweeper.Job.Handler.Receiver)
	assert.Equal(t, "*Sweeper", sweeper.Job.Handler.Receiver.Type)
	assert.Equal(t, testModule+"/sweep.New", sweeper.Job.Handler.Receiver.Provider.Key())
	assert.Empty(t, sweeper.Servers)
	assert.Nil(t, sweeper.Function)
	assert.Nil(t, api.Job)
}

func TestNewSpec_Errors(t *testing.T) {
	live := func(anns ...annotation.Annotation) annotation.Entry {
		return decl("probe", "", "Live", echoHandler, errResult, anns...)
	}
	rest := func(v string) annotation.Annotation { return ann("REST", v) }
	grpcSvc := func(v string) annotation.Entry {
		return decl("health", "", "NewServer", nil, []string{"*Server"}, ann("Provide", "index=0"), ann("GRPC", v))
	}
	function := func(v string) annotation.Entry {
		return decl("events", "", "Handle", eventParams, eventResults, ann("Function", v))
	}
	tool := func(a annotation.Annotation, params, results []string) annotation.Entry {
		return decl("probe", "", "Status", params, results, a)
	}
	const toolSignature = "func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)"
	socket := func(v string) annotation.Entry {
		return decl("chat", "", "Serve", socketParams, errResult, ann("WebSocket", v))
	}
	const socketSignature = "func(context.Context, *websocket.Conn) error"
	job := func(v string) annotation.Entry {
		return decl("sweep", "", "Run", []string{"context.Context"}, errResult, ann("Job", v))
	}
	jobFunc := func(params, results []string) annotation.Entry {
		return decl("sweep", "", "Run", params, results, ann("Job", "app=sweeper"))
	}
	const jobSignature = "func(context.Context) error"

	testCases := []struct {
		name    string
		entries []annotation.Entry
		kind    func(error) bool
		msg     string
	}{
		{"unknown method", []annotation.Entry{live(rest("method=FETCH, path=/live"))}, errors.IsNotValid, "method FETCH"},
		{"missing method", []annotation.Entry{live(rest("path=/live"))}, errors.IsNotValid, "method"},
		{"missing path", []annotation.Entry{live(rest("method=GET"))}, errors.IsNotValid, "path"},
		{"unknown key", []annotation.Entry{live(rest("method=GET, path=/live, sever=admin"))}, errors.IsNotValid, "sever"},
		{"value of the wrong type", []annotation.Entry{live(rest("method=1, path=/live"))}, errors.IsNotValid, "@REST"},
		{"duplicate route", []annotation.Entry{
			live(rest("method=GET, path=/live")),
			decl("probe", "", "Ready", echoHandler, errResult, rest("method=GET, path=/live")),
		}, errors.IsAlreadyExists, "GET /live"},
		{"rest params", []annotation.Entry{decl("probe", "", "Live", []string{"context.Context"}, errResult, rest("method=GET, path=/live"))}, errors.IsNotValid, "func(echo.Context) error"},
		{"rest results", []annotation.Entry{decl("probe", "", "Live", echoHandler, []string{"string", "error"}, rest("method=GET, path=/live"))}, errors.IsNotValid, "func(echo.Context) error"},
		{"echo from another module", []annotation.Entry{func() annotation.Entry {
			e := live(rest("method=GET, path=/live"))
			e.Imports = map[string]string{"echo": "example.com/fake/echo"}
			return e
		}()}, errors.IsNotValid, "func(echo.Context) error"},
		{"receiver without provider", []annotation.Entry{decl("orders", "Handler", "Create", echoHandler, errResult, rest("method=POST, path=/orders"))}, errors.IsNotFound, "Handler"},
		{"on a struct", []annotation.Entry{decl("orders", "Handler", "", nil, nil, rest("method=POST, path=/orders"))}, errors.IsNotValid, "function or method"},
		{"unexported handler", []annotation.Entry{decl("probe", "", "live", echoHandler, errResult, rest("method=GET, path=/live"))}, errors.IsNotValid, "exported"},
		{"unexported receiver", []annotation.Entry{
			decl("orders", "", "New", nil, []string{"*handler"}, ann("Provide", "index=0")),
			decl("orders", "handler", "Create", echoHandler, errResult, rest("method=POST, path=/orders")),
		}, errors.IsNotValid, "exported"},
		{"package main", []annotation.Entry{func() annotation.Entry {
			e := live(rest("method=GET, path=/live"))
			e.Package = "main"
			return e
		}()}, errors.IsNotValid, "package main"},
		{"invalid server name", []annotation.Entry{live(rest("method=GET, path=/live, server=Admin"))}, errors.IsNotValid, "server name"},
		{"reserved server name", []annotation.Entry{live(rest("method=GET, path=/live, server=function"))}, errors.IsNotValid, "server name"},
		{"invalid app name", []annotation.Entry{live(rest("method=GET, path=/live, app=my_app"))}, errors.IsNotValid, "app name"},
		{"app name ending in a hyphen", []annotation.Entry{live(rest("method=GET, path=/live, app=my-"))}, errors.IsNotValid, "app name"},
		{"app name with two hyphens in a row", []annotation.Entry{live(rest("method=GET, path=/live, app=my--app"))}, errors.IsNotValid, "app name"},
		{"app package is a Go keyword", []annotation.Entry{live(rest("method=GET, path=/live, app=g-o"))}, errors.IsNotValid, "app name"},
		{"app package main", []annotation.Entry{live(rest("method=GET, path=/live, app=ma-in"))}, errors.IsNotValid, "app name"},
		{"app name is a Go keyword", []annotation.Entry{live(rest("method=GET, path=/live, app=go"))}, errors.IsNotValid, "app name"},
		{"app name main", []annotation.Entry{live(rest("method=GET, path=/live, app=main"))}, errors.IsNotValid, "app name"},
		{"server used by two kinds", []annotation.Entry{live(rest("method=GET, path=/live, server=grpc")), grpcSvc("register=healthpb.RegisterHealthServer")}, errors.IsNotValid, "grpc"},
		{"grpc without provide", []annotation.Entry{decl("health", "", "NewServer", nil, []string{"*Server"}, ann("GRPC", "register=healthpb.RegisterHealthServer"))}, errors.IsNotValid, "@Provide"},
		{"grpc with named provide", []annotation.Entry{decl("health", "", "NewServer", nil, []string{"*Server"},
			ann("Provide", "index=0, name=health"), ann("GRPC", "register=healthpb.RegisterHealthServer"))}, errors.IsNotValid, "@Provide"},
		{"grpc missing register", []annotation.Entry{grpcSvc("server=grpc")}, errors.IsNotValid, "register"},
		{"grpc register not imported", []annotation.Entry{grpcSvc("register=missingpb.RegisterHealthServer")}, errors.IsNotValid, "missingpb"},
		{"grpc register not a function name", []annotation.Entry{grpcSvc(`register="healthpb.Register()"`)}, errors.IsNotValid, "register"},
		{"grpc unexported local register", []annotation.Entry{grpcSvc("register=register")}, errors.IsNotValid, "register"},
		{"grpc duplicate service", []annotation.Entry{func() annotation.Entry {
			e := grpcSvc("register=healthpb.RegisterHealthServer")
			e.Annotations = append(e.Annotations, ann("GRPC", "register=healthpb.RegisterHealthServer"))
			return e
		}()}, errors.IsAlreadyExists, "RegisterHealthServer"},
		{"mcp params", []annotation.Entry{tool(ann("MCP", ""), []string{"context.Context", "StockInput"}, toolResults)}, errors.IsNotValid, toolSignature},
		{"mcp request by value", []annotation.Entry{tool(ann("MCP", ""), []string{"context.Context", "mcp.CallToolRequest", "StockInput"}, toolResults)}, errors.IsNotValid, toolSignature},
		{"mcp request of another package", []annotation.Entry{tool(ann("MCP", ""), []string{"context.Context", "*echo.CallToolRequest", "StockInput"}, toolResults)}, errors.IsNotValid, toolSignature},
		{"mcp results", []annotation.Entry{tool(ann("MCP", ""), toolParams, []string{"StockOutput", "error"})}, errors.IsNotValid, toolSignature},
		{"mcp result by value", []annotation.Entry{tool(ann("MCP", ""), toolParams, []string{"mcp.CallToolResult", "StockOutput", "error"})}, errors.IsNotValid, toolSignature},
		{"mcp last result", []annotation.Entry{tool(ann("MCP", ""), toolParams, []string{"*mcp.CallToolResult", "StockOutput", "bool"})}, errors.IsNotValid, toolSignature},
		{"mcp unknown key", []annotation.Entry{tool(ann("MCP", "title=Status"), toolParams, toolResults)}, errors.IsNotValid, "title"},
		{"mcp invalid tool name", []annotation.Entry{tool(ann("MCP", `name="probe status"`), toolParams, toolResults)}, errors.IsNotValid, "tool name"},
		{"mcp tool name too long", []annotation.Entry{tool(ann("MCP", "name="+strings.Repeat("a", 129)), toolParams, toolResults)}, errors.IsNotValid, "tool name"},
		{"mcp invalid server name", []annotation.Entry{tool(ann("MCP", "server=Ops"), toolParams, toolResults)}, errors.IsNotValid, "server name"},
		{"mcp duplicate tool", []annotation.Entry{
			tool(ann("MCP", ""), toolParams, toolResults),
			decl("probe", "", "Other", toolParams, toolResults, ann("MCP", "name=status")),
		}, errors.IsAlreadyExists, "tool status"},
		{"mcp server used by rest", []annotation.Entry{tool(ann("MCP", "server=rest"), toolParams, toolResults), live(rest("method=GET, path=/live"))}, errors.IsNotValid, "rest"},
		{"mcp receiver without provider", []annotation.Entry{decl("orders", "Handler", "CheckStock", toolParams, toolResults, ann("MCP", ""))}, errors.IsNotFound, "Handler"},
		{"socket path is required", []annotation.Entry{socket("server=rest")}, errors.IsNotValid, "path is required"},
		{"socket unknown key", []annotation.Entry{socket("path=/ws, method=GET")}, errors.IsNotValid, "method"},
		{"socket invalid server name", []annotation.Entry{socket("path=/ws, server=Chat")}, errors.IsNotValid, "server name"},
		{"socket params", []annotation.Entry{decl("chat", "", "Serve", []string{"context.Context"}, errResult, ann("WebSocket", "path=/ws"))}, errors.IsNotValid, socketSignature},
		{"socket conn by value", []annotation.Entry{decl("chat", "", "Serve", []string{"context.Context", "websocket.Conn"}, errResult, ann("WebSocket", "path=/ws"))}, errors.IsNotValid, socketSignature},
		{"socket conn of another package", []annotation.Entry{decl("chat", "", "Serve", []string{"context.Context", "*echo.Conn"}, errResult, ann("WebSocket", "path=/ws"))}, errors.IsNotValid, socketSignature},
		{"socket context first", []annotation.Entry{decl("chat", "", "Serve", []string{"echo.Context", "*websocket.Conn"}, errResult, ann("WebSocket", "path=/ws"))}, errors.IsNotValid, socketSignature},
		{"socket results", []annotation.Entry{decl("chat", "", "Serve", socketParams, nil, ann("WebSocket", "path=/ws"))}, errors.IsNotValid, socketSignature},
		{"socket result not an error", []annotation.Entry{decl("chat", "", "Serve", socketParams, []string{"bool"}, ann("WebSocket", "path=/ws"))}, errors.IsNotValid, socketSignature},
		{"socket receiver without provider", []annotation.Entry{decl("chat", "Handler", "Serve", socketParams, errResult, ann("WebSocket", "path=/ws"))}, errors.IsNotFound, "Handler"},
		{"socket unexported handler", []annotation.Entry{decl("chat", "", "serve", socketParams, errResult, ann("WebSocket", "path=/ws"))}, errors.IsNotValid, "exported"},
		{"socket and a GET on one path", []annotation.Entry{live(rest("method=GET, path=/live")), socket("path=/live")}, errors.IsAlreadyExists, "GET /live"},
		{"socket on a grpc server", []annotation.Entry{grpcSvc("register=healthpb.RegisterHealthServer"), socket("path=/ws, server=grpc")}, errors.IsNotValid, "grpc"},
		{"two functions in an app", []annotation.Entry{function("adapter=nats"), decl("events", "", "Other", eventParams, eventResults, ann("Function", "adapter=kafka"))}, errors.IsAlreadyExists, "@Function"},
		{"unknown adapter", []annotation.Entry{function("adapter=sqs")}, errors.IsNotValid, "adapter sqs"},
		{"missing adapter", []annotation.Entry{function("app=worker")}, errors.IsNotValid, "adapter"},
		{"empty adapter list", []annotation.Entry{function("adapter=[]")}, errors.IsNotValid, "adapter is required"},
		{"unknown adapter in a list", []annotation.Entry{function("adapter=[pubsub, sqs]")}, errors.IsNotValid, "adapter sqs"},
		{"adapter twice", []annotation.Entry{function("adapter=[nats, pubsub, nats]")}, errors.IsNotValid, "nats twice"},
		{"empty adapter in a list", []annotation.Entry{function("adapter=[nats, ]")}, errors.IsNotValid, "empty"},
		{"function params", []annotation.Entry{decl("events", "", "Handle", []string{"context.Context", "string"}, eventResults, ann("Function", "adapter=nats"))}, errors.IsNotValid, "func(context.Context, cloudevents.Event) (T, error)"},
		{"function results", []annotation.Entry{decl("events", "", "Handle", eventParams, []string{"error"}, ann("Function", "adapter=nats"))}, errors.IsNotValid, "func(context.Context, cloudevents.Event) (T, error)"},
		{"unknown function middleware", []annotation.Entry{function("adapter=nats, middlewares=[recovery, tracing]")}, errors.IsNotValid, "middleware tracing"},
		{"function middleware twice", []annotation.Entry{function("adapter=nats, middlewares=[logger, logger]")}, errors.IsNotValid, "logger twice"},
		{"function middlewares not a list", []annotation.Entry{function("adapter=nats, middlewares=logger")}, errors.IsNotValid, "[a, b]"},
		{"empty function middleware", []annotation.Entry{function("adapter=nats, middlewares=[logger, ]")}, errors.IsNotValid, "empty"},
		{"publisher without driver", []annotation.Entry{function("adapter=nats, middlewares=[publisher]")}, errors.IsNotFound, "publisher.Driver"},
		{"client of an adapter without client", []annotation.Entry{function("adapter=[lambda, kafka], client=prices")}, errors.IsNotValid, "client=prices"},
		{"job without app", []annotation.Entry{job("")}, errors.IsNotValid, "app is required"},
		{"job unknown key", []annotation.Entry{job("app=sweeper, adapter=nats")}, errors.IsNotValid, "adapter"},
		{"job invalid app name", []annotation.Entry{job("app=Sweeper")}, errors.IsNotValid, "app name"},
		{"job without params", []annotation.Entry{jobFunc(nil, errResult)}, errors.IsNotValid, jobSignature},
		{"job params", []annotation.Entry{jobFunc([]string{"context.Context", "string"}, errResult)}, errors.IsNotValid, jobSignature},
		{"job results", []annotation.Entry{jobFunc([]string{"context.Context"}, []string{"int", "error"})}, errors.IsNotValid, jobSignature},
		{"job result not an error", []annotation.Entry{jobFunc([]string{"context.Context"}, []string{"bool"})}, errors.IsNotValid, jobSignature},
		{"job receiver without provider", []annotation.Entry{decl("sweep", "Sweeper", "Run", []string{"context.Context"}, errResult, ann("Job", "app=sweeper"))}, errors.IsNotFound, "Sweeper"},
		{"two jobs in an app", []annotation.Entry{job("app=sweeper"), decl("sweep", "", "Other", []string{"context.Context"}, errResult, ann("Job", "app=sweeper"))}, errors.IsAlreadyExists, "@Job"},
		{"job and a server in an app", []annotation.Entry{job("app=api"), live(rest("method=GET, path=/live"))}, errors.IsNotValid, "runs nothing else"},
		{"server and a job in an app", []annotation.Entry{live(rest("method=GET, path=/live")), job("app=api")}, errors.IsNotValid, "runs nothing else"},
		{"job and a function in an app", []annotation.Entry{job("app=worker"), function("adapter=nats, app=worker")}, errors.IsNotValid, "runs nothing else"},
		{"client name an environment variable does not reach", []annotation.Entry{function("adapter=nats, client=order_prices")}, errors.IsNotValid, "order_prices"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newTestSpec(t, tc.entries)
			require.Error(t, err)
			assert.True(t, tc.kind(err), "unexpected error kind: %v", err)
			assert.Contains(t, err.Error(), tc.msg)
		})
	}
}

// pluginEntries provide the []Plugin of the servers of validEntries: a
// default value for rest, grpc and mcp, a value named after admin and ops,
// and values no server takes.
func pluginEntries() []annotation.Entry {
	imports := map[string]string{
		"boostecho":  "github.com/xgodev/boost/factory/contrib/labstack/echo/v4",
		"grpcserver": "github.com/xgodev/boost/factory/contrib/google.golang.org/grpc/v1/server",
		"mcpserver":  "github.com/xgodev/boost/factory/contrib/modelcontextprotocol/go-sdk/v1/server",
		"other":      "example.com/other",
	}
	entries := []annotation.Entry{
		decl("plugins", "", "Admin", nil, []string{"[]boostecho.Plugin"}, ann("Provide", "name=admin, index=0")),
		decl("plugins", "", "Rest", nil, []string{"[]boostecho.Plugin"}, ann("Provide", "index=0")),
		decl("plugins", "", "Grpc", nil, []string{"[]grpcserver.Plugin"}, ann("Provide", "index=0")),
		decl("plugins", "", "Mcp", nil, []string{"[]mcpserver.Plugin"}, ann("Provide", "index=0")),
		decl("plugins", "", "Ops", nil, []string{"[]mcpserver.Plugin"}, ann("Provide", "name=ops, index=0")),
		decl("plugins", "", "Other", nil, []string{"[]other.Plugin"}, ann("Provide", "name=admin, index=0")),
		decl("plugins", "", "Single", nil, []string{"boostecho.Plugin"}, ann("Provide", "name=admin, index=0")),
		decl("plugins", "", "Grouped", nil, []string{"[]boostecho.Plugin"}, ann("Provide", "group=admin, index=0")),
	}
	for i := range entries {
		entries[i].Imports = imports
	}
	return entries
}

func pluginNames(plugins []inject.Component) (out []string) {
	for _, p := range plugins {
		out = append(out, p.Entry.Func.Name)
	}
	return out
}

func TestNewSpec_ServerPlugins(t *testing.T) {
	spec, err := newTestSpec(t, append(validEntries(), pluginEntries()...))
	require.NoError(t, err)

	api := spec.Apps[0]
	require.Len(t, api.Servers, 5)
	admin, grpcSrv, mcpSrv, ops, rest := api.Servers[0], api.Servers[1], api.Servers[2], api.Servers[3], api.Servers[4]

	assert.Equal(t, []string{"Mcp"}, pluginNames(mcpSrv.Plugins), "mcp takes the default []mcpserver.Plugin")
	assert.Equal(t, []string{"Ops"}, pluginNames(ops.Plugins), "a named mcp server takes the []mcpserver.Plugin named after it")
	assert.Equal(t, []string{"Admin"}, pluginNames(admin.Plugins), "a named server takes the []Plugin named after it")
	assert.Equal(t, []string{"Rest"}, pluginNames(rest.Plugins), "rest takes the default []boostecho.Plugin")
	assert.Equal(t, []string{"Grpc"}, pluginNames(grpcSrv.Plugins), "grpc takes the default []grpcserver.Plugin")
}

// namedDefaultPluginEntries provide the []Plugin of rest, grpc and mcp under
// the name of their server, as admin's is.
func namedDefaultPluginEntries() []annotation.Entry {
	imports := map[string]string{
		"boostecho":  "github.com/xgodev/boost/factory/contrib/labstack/echo/v4",
		"grpcserver": "github.com/xgodev/boost/factory/contrib/google.golang.org/grpc/v1/server",
		"mcpserver":  "github.com/xgodev/boost/factory/contrib/modelcontextprotocol/go-sdk/v1/server",
	}
	entries := []annotation.Entry{
		decl("plugins", "", "NamedRest", nil, []string{"[]boostecho.Plugin"}, ann("Provide", "name=rest, index=0")),
		decl("plugins", "", "NamedGrpc", nil, []string{"[]grpcserver.Plugin"}, ann("Provide", "name=grpc, index=0")),
		decl("plugins", "", "NamedMcp", nil, []string{"[]mcpserver.Plugin"}, ann("Provide", "name=mcp, index=0")),
	}
	for i := range entries {
		entries[i].Imports = imports
	}
	return entries
}

func TestNewSpec_DefaultServerNamedPlugins(t *testing.T) {
	spec, err := newTestSpec(t, append(validEntries(), namedDefaultPluginEntries()...))
	require.NoError(t, err)

	api := spec.Apps[0]
	require.Len(t, api.Servers, 5)
	admin, grpcSrv, mcpSrv, ops, rest := api.Servers[0], api.Servers[1], api.Servers[2], api.Servers[3], api.Servers[4]

	assert.Equal(t, []string{"NamedRest"}, pluginNames(rest.Plugins), "rest takes the []boostecho.Plugin named rest as it takes the unnamed one")
	assert.Equal(t, []string{"NamedGrpc"}, pluginNames(grpcSrv.Plugins), "grpc takes the []grpcserver.Plugin named grpc as it takes the unnamed one")
	assert.Equal(t, []string{"NamedMcp"}, pluginNames(mcpSrv.Plugins), "mcp takes the []mcpserver.Plugin named mcp as it takes the unnamed one")
	assert.Empty(t, admin.Plugins, "the rest plugins are rest's only")
	assert.Empty(t, ops.Plugins, "the mcp plugins are mcp's only")
}

func TestNewSpec_DefaultServerPluginsTwice(t *testing.T) {
	for _, tc := range []struct{ server, named string }{
		{"rest", "NamedRest"},
		{"grpc", "NamedGrpc"},
		{"mcp", "NamedMcp"},
	} {
		t.Run(tc.server, func(t *testing.T) {
			entries := append(validEntries(), pluginEntries()...)
			for _, e := range namedDefaultPluginEntries() {
				if e.Func.Name == tc.named {
					entries = append(entries, e)
				}
			}

			_, err := newTestSpec(t, entries)
			require.Error(t, err, "server %s would drop one of its two []Plugin", tc.server)
			assert.True(t, errors.IsAlreadyExists(err), "unexpected error kind: %v", err)
			assert.Contains(t, err.Error(), "server "+tc.server)
			assert.Contains(t, err.Error(), tc.named)
		})
	}
}

// driverEntries provide the publisher.Driver the publisher middleware
// publishes with, and values it does not take.
func driverEntries() []annotation.Entry {
	imports := map[string]string{
		"publisher": "github.com/xgodev/boost/wrapper/publisher",
		"other":     "example.com/other",
	}
	entries := []annotation.Entry{
		decl("drivers", "", "Driver", nil, []string{"publisher.Driver"}, ann("Provide", "index=0")),
		decl("drivers", "", "Named", nil, []string{"publisher.Driver"}, ann("Provide", "name=audit, index=0")),
		decl("drivers", "", "Other", nil, []string{"other.Driver"}, ann("Provide", "index=0")),
	}
	for i := range entries {
		entries[i].Imports = imports
	}
	return entries
}

func TestNewSpec_FunctionMiddlewareProviders(t *testing.T) {
	handle := func(middlewares string) annotation.Entry {
		return decl("events", "", "Handle", eventParams, eventResults, ann("Function", "adapter=nats, middlewares=["+middlewares+"]"))
	}

	spec, err := newTestSpec(t, append(driverEntries(), handle("publisher, logger")))
	require.NoError(t, err)
	assert.Equal(t, []string{"Driver"}, pluginNames(spec.Apps[0].Function.Providers), "publisher takes the unnamed publisher.Driver")

	spec, err = newTestSpec(t, append(driverEntries(), handle("recovery, logger")))
	require.NoError(t, err)
	assert.Empty(t, spec.Apps[0].Function.Providers, "a middleware that needs no value takes none")
}

func TestNewSpec_ImplementationSetErrors(t *testing.T) {
	provide, deflt := ann("Provide", "index=0"), ann("Default", "")
	// orders.Handler has two implementations, memory and unlimited
	handlers := func(door annotation.Entry) []annotation.Entry {
		return []annotation.Entry{
			decl("orders/memory", "", "New", nil, []string{"*orders.Handler"}, provide, deflt),
			decl("orders/unlimited", "", "New", nil, []string{"*orders.Handler"}, provide),
			door,
		}
	}

	testCases := []struct {
		name    string
		entries []annotation.Entry
		msg     string
	}{
		{"rest receiver", handlers(decl("orders", "Handler", "Create", echoHandler, errResult, ann("REST", "method=POST, path=/orders"))), "@REST"},
		{"mcp receiver", handlers(decl("orders", "Handler", "CheckStock", toolParams, toolResults, ann("MCP", ""))), "@MCP"},
		{"function receiver", handlers(decl("orders", "Handler", "Handle", eventParams, eventResults, ann("Function", "adapter=nats"))), "@Function"},
		{"grpc constructor", []annotation.Entry{
			decl("health/memory", "", "NewServer", nil, []string{"healthpb.HealthServer"}, provide, deflt, ann("GRPC", "register=healthpb.RegisterHealthServer")),
			decl("health/unlimited", "", "NewServer", nil, []string{"healthpb.HealthServer"}, provide),
		}, "@GRPC"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newTestSpec(t, tc.entries)
			require.Error(t, err)
			assert.True(t, errors.IsNotValid(err), "unexpected error kind: %v", err)
			assert.Contains(t, err.Error(), tc.msg)
			assert.Contains(t, err.Error(), "memory, unlimited", "the message names the implementations")
		})
	}
}
