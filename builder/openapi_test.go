package builder

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	eswagger "github.com/swaggo/echo-swagger"
	"github.com/swaggo/swag"
	"github.com/xgodev/boost/annotation"
	"github.com/xgodev/boost/inject"
	"github.com/xgodev/boost/model/errors"
	"gopkg.in/yaml.v3"
)

// ordersSource is package orders of the OpenAPI tests: the bodies of its
// routes.
const ordersSource = `package orders

import (
	"encoding/json"
	"time"
)

type Handler struct{}

type Base struct {
	Version int ` + "`json:\"version\"`" + `
}

type CreateOrder struct {
	Item  string ` + "`json:\"item\"`" + `
	Units int    ` + "`json:\"units\"`" + `
	Note  string ` + "`json:\"note,omitempty\"`" + `
}

type Order struct {
	Base
	ID        string          ` + "`json:\"id\"`" + `
	Items     []Item          ` + "`json:\"items\"`" + `
	Labels    map[string]int  ` + "`json:\"labels,omitempty\"`" + `
	Customer  *Customer       ` + "`json:\"customer,omitempty\"`" + `
	CreatedAt time.Time       ` + "`json:\"createdAt\"`" + `
	Total     float64         ` + "`json:\"total,string\"`" + `
	Extra     json.RawMessage ` + "`json:\"extra,omitempty\"`" + `
	Secret    string          ` + "`json:\"-\"`" + `
	internal  string
}

type Item struct {
	SKU   string ` + "`json:\"sku\"`" + `
	Units int64  ` + "`json:\"units\"`" + `
}

type Customer struct {
	Name string
}
`

// openAPIEntries is app api with a REST server that lists swagger, routes
// documented with @Request, @Response and @Param, and one route with none.
func openAPIEntries(extra ...annotation.Entry) []annotation.Entry {
	create := decl("orders", "Handler", "Create", echoHandler, errResult,
		ann("REST", "method=POST, path=/orders"),
		ann("Request", "type=CreateOrder"),
		ann("Response", "status=201, type=Order"),
		ann("Response", "status=409, description=Out of stock"))
	create.Header = annotation.EntryHeader{Title: "creates an order.", Description: "It checks the stock first."}
	get := decl("orders", "Handler", "Get", echoHandler, errResult,
		ann("REST", "method=GET, path=/orders/:id, id=getOrder, tags=[orders, read]"),
		ann("Param", "in=path, name=id, description=order id"),
		ann("Param", "in=header, name=X-Tenant, required=true"),
		ann("Response", "type=*Order"))
	get.Header = annotation.EntryHeader{Title: "returns an order."}
	list := decl("orders", "Handler", "List", echoHandler, errResult,
		ann("REST", "method=GET, path=/orders"),
		ann("Param", "in=query, name=limit, type=integer"),
		ann("Response", "type=[]Order"))
	entries := []annotation.Entry{
		decl("orders", "", "New", nil, []string{"*Handler"}, ann("Provide", "index=0")),
		create, get, list,
		decl("orders", "Handler", "Delete", echoHandler, errResult, ann("REST", "method=DELETE, path=/orders/:id")),
		pkgDoc("server/rest", ann("Server", "type=rest, plugins=[recover, swagger]")),
	}
	return append(entries, extra...)
}

func newOpenAPISpec(t *testing.T, entries []annotation.Entry) (*Spec, error) {
	t.Helper()
	g, err := inject.NewGraphFromEntries(context.Background(), entries)
	require.NoError(t, err)
	return NewSpec(entries, g, testLoader(t, map[string]string{testModule + "/orders": ordersSource}))
}

func renderAPI(t *testing.T) (map[string][]byte, map[string][]byte) {
	t.Helper()
	spec, err := newOpenAPISpec(t, openAPIEntries())
	require.NoError(t, err)
	g := NewGenerator(spec, testOptions("/src/app"))
	api, err := g.RenderAPI()
	require.NoError(t, err)
	files, err := g.Render(context.Background())
	require.NoError(t, err)
	return api, files
}

