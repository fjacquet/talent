package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

// The copy that a device keeps: the same content gives the same tag, and what happens out of sight
// changes neither.
func TestCopyTag(t *testing.T) {
	s := newStage(t, false)
	ctx := context.Background()
	var alice store.Who
	if err := s.db.Super.QueryRow(ctx, "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
		s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
		t.Fatal(err)
	}
	get := func(person int, tag string) *httptest.ResponseRecorder {
		c := s.clients[person]
		c.headers = map[string]string{"If-None-Match": tag}
		return c.do("GET", s.fill("/spaces/{space}/copy", person), nil)
	}
	first := get(editor, "")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || tag == "" {
		t.Fatalf("copy: %d %s, tag %q", first.Code, first.Body, tag)
	}
	if res := get(editor, tag); res.Code != http.StatusNotModified || res.Body.Len() != 0 {
		t.Fatalf("unchanged: %d %s", res.Code, res.Body)
	}

	m, err := money.Parse("-12.34", "CHF")
	if err != nil {
		t.Fatal(err)
	}
	day := terms.Date(s.now.Format("2006-01-02"))
	create := func(account string) {
		t.Helper()
		if _, err := s.ledger.Entries.CreateOperation(ctx, alice, entries.OperationInput{ID: uuid.NewV7(),
			Account: uuid.MustParse(account), Amount: m, OperatedOn: &day}); err != nil {
			t.Fatal(err)
		}
	}
	create(s.values["private"])
	if res := get(editor, tag); res.Code != http.StatusNotModified {
		t.Fatalf("a hidden write changed the copy: %d", res.Code)
	}
	create(s.values["joint"])
	if res := get(editor, tag); res.Code != http.StatusOK || res.Header().Get("ETag") == tag {
		t.Fatalf("a seen write left the tag: %d", res.Code)
	}
}

// An entry kept on a device names who typed it: another person's session writes nothing.
func TestEntryOfAnotherPerson(t *testing.T) {
	s := newStage(t, false)
	c := s.clients[editor]
	var me struct{ ID string }
	if err := json.Unmarshal(c.do("GET", "/me", nil).Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	send := func(user string) *httptest.ResponseRecorder {
		c.headers = map[string]string{"Talent-User": user}
		return c.do("POST", s.fill("/spaces/{space}/operations", editor),
			s.fill(`{"id":"{newOp}","account_id":"{joint}","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-01"}`, editor))
	}
	before := s.ledgerState(t)
	if res := send(uuid.NewV7().String()); res.Code != http.StatusConflict || field(t, res.Body.String(), "code") != "other_user" {
		t.Fatalf("another person: %d %s", res.Code, res.Body)
	}
	if s.ledgerState(t) != before {
		t.Fatal("something was written")
	}
	if res := send(me.ID); res.Code != http.StatusCreated {
		t.Fatalf("own entry: %d %s", res.Code, res.Body)
	}
}
