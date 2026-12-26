package httpapi

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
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
	// What any route may answer, described once at the top of the contract.
	if res.Code == 413 || res.Code == 415 || res.Code == 500 || strings.Contains(body, `"code":"cross_origin"`) {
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