func TestGenerator_RenderAPI(t *testing.T) {
	api, files := renderAPI(t)
	require.Equal(t, []string{"api/openapi.yaml"}, fileNames(api), "one spec per REST server")

	golden := map[string][]byte{
		"openapi/openapi.yaml.golden": api["api/openapi.yaml"],
		"openapi/doc.go.golden":       files["builder/api/openapi/doc.go"],
	}
	for name, got := range golden {
		require.NotEmpty(t, got, name)
		p := filepath.Join("testdata", "golden", filepath.FromSlash(name))
		if *update {
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
			require.NoError(t, os.WriteFile(p, got, 0o644))
		}
		want, err := os.ReadFile(p)
		require.NoError(t, err, "run go test ./builder/ -run TestGenerator_RenderAPI -update")
		assert.Equal(t, string(want), string(got), name)
	}

	door := string(files["builder/api/rest_module.go"])
	assert.Contains(t, door, `openapi "example.com/app/gen/builder/api/openapi"`, "the door imports the spec")
	assert.Contains(t, door, "openapi.Module(),")
}

func TestGenerator_RenderAPIIsAValidOpenAPISpec(t *testing.T) {
	api, _ := renderAPI(t)
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(api["api/openapi.yaml"])
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))

	create := doc.Paths.Find("/orders").Post
	assert.Equal(t, "Create", create.OperationID)
	assert.Equal(t, "Creates an order.", create.Summary)
	assert.Equal(t, "It checks the stock first.", create.Description)
	assert.Equal(t, []string{"orders"}, create.Tags, "the handler's package")
	assert.Equal(t, "#/components/schemas/CreateOrder", create.RequestBody.Value.Content["application/json"].Schema.Ref)
	assert.Equal(t, "#/components/schemas/Order", create.Responses.Status(201).Value.Content["application/json"].Schema.Ref)
	assert.Nil(t, create.Responses.Status(409).Value.Content, "a @Response without type has no body")
	assert.Equal(t, "#/components/schemas/Error", create.Responses.Value("4XX").Value.Content["application/json"].Schema.Ref)

	get := doc.Paths.Find("/orders/{id}").Get
	assert.Equal(t, "getOrder", get.OperationID)
	assert.Equal(t, []string{"orders", "read"}, get.Tags)
	require.Len(t, get.Parameters, 2)
	assert.Equal(t, "order id", get.Parameters.GetByInAndName("path", "id").Description)
	assert.True(t, get.Parameters.GetByInAndName("header", "X-Tenant").Required)

	list := doc.Paths.Find("/orders").Get
	assert.Equal(t, "array", list.Responses.Status(200).Value.Content["application/json"].Schema.Value.Type.Slice()[0])
	assert.Equal(t, "integer", list.Parameters.GetByInAndName("query", "limit").Schema.Value.Type.Slice()[0])

	del := doc.Paths.Find("/orders/{id}").Delete
	assert.Equal(t, "OK", *del.Responses.Status(200).Value.Description, "without @Response: 200 with no body")
	assert.Nil(t, del.Responses.Status(200).Value.Content)
	assert.True(t, del.Parameters.GetByInAndName("path", "id").Required, "a path parameter needs no @Param")

	order := doc.Components.Schemas["Order"].Value
	assert.ElementsMatch(t, []string{"version", "id", "items", "createdAt", "total"}, order.Required, "omitempty is optional")
	assert.NotContains(t, order.Properties, "Secret", `json:"-" is skipped`)
	assert.NotContains(t, order.Properties, "internal", "unexported fields are skipped")
	assert.Contains(t, order.Properties, "version", "embedded fields are promoted")
	assert.Equal(t, "date-time", order.Properties["createdAt"].Value.Format)
	assert.Equal(t, "string", order.Properties["total"].Value.Type.Slice()[0], ",string is a string")
	assert.Equal(t, "#/components/schemas/Item", order.Properties["items"].Value.Items.Ref)
	assert.Equal(t, "integer", order.Properties["labels"].Value.AdditionalProperties.Schema.Value.Type.Slice()[0])
	assert.Equal(t, "#/components/schemas/Customer", order.Properties["customer"].Ref)
	assert.Contains(t, doc.Components.Schemas["Customer"].Value.Properties, "Name", "a field without a json tag keeps its name")
}

// TestGenerator_SwaggerServesTheSpec registers the Spec of the generated
// doc.go as swag does and asks the swagger plugin's handler for it.
func TestGenerator_SwaggerServesTheSpec(t *testing.T) {
	api, files := renderAPI(t)
	spec := docSpec(t, files["builder/api/openapi/doc.go"])
	swag.Register(swag.Name, swaggerDoc(spec))

	e := echo.New()
	e.GET("/swagger/*", eswagger.WrapHandler)
	for target, want := range map[string]int{"/swagger/doc.json": http.StatusOK, "/swagger/index.html": http.StatusOK} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		assert.Equal(t, want, rec.Code, target)
		if target == "/swagger/doc.json" {
			var fromYAML any
			require.NoError(t, yaml.Unmarshal(api["api/openapi.yaml"], &fromYAML))
			asJSON, err := json.Marshal(fromYAML)
			require.NoError(t, err)
			assert.JSONEq(t, string(asJSON), rec.Body.String(), "doc.json is the yaml")
		}
	}
}

