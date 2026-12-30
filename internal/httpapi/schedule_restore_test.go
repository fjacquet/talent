package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger/export"
)

// A series of somebody else comes back waiting to be taken up, one of transfers with both its sides,
// and the payee of a series comes with it, under the name it has now.
func TestRestoreSeries(t *testing.T) {
	s := restorable(t)
	create := func(person int, id, start, body string) {
		t.Helper()
		c := s.clients[person]
		c.want(c.do("POST", s.fill("/spaces/{space}/schedules", person), s.fill(`{"id":"`+id+`",`+body+`,"every":1,"unit":"month","start":"`+start+`"}`, person)),
			http.StatusCreated)
	}
	const theirs, transfer = "01920000-0000-7000-8000-0000000000b1", "01920000-0000-7000-8000-0000000000b2"
	// Written today: an occurrence on the shared account makes the payee common, as any operation does.
	create(editor, theirs, time.Now().Format(time.DateOnly), `"account_id":"{joint}","amount":{"amount":"-9.00","currency":"CHF"},"payee":"Series-only"`)
	create(holder, transfer, "2100-01-01", `"account_id":"{private}","to_account_id":"{joint}","amount":{"amount":"7.00","currency":"CHF"},"received":{"amount":"7.00","currency":"CHF"}`)
	// Its step changes: the day it did comes with it.
	c := s.clients[holder]
	c.want(c.do("PATCH", s.fill("/spaces/{space}/schedules/"+transfer, holder),
		`{"version":1,"amount":{"amount":"7.00","currency":"CHF"},"received":{"amount":"7.00","currency":"CHF"},"every":3,"unit":"month","start":"2100-01-01"}`),
		http.StatusOK)
	stepFrom := func(w *world) string {
		return w.texts("SELECT coalesce(step_from::text, '') FROM talent.schedule WHERE id = $1", transfer)[0]
	}
	s.superExec(t, "UPDATE talent.payee SET name = 'Series-renamed' WHERE name = 'Series-only'")
	zipped := s.export(t, holder, "fr")
	var d export.Document
	if err := json.Unmarshal([]byte(unzip(t, zipped)["talent.json"]), &d); err != nil {
		t.Fatal(err)
	}
	var payee *string
	for _, x := range d.Schedules {
		if x.ID.String() != theirs {
			continue
		}
		for _, p := range d.Payees {
			if x.Template.PayeeID != nil && p.ID == *x.Template.PayeeID && p.Name == x.Template.Payee {
				payee = &x.Template.Payee
			}
		}
	}
	if payee == nil || *payee != "Series-renamed" {
		t.Fatalf("the export does not hold the payee of the series: %+v", d.Schedules)
	}
	other := newWorld(t)
	link, err := other.restore(zipped)
	if err != nil {
		t.Fatal(err)
	}
	if was, is := stepFrom(s.world), stepFrom(other); was == "" || was != is {
		t.Errorf("step_from = %q, was %q", is, was)
	}
	again := other.register(link)
	list := again.want(again.do("GET", "/spaces/"+again.spaces()[0]+"/schedules", ""), http.StatusOK)["schedules"].([]any)
	seen := 0
	for _, x := range list {
		m := x.(map[string]any)
		switch m["id"] {
		case theirs:
			seen++
			if m["stopped"] != true || m["payee"] != "Series-renamed" || m["payee_id"] == nil {
				t.Errorf("of another person = %v", m)
			}
		case transfer:
			seen++
			if m["stopped"] != false || m["to_account_id"] == nil {
				t.Errorf("of transfers = %v", m)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("series = %v", list)
	}
}
