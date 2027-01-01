package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/demo"
)

// A visitor of the demonstration uses its books, and reaches nothing else of the server.
func TestVisitor(t *testing.T) {
	w := newWorld(t)
	w.svc.Demo = true
	if err := demo.Fill(context.Background(), w.svc, w.ledger, time.Now()); err != nil {
		t.Fatal(err)
	}
	c := w.client()
	c.want(c.do("POST", "/auth/demo", map[string]any{"person": w.svc.DemoPeople()[0].ID}), http.StatusNoContent)
	const space = "/spaces/01900000-0000-7000-8000-000000000001"
	const id = "01900000-0000-7000-8000-0000000000ff"

	c.want(c.do("GET", space+"/accounts", nil), http.StatusOK)
	c.want(c.do("POST", space+"/categories", map[string]any{"name": "Essai", "sense": "expense"}), http.StatusCreated)

	for _, refused := range [][2]string{
		{"DELETE", "/me"},
		{"POST", "/me/tokens"},
		{"POST", "/me/credentials/begin"},
		{"POST", "/me/recovery-codes"},
		{"POST", "/spaces"},
		{"DELETE", space},
		{"POST", space + "/invitations"},
		{"POST", "/invitations/join"},
		{"DELETE", space + "/members/" + w.svc.DemoPeople()[1].ID.String()},
		{"PUT", space + "/accounts/" + id + "/logo"},
		{"PUT", space + "/payees/" + id + "/logo"},
		{"POST", space + "/logos/search"},
		{"POST", space + "/imports/preview/suggestions"},
		{"POST", space + "/holdings/" + id + "/quote-search"},
		{"POST", space + "/accounts/" + id + "/quote-search"},
	} {
		t.Log(refused)
		c.problem(c.do(refused[0], refused[1], nil), http.StatusForbidden, "demo_refused")
	}
	c.problem(c.do("PATCH", space+"/holdings/"+id, map[string]any{"quote_symbol": "ONE"}), http.StatusForbidden, "demo_refused")
}