type swaggerDoc string

func (d swaggerDoc) ReadDoc() string { return string(d) }

// docSpec is the value of const Spec in the generated doc.go.
func docSpec(t *testing.T, src []byte) string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "doc.go", src, 0)
	require.NoError(t, err)
	for _, d := range file.Decls {
		gen, ok := d.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		vs := gen.Specs[0].(*ast.ValueSpec)
		require.Equal(t, "Spec", vs.Names[0].Name)
		s, err := strconv.Unquote(vs.Values[0].(*ast.BasicLit).Value)
		require.NoError(t, err)
		return s
	}
	t.Fatal("doc.go declares no Spec")
	return ""
}

func TestGenerator_NoSwaggerNoDoc(t *testing.T) {
	entries := openAPIEntries()
	entries[len(entries)-1] = pkgDoc("server/rest", ann("Server", "type=rest, plugins=[recover]"))
	spec, err := newOpenAPISpec(t, entries)
	require.NoError(t, err)
	g := NewGenerator(spec, testOptions("/src/app"))
	files, err := g.Render(context.Background())
	require.NoError(t, err)
	assert.NotContains(t, files, "builder/api/openapi/doc.go")
	assert.NotContains(t, string(files["builder/api/rest_module.go"]), "openapi")
	api, err := g.RenderAPI()
	require.NoError(t, err)
	assert.Contains(t, api, "api/openapi.yaml", "the yaml does not need the plugin")
}

func TestNewSpec_OpenAPIErrors(t *testing.T) {
	route := func(anns ...annotation.Annotation) annotation.Entry {
		return decl("orders", "Handler", "Put", echoHandler, errResult,
			append([]annotation.Annotation{ann("REST", "method=PUT, path=/orders/:id")}, anns...)...)
	}
	cases := []struct {
		name  string
		entry annotation.Entry
		is    func(error) bool
		msg   string
	}{
		{"unknown @Response type", route(ann("Response", "type=Nope")), errors.IsNotFound, "type Nope does not exist"},
		{"unknown @Request type", route(ann("Request", "type=orders.Nope")), errors.IsNotFound, "type orders.Nope does not exist"},
		{"type of a package the file does not import", route(ann("Request", "type=other.Order")), errors.IsNotFound, "not in a package the file imports"},
		{"path @Param not in the path", route(ann("Param", "in=path, name=sku")), errors.IsNotValid, "path parameter sku is not in the path"},
		{"repeated status", route(ann("Response", "status=200"), ann("Response", "type=Order")), errors.IsAlreadyExists, "status 200 is repeated"},
		{"repeated @Request", route(ann("Request", "type=Order"), ann("Request", "type=Item")), errors.IsNotValid, "is repeated; a route has one body"},
		{"status out of range", route(ann("Response", "status=99")), errors.IsNotValid, "99 is not an HTTP status"},
		{"unknown @Param in", route(ann("Param", "in=cookie, name=a")), errors.IsNotValid, "in=cookie is not one of"},
		{"unknown @Param type", route(ann("Param", "in=query, name=a, type=date")), errors.IsNotValid, "type=date is not one of"},
		{"repeated @Param", route(ann("Param", "in=query, name=a"), ann("Param", "in=query, name=a")), errors.IsAlreadyExists, "query parameter a is repeated"},
		{"unknown key", route(ann("Response", "code=200")), errors.IsNotValid, "code"},
		{"@Response without @REST", decl("orders", "Handler", "Put", echoHandler, errResult, ann("Response", "type=Order")), errors.IsNotValid, "has no @REST"},
		{"two swagger servers", pkgDoc("server/admin", ann("Server", "type=rest, name=admin, plugins=[swagger]")), errors.IsNotValid, "list the swagger plugin"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			entries := openAPIEntries(c.entry)
			if c.name == "two swagger servers" {
				entries = append(entries, decl("probe", "", "Live", echoHandler, errResult, ann("REST", "method=GET, path=/live, server=admin")))
			}
			_, err := newOpenAPISpec(t, entries)
			require.Error(t, err)
			assert.True(t, c.is(err), "got %v", err)
			assert.Contains(t, err.Error(), c.msg)
		})
	}
}

