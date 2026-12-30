package ledger

import (
	"reflect"
	"testing"
	"time"
)

func TestSettingsReachEveryService(t *testing.T) {
	s := New(nil, time.Now)
	if s.db.SkipAccessChecks() || s.db.Readable("o") == "" {
		t.Fatal("no check of rights in SQL")
	}
	s.SkipAccessChecks = true
	if !s.db.SkipAccessChecks() {
		t.Error("SkipAccessChecks did not reach the DB")
	}
	if got := s.db.Readable("o"); got != "" {
		t.Errorf("Readable = %q", got)
	}
}

// httpapi holds the Service: an embedded base.DB would hand it the books by promotion.
func TestServiceOffersNoAccessToTheBooks(t *testing.T) {
	for _, name := range []string{"Write", "Read", "WriteUnnumbered", "ReadUntranslated"} {
		if _, ok := reflect.TypeFor[*Service]().MethodByName(name); ok {
			t.Errorf("Service has a method %s", name)
		}
	}
}
