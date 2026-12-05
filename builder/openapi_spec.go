package builder

import (
	"go/ast"
	"go/parser"
	"go/types"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/xgodev/boost/annotation"
	"github.com/xgodev/boost/model/errors"
)

// requestArgs are the arguments of @Request(type=CreateOrder).
type requestArgs struct {
	Type string `attr:"type"`
}

// responseArgs are the arguments of
// @Response(status=201, type=order.Order, description=Created).
type responseArgs struct {
	Status      int    `attr:"status"`
	Type        string `attr:"type"`
	Description string `attr:"description"`
}

// paramArgs are the arguments of
// @Param(in=query, name=limit, type=integer, required=true, description=...).
type paramArgs struct {
	In          string `attr:"in"`
	Name        string `attr:"name"`
	Type        string `attr:"type"`
	Required    bool   `attr:"required"`
	Description string `attr:"description"`
}

var (
	requestKeys  = []string{"type"}
	responseKeys = []string{"status", "type", "description"}
	paramKeys    = []string{"in", "name", "type", "required", "description"}

	paramIns   = map[string]bool{"query": true, "path": true, "header": true}
	paramTypes = map[string]bool{"string": true, "integer": true, "number": true, "boolean": true}

	// pathParam matches a parameter of an echo path: :id, or the * wildcard.
	pathParam = regexp.MustCompile(`:([^/]+)|\*`)
)

// wildcardParam names the * of an echo path in the OpenAPI spec.
const wildcardParam = "wildcard"

// routeDoc is what the @Request, @Response and @Param of a handler say,
// shared by every @REST of the handler.
type routeDoc struct {
	request   *typeExpr
	responses []responseDoc
	params    []Param
}

type responseDoc struct {
	status      int
	typ         *typeExpr
	description string
}

// typeExpr is a type written in an annotation, resolved once its packages
// are loaded.
type typeExpr struct {
	entry    annotation.Entry
	expr     string
	where    string
	resolved types.Type
}

// isRouteDoc reports whether the annotation documents a @REST handler.
func isRouteDoc(name string) bool {
	return name == "Request" || name == "Response" || name == "Param"
}

// checkRouteDoc fails when an entry has @Request, @Response or @Param and
// no @REST.
func checkRouteDoc(entry annotation.Entry) error {
	var doc string
	for _, ann := range entry.Annotations {
		if ann.Name == "REST" {
			return nil
		}
		if isRouteDoc(ann.Name) && doc == "" {
			doc = ann.Name
		}
	}
	if doc == "" {
		return nil
	}
	return errors.NotValidf("@%s on %s documents a @REST handler, and %s has no @REST", doc, declName(entry), declName(entry))
}

