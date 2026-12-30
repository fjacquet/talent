package ledger

import (
	"reflect"
	"strings"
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

// An interface left empty would only fail at the first request that needs it.
func TestNewWiresEverything(t *testing.T) {
	s := reflect.ValueOf(New(nil, time.Now)).Elem()
	visited := map[string]bool{}
	for i := range s.NumField() {
		if f := s.Type().Field(i); !f.Anonymous || !strings.HasSuffix(f.Name, "Service") {
			continue
		}
		domain := s.Field(i).Elem()
		visited[domain.Type().String()] = true
		for j := range domain.NumField() {
			// A public one may stay nil: no Quotes asks nothing outside.
			if v := domain.Field(j); v.Kind() == reflect.Interface && !domain.Type().Field(j).IsExported() && v.IsNil() {
				t.Errorf("%s.%s is not filled", domain.Type(), domain.Type().Field(j).Name)
			}
		}
	}
	// A walk that finds no domain would pass whatever New leaves empty.
	for _, name := range []string{"accounts.Service", "names.Service", "entries.Service", "claims.Service", "loans.Service", "budgets.Service", "securities.Service", "reports.Service", "plan.Service", "tax.Service", "imports.Service", "export.Service"} {
		if !visited[name] {
			t.Errorf("%s was not visited", name)
		}
	}
}