func TestNewSpec_OpenAPITypesNeedALoader(t *testing.T) {
	_, err := newTestSpec(t, openAPIEntries())
	require.Error(t, err)
	assert.True(t, errors.IsNotValid(err), "got %v", err)
	assert.Contains(t, err.Error(), "needs a PackageLoader")
}

func TestGenerator_RenderAPIRepeatedRoute(t *testing.T) {
	spec, err := newOpenAPISpec(t, openAPIEntries(
		decl("orders", "Handler", "Other", echoHandler, errResult, ann("REST", "method=PATCH, path=/orders/:key"))))
	require.NoError(t, err)
	_, err = NewGenerator(spec, testOptions("/src/app")).RenderAPI()
	require.Error(t, err)
	assert.True(t, errors.IsAlreadyExists(err), "/orders/:id and /orders/:key are one OpenAPI path: got %v", err)
}

// TestErrorSchemas_MatchRestResponse fails when restresponse.Error, what the
// errorHandler plugin writes, drifts from the Error schema of the specs.
func TestErrorSchemas_MatchRestResponse(t *testing.T) {
	pkgs, err := LoadPackages(".")(restResponsePath)
	require.NoError(t, err)
	errType := pkgs[restResponsePath].Scope().Lookup(errorSchema).Type()

	sb := newSchemaBuilder()
	sb.collect(errType)
	names := sb.names()
	got := map[string]*schema{}
	for key := range sb.named {
		got[names[key]] = sb.structSchema(sb.named[key], names)
	}
	assert.Equal(t, got, errorSchemas(names))
}

func TestGenerate_WritesTheOpenAPISpec(t *testing.T) {
	root := fixture(t, validApp())
	ctx := context.Background()
	out, cmd := filepath.Join(root, "gen"), filepath.Join(root, "cmd")
	require.NoError(t, Generate(ctx, root, out, cmd))

	yamlPath := filepath.Join(root, "api", "api", "openapi.yaml")
	got, err := os.ReadFile(yamlPath)
	require.NoError(t, err)
	assert.Contains(t, string(got), "/value:")

	writeFile(t, yamlPath, apiHeader+"\nopenapi: 3.0.3\n")
	writeFile(t, filepath.Join(root, "api", "old", "openapi.yaml"), apiHeader+"\nopenapi: 3.0.3\n")
	writeFile(t, filepath.Join(root, "api", "hand.yaml"), "openapi: 3.0.3\n")
	stale, err := Stale(ctx, root, out, cmd)
	require.NoError(t, err)
	assert.Equal(t, []string{"api/api/openapi.yaml", "api/old/openapi.yaml"}, stale, "a changed or left-over spec is stale; a handwritten one is not")

	require.NoError(t, Generate(ctx, root, out, cmd))
	assert.NoFileExists(t, filepath.Join(root, "api", "old", "openapi.yaml"))
	assert.FileExists(t, filepath.Join(root, "api", "hand.yaml"))
	stale, err = Stale(ctx, root, out, cmd)
	require.NoError(t, err)
	assert.Empty(t, stale)
}

func TestGenerate_NeverOverwritesAHandwrittenSpec(t *testing.T) {
	root := fixture(t, validApp())
	yamlPath := filepath.Join(root, "api", "api", "openapi.yaml")
	writeFile(t, yamlPath, "openapi: 3.0.3\n")

	err := Generate(context.Background(), root, filepath.Join(root, "gen"), filepath.Join(root, "cmd"))
	require.Error(t, err)
	assert.True(t, errors.IsAlreadyExists(err), "got %v", err)
	got, err := os.ReadFile(yamlPath)
	require.NoError(t, err)
	assert.Equal(t, "openapi: 3.0.3\n", string(got))
	assert.NoDirExists(t, filepath.Join(root, "gen"), "nothing is written")
}

// docsEntries is app api with the routes of openAPIEntries on rest, which
// lists no swagger, and a docs server with no route that lists swagger and
// serves the spec of rest.
func docsEntries(docs string, extra ...annotation.Entry) []annotation.Entry {
	entries := openAPIEntries()
	entries[len(entries)-1] = pkgDoc("server/rest", ann("Server", "type=rest, plugins=[recover]"))
	entries = append(entries, pkgDoc("server/docs", ann("Server", docs)))
	return append(entries, extra...)
}