// routeDoc parses the @Request, @Response and @Param of the handler once.
func (b *specBuilder) routeDoc(entry annotation.Entry) (*routeDoc, error) {
	key := declName(entry)
	if doc, ok := b.docs[key]; ok {
		return doc, nil
	}
	where := key
	doc := &routeDoc{}
	statuses := map[int]bool{}
	params := map[string]bool{}
	for _, ann := range entry.Annotations {
		switch ann.Name {
		case "Request":
			var args requestArgs
			if err := decode(ann, where, requestKeys, &args); err != nil {
				return nil, err
			}
			if doc.request != nil {
				return nil, errors.NotValidf("@Request on %s is repeated; a route has one body", where)
			}
			if args.Type == "" {
				return nil, errors.NotValidf("@Request on %s: type is required", where)
			}
			doc.request = b.typeExpr(entry, args.Type, "@Request on "+where)
		case "Response":
			var args responseArgs
			if err := decode(ann, where, responseKeys, &args); err != nil {
				return nil, err
			}
			status := args.Status
			if status == 0 {
				status = http.StatusOK
			}
			if status < 100 || status > 599 {
				return nil, errors.NotValidf("@Response on %s: status %d is not an HTTP status", where, status)
			}
			if statuses[status] {
				return nil, errors.AlreadyExistsf("@Response on %s: status %d is repeated", where, status)
			}
			statuses[status] = true
			resp := responseDoc{status: status, description: args.Description}
			if args.Type != "" {
				resp.typ = b.typeExpr(entry, args.Type, "@Response on "+where)
			}
			doc.responses = append(doc.responses, resp)
		case "Param":
			var args paramArgs
			if err := decode(ann, where, paramKeys, &args); err != nil {
				return nil, err
			}
			args.Type = orDefault(args.Type, "string")
			switch {
			case !paramIns[args.In]:
				return nil, errors.NotValidf("@Param on %s: in=%s is not one of %s", where, args.In, strings.Join(sortedNames(paramIns), ", "))
			case args.Name == "":
				return nil, errors.NotValidf("@Param on %s: name is required", where)
			case !paramTypes[args.Type]:
				return nil, errors.NotValidf("@Param on %s: type=%s is not one of %s", where, args.Type, strings.Join(sortedNames(paramTypes), ", "))
			}
			if params[args.In+" "+args.Name] {
				return nil, errors.AlreadyExistsf("@Param on %s: %s parameter %s is repeated", where, args.In, args.Name)
			}
			params[args.In+" "+args.Name] = true
			doc.params = append(doc.params, Param{In: args.In, Name: args.Name, Type: args.Type,
				Required: args.Required || args.In == "path", Description: args.Description})
		}
	}
	sort.Slice(doc.responses, func(i, j int) bool { return doc.responses[i].status < doc.responses[j].status })
	b.docs[key] = doc
	return doc, nil
}

func (b *specBuilder) typeExpr(entry annotation.Entry, expr, where string) *typeExpr {
	t := &typeExpr{entry: entry, expr: expr, where: where}
	b.types = append(b.types, t)
	return t
}

// routeParams returns the parameters of the path, documented by the
// @Param in=path of the same name, then the other @Param. A @Param in=path
// the path does not have is NotValid.
func routeParams(doc *routeDoc, path, where string) ([]Param, error) {
	var params []Param
	inPath := map[string]bool{}
	for _, m := range pathParam.FindAllStringSubmatch(path, -1) {
		name := m[1]
		if m[0] == "*" {
			name = wildcardParam
		}
		inPath[name] = true
		param := Param{In: "path", Name: name, Type: "string", Required: true}
		for _, p := range doc.params {
			if p.In == "path" && p.Name == name {
				param = p
			}
		}
		params = append(params, param)
	}
	for _, p := range doc.params {
		if p.In != "path" {
			params = append(params, p)
			continue
		}
		if !inPath[p.Name] {
			return nil, errors.NotValidf("@Param on %s: path parameter %s is not in the path %s", where, p.Name, path)
		}
	}
	return params, nil
}

// openAPIPath turns an echo path into an OpenAPI path: /orders/:id is
// /orders/{id} and * is {wildcard}.
func openAPIPath(path string) string {
	return pathParam.ReplaceAllStringFunc(path, func(m string) string {
		if m == "*" {
			return "{" + wildcardParam + "}"
		}
		return "{" + m[1:] + "}"
	})
}

