package httpapi

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/testdb"
)

// What is planned is in the answers as the description has them: of a line, of the month and of the list.
func TestBudgetPlannedAnswers(t *testing.T) {
	w := newWorld(t)
	f := testdb.Seed(t, w.db)
	alice := w.signedIn(f.Alice.User)
	path := "/spaces/" + f.Alice.Space.String()
	today := w.svc.Now()
	month := today.Format("2006-01") + "-01"
	budget := alice.want(alice.do("POST", path+"/budgets", `{"name":"Home","currency":"CHF","account_ids":["`+f.Joint.String()+`"],
		"lines":[{"side":"spent","amount":{"amount":"100.00","currency":"CHF"},"every":1,"unit":"month","starts_on":"`+month+`"}]}`), 201)["id"].(string)
	alice.want(alice.do("POST", path+"/operations", `{"id":"`+uuid.NewV7().String()+`","account_id":"`+f.Joint.String()+`",
		"amount":{"amount":"-9.00","currency":"CHF"},"operated_on":"`+today.AddDate(0, 0, 40).Format("2006-01-02")+`"}`), 201)

	next := today.AddDate(0, 0, 40).Format("2006-01-02")
	got := alice.want(alice.do("GET", path+"/budgets?date="+next, nil), 200)["budgets"].([]any)[0].(map[string]any)
	line := got["lines"].([]any)[0].(map[string]any)
	planned := func(of any) any { return of.(map[string]any)["amount"] }
	if planned(line["planned"]) != "9.00" || planned(got["month"].(map[string]any)["planned"]) != "9.00" || planned(got["outside_planned"]) != "0.00" {
		t.Fatalf("budget = %v", got)
	}
	page := alice.want(alice.do("GET", path+"/operations?budget="+budget+"&line="+line["id"].(string)+"&state=planned&date="+next, nil), 200)
	if page["count"] != 1.0 || planned(page["totals"].([]any)[0]) != "-9.00" {
		t.Fatalf("page = %v", page)
	}
}
