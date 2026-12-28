package httpapi

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
)

var contract = sync.OnceValues(func() (*openapi3.T, error) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		return nil, err
	}
	return doc, doc.Validate(context.Background())
})

// patterns finds the route of a request the way the server does.
var patterns = sync.OnceValue(func() *http.ServeMux {
	mux := http.NewServeMux()
	for _, r := range (&api{}).routes() {
		mux.HandleFunc(r.pattern, func(http.ResponseWriter, *http.Request) {})
	}
	return mux
})

// checkContract validates an answer against api/openapi.yaml.
func checkContract(t *testing.T, r *http.Request, res *httptest.ResponseRecorder) {
	t.Helper()
	doc, err := contract()
	if err != nil {
		t.Fatal(err)
	}
	_, pattern := patterns().Handler(r)
	if pattern == "" {
		return
	}
	method, path, _ := strings.Cut(pattern, " ")
	path = strings.TrimPrefix(path, doc.Servers[0].URL)
	item := doc.Paths.Value(path)
	if item == nil || item.GetOperation(method) == nil {
		t.Errorf("%s is not in api/openapi.yaml", pattern)
		return
	}
	body := res.Body.String()
	// No test provokes a failure of the server: a 500 is a bug, not an answer to validate.
	if res.Code >= 500 && res.Code != 503 {
		t.Errorf("%s answered %d %s", pattern, res.Code, body)
		return
	}
	// What any route may answer, described once at the top of the contract.
	if res.Code == 413 || res.Code == 415 || strings.Contains(body, `"code":"cross_origin"`) ||
		res.Code == 400 && strings.Contains(body, `"code":"invalid_request","field":"query"`) ||
		res.Code == 410 && strings.HasPrefix(path, "/spaces/{space}") && strings.Contains(body, `"code":"space_deleted"`) {
		return
	}
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: r,
			Route: &routers.Route{Spec: doc, Path: path, PathItem: item, Method: method, Operation: item.GetOperation(method)}},
		Status: res.Code, Header: res.Header(), Body: io.NopCloser(strings.NewReader(body)),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	if err := openapi3filter.ValidateResponse(context.Background(), input); err != nil {
		t.Errorf("%s answered %d %s against the contract: %v", pattern, res.Code, body, err)
	}
}

// The matrix and the contract know the routes of routes(). This reads the source so that no other
// registration slips past them: a new pattern outside routes() has to be added here, in sight.
func TestNoRouteOutsideRoutes(t *testing.T) {
	outside := []string{`"/mcp"`, `"GET /healthz"`, `"/api/"`, `r.pattern`, `"/"`}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	set := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if f, ok := call.Fun.(*ast.SelectorExpr); ok && (f.Sel.Name == "Handle" || f.Sel.Name == "HandleFunc") {
				found = append(found, types.ExprString(call.Args[0]))
			}
			return true
		})
	}
	slices.Sort(found)
	slices.Sort(outside)
	if !slices.Equal(found, outside) {
		t.Fatalf("registered %q\nwant %q: serve API routes through routes()", found, outside)
	}
}

func TestEveryRouteIsInContract(t *testing.T) {
	doc, err := contract()
	if err != nil {
		t.Fatal(err)
	}
	if !doc.IsOpenAPI31OrLater() {
		t.Fatalf("openapi = %s", doc.OpenAPI)
	}
	var described, served []string
	for path, item := range doc.Paths.Map() {
		for method := range maps.Keys(item.Operations()) {
			described = append(described, method+" "+doc.Servers[0].URL+path)
		}
	}
	for _, r := range (&api{}).routes() {
		served = append(served, r.pattern)
	}
	slices.Sort(described)
	slices.Sort(served)
	if !slices.Equal(described, served) {
		t.Fatalf("described %q\nserved %q", described, served)
	}
}

// What a route accepts in its query is what the contract declares for it, neither more nor less.
func TestRoutesDeclareTheQueryOfTheContract(t *testing.T) {
	doc, err := contract()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range (&api{}).routes() {
		method, path, _ := strings.Cut(r.pattern, " ")
		item := doc.Paths.Value(strings.TrimPrefix(path, doc.Servers[0].URL))
		if item == nil || item.GetOperation(method) == nil {
			t.Errorf("%s is not in api/openapi.yaml", r.pattern)
			continue
		}
		var declared []string
		for _, p := range slices.Concat(item.Parameters, item.GetOperation(method).Parameters) {
			if p.Value.In == openapi3.ParameterInQuery {
				declared = append(declared, p.Value.Name)
			}
		}
		slices.Sort(declared)
		if served := slices.Sorted(slices.Values(r.query)); !slices.Equal(served, declared) {
			t.Errorf("%s accepts %q, the contract declares %q", r.pattern, served, declared)
		}
	}
}