// loadRouteTypes resolves the types of @Request and @Response with one call
// to load and sets them in the routes.
func (b *specBuilder) loadRouteTypes(load PackageLoader) error {
	if len(b.types) == 0 {
		return nil
	}
	if load == nil {
		return errors.NotValidf("%s needs a PackageLoader to read the type %s", b.types[0].where, b.types[0].expr)
	}

	parsed := make([]ast.Expr, len(b.types))
	paths := map[string]bool{}
	for i, t := range b.types {
		expr, err := parser.ParseExpr(t.expr)
		if err != nil {
			return errors.NotValidf("%s: type %q does not parse: %v", t.where, t.expr, err)
		}
		parsed[i] = expr
		var failure error
		ast.Inspect(expr, func(n ast.Node) bool {
			if failure != nil {
				return false
			}
			switch e := n.(type) {
			case *ast.SelectorExpr:
				pkg, ok := e.X.(*ast.Ident)
				if !ok || t.entry.Imports[pkg.Name] == "" {
					failure = errors.NotFoundf("%s: type %s is not in a package the file imports", t.where, types.ExprString(e))
					return false
				}
				paths[t.entry.Imports[pkg.Name]] = true
				return false
			case *ast.Ident:
				paths[t.entry.Path] = true
			}
			return true
		})
		if failure != nil {
			return failure
		}
	}

	pkgs, err := load(sortedNames(paths)...)
	if err != nil {
		return err
	}
	for i, t := range b.types {
		resolved, err := resolveType(t, parsed[i], pkgs)
		if err != nil {
			return err
		}
		t.resolved = resolved
	}
	return nil
}

// resolveType is the type expr names: a named type, predeclared or of a
// loaded package, or a pointer, slice or map of one.
func resolveType(t *typeExpr, expr ast.Expr, pkgs map[string]*types.Package) (types.Type, error) {
	lookup := func(path, name string) (types.Type, error) {
		pkg := pkgs[path]
		if pkg == nil {
			return nil, errors.NotFoundf("%s: package %s of type %s was not loaded", t.where, path, t.expr)
		}
		obj, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok {
			return nil, errors.NotFoundf("%s: type %s does not exist in %s", t.where, t.expr, path)
		}
		return obj.Type(), nil
	}

	switch e := expr.(type) {
	case *ast.Ident:
		if obj, ok := types.Universe.Lookup(e.Name).(*types.TypeName); ok {
			return obj.Type(), nil
		}
		return lookup(t.entry.Path, e.Name)
	case *ast.SelectorExpr:
		return lookup(t.entry.Imports[e.X.(*ast.Ident).Name], e.Sel.Name)
	case *ast.StarExpr:
		elem, err := resolveType(t, e.X, pkgs)
		if err != nil {
			return nil, err
		}
		return types.NewPointer(elem), nil
	case *ast.ArrayType:
		if e.Len != nil {
			break
		}
		elem, err := resolveType(t, e.Elt, pkgs)
		if err != nil {
			return nil, err
		}
		return types.NewSlice(elem), nil
	case *ast.MapType:
		key, err := resolveType(t, e.Key, pkgs)
		if err != nil {
			return nil, err
		}
		elem, err := resolveType(t, e.Value, pkgs)
		if err != nil {
			return nil, err
		}
		return types.NewMap(key, elem), nil
	}
	return nil, errors.NotValidf("%s: type %s must be a type name, pkg.Name, or a pointer, slice or map of one", t.where, t.expr)
}

// setRouteTypes copies the resolved types of the docs into the routes.
func (b *specBuilder) setRouteTypes() {
	for _, a := range b.apps {
		for _, srv := range a.servers {
			for i := range srv.Routes {
				route := &srv.Routes[i]
				doc := b.docs[declName(route.Handler.Entry)]
				if doc == nil {
					continue
				}
				if doc.request != nil {
					route.Request = doc.request.resolved
				}
				route.Responses = nil
				for _, r := range doc.responses {
					resp := Response{Status: r.status, Description: r.description}
					if r.typ != nil {
						resp.Type = r.typ.resolved
					}
					route.Responses = append(route.Responses, resp)
				}
			}
		}
	}
}

// routeTags reads tags= of @REST, one tag or a list; the handler's package
// when unset.
func routeTags(raw, where string, entry annotation.Entry) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.HasPrefix(raw, "[") {
		return []string{raw}, nil
	}
	tags, err := parseList(raw, "@REST on "+where, "tags")
	if err != nil {
		return nil, err
	}
	if len(tags) == 0 {
		tags = []string{entry.Package}
	}
	return tags, nil
}