func TestGenerator_DocsServesTheSpecOfAnotherServer(t *testing.T) {
	spec, err := newOpenAPISpec(t, docsEntries("type=rest, name=docs, plugins=[recover, swagger], docs=rest"))
	require.NoError(t, err)
	require.Len(t, spec.Apps, 1)
	servers := spec.Apps[0].Servers
	require.Len(t, servers, 2, "the docs server exists without a @REST")
	docs, rest := servers[0], servers[1]
	assert.Equal(t, "docs", docs.Name)
	assert.Equal(t, KindREST, docs.Kind)
	assert.Empty(t, docs.Routes)
	assert.Equal(t, "rest", docs.Docs)
	assert.Equal(t, []string{"recover", "swagger"}, docs.Builtin)
	assert.Empty(t, rest.Docs)

	g := NewGenerator(spec, testOptions("/src/app"))
	files, err := g.Render(context.Background())
	require.NoError(t, err)
	api, err := g.RenderAPI()
	require.NoError(t, err)
	assert.Equal(t, []string{"api/openapi.yaml"}, fileNames(api), "a server without routes writes no yaml")

	docsDoor := string(files["builder/api/docs_module.go"])
	require.NotEmpty(t, docsDoor)
	assert.Contains(t, docsDoor, `openapi "example.com/app/gen/builder/api/openapi"`, "the docs door imports the spec")
	assert.Contains(t, docsDoor, "openapi.Module(),")
	assert.NotContains(t, docsDoor, "srv.Add(", "the docs server serves no route")
	assert.NotContains(t, string(files["builder/api/rest_module.go"]), "openapi", "the rest door does not import the spec")

	var fromYAML any
	require.NoError(t, yaml.Unmarshal(api["api/openapi.yaml"], &fromYAML))
	asJSON, err := json.Marshal(fromYAML)
	require.NoError(t, err)
	assert.JSONEq(t, string(asJSON), docSpec(t, files["builder/api/openapi/doc.go"]), "doc.go holds the spec of rest")
}

func TestGenerator_DocsOfItself(t *testing.T) {
	entries := openAPIEntries()
	entries[len(entries)-1] = pkgDoc("server/rest", ann("Server", "type=rest, plugins=[recover, swagger], docs=rest"))
	spec, err := newOpenAPISpec(t, entries)
	require.NoError(t, err)
	files, err := NewGenerator(spec, testOptions("/src/app")).Render(context.Background())
	require.NoError(t, err)
	_, want := renderAPI(t)
	assert.Equal(t, string(want["builder/api/openapi/doc.go"]), string(files["builder/api/openapi/doc.go"]), "docs= naming the server itself changes nothing")
	assert.Equal(t, string(want["builder/api/rest_module.go"]), string(files["builder/api/rest_module.go"]))
}

func TestNewSpec_DocsErrors(t *testing.T) {
	tool := decl("probe", "", "Status", toolParams, toolResults, ann("MCP", ""))
	cases := []struct {
		name    string
		entries []annotation.Entry
		is      func(error) bool
		msg     string
	}{
		{"unknown server", docsEntries("type=rest, name=docs, plugins=[swagger], docs=nope"), errors.IsNotFound, "has no server nope"},
		{"not a REST server", docsEntries("type=rest, name=docs, plugins=[swagger], docs=mcp", tool), errors.IsNotValid, "serves mcp"},
		{"server without routes", docsEntries("type=rest, name=docs, plugins=[swagger], docs=docs"), errors.IsNotValid, "has no @REST"},
		{"docs without swagger", docsEntries("type=rest, name=docs, plugins=[recover], docs=rest"), errors.IsNotValid, "swagger"},
		{"docs on another type", docsEntries("type=mcp, name=docs, docs=rest"), errors.IsNotValid, "docs= applies to type=rest"},
		{"two swagger servers", func() []annotation.Entry {
			entries := openAPIEntries()
			return append(entries, pkgDoc("server/docs", ann("Server", "type=rest, name=docs, plugins=[swagger], docs=rest")))
		}(), errors.IsNotValid, "list the swagger plugin"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := newOpenAPISpec(t, c.entries)
			require.Error(t, err)
			assert.True(t, c.is(err), "got %v", err)
			assert.Contains(t, err.Error(), c.msg)
		})
	}
}
