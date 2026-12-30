package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

// What is random by nature, or the clock's.
var random = regexp.MustCompile(`[0-9a-f]{64}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|\d{4}-\d\d-\d\dT[0-9:.]+Z`)

// Two worlds that differ only by what happens out of Erin's sight, and of Bruno's, give them the same
// answers: no number tells them what was done there, nor how often.
func TestHiddenActivityChangesNoAnswer(t *testing.T) {
	for _, person := range []int{editor, none} {
		t.Run(personNames[person], func(t *testing.T) {
			quiet, busy := answers(t, person, 0), answers(t, person, 3)
			if quiet != busy {
				q, b := strings.Split(quiet, "\n"), strings.Split(busy, "\n")
				for i := range min(len(q), len(b)) {
					if q[i] != b[i] {
						t.Errorf("answer %d differs:\n%s\n%s", i, q[i], b[i])
					}
				}
			}
		})
	}
}

// answers is what person is told while acting on an account of their own, with hidden writes of Alice
// on an account of hers between the steps.
func answers(t *testing.T, person, hidden int) string {
	t.Helper()
	s := newStage(t, false)
	ctx := context.Background()
	var alice store.Who
	if err := s.db.Super.QueryRow(ctx, "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
		s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
		t.Fatal(err)
	}
	// A position of Alice alone, on which she acts while nobody sees, under a symbol that person uses too.
	private := uuid.MustParse(s.values["privateHolding"])
	busy := func() {
		for i := range hidden {
			if _, err := s.ledger.Securities.CreateTrade(ctx, alice, securities.TradeInput{ID: uuid.NewV7(), Holding: private,
				Day: "2026-02-01", Kind: "reward", Quantity: "1"}); err != nil {
				t.Fatal(err)
			}
			if err := s.ledger.Securities.SetPrice(ctx, alice, private, terms.Date("2026-02-0"+strconv.Itoa(i+1)), "7"); err != nil {
				t.Fatal(err)
			}
			// Its symbol confirmed, and quotes written for it on behalf of nobody.
			s.quoted(alice, private, "HIDDEN"+strconv.Itoa(i), "2026-02-05")
			m, err := money.Parse("-"+strconv.Itoa(i+1)+".00", "CHF")
			if err != nil {
				t.Fatal(err)
			}
			day := terms.Date("2026-02-01")
			if _, err := s.ledger.Entries.CreateOperation(ctx, alice, entries.OperationInput{ID: uuid.NewV7(),
				Account: uuid.MustParse(s.values["private"]), Amount: m, OperatedOn: &day}); err != nil {
				t.Fatal(err)
			}
			// A series that writes, changes and ends, and a minimum.
			series := plan.ScheduleInput{ID: uuid.NewV7(), Account: uuid.MustParse(s.values["private"]),
				Template: plan.Template{Amount: m}, Rule: plan.Rule{Every: 1, Unit: "week", Start: "2026-02-01"}}
			if _, err := s.ledger.Plan.CreateSchedule(ctx, alice, series); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.ledger.Plan.RunSchedule(ctx, alice, series.ID); err != nil {
				t.Fatal(err)
			}
			if err := s.ledger.Accounts.SetMinimum(ctx, alice, series.Account, &m); err != nil {
				t.Fatal(err)
			}
		}
	}

	var log strings.Builder
	call := func(method, path, body string) string {
		busy()
		res := s.clients[person].do(method, s.fill(path, person), s.fill(body, person))
		log.WriteString(method + " " + random.ReplaceAllString(path, "*") + " " + strconv.Itoa(res.Code))
		res.Result().Header.Write(&headerLine{&log})
		log.WriteString(" " + random.ReplaceAllString(strings.TrimSpace(res.Body.String()), "*") + "\n")
		if res.Code >= http.StatusBadRequest && res.Code != http.StatusConflict {
			t.Fatalf("%s %s: %d %s", method, path, res.Code, res.Body)
		}
		return res.Body.String()
	}
	account := field(t, call("POST", "/spaces/{space}/accounts",
		`{"name":"Own","type":"cash","currency":"CHF","opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2026-01-01"}`), "id")
	id := uuid.NewV7().String()
	call("POST", "/spaces/{space}/operations", `{"id":"`+id+`","account_id":"`+account+`","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-01"}`)
	call("PATCH", "/spaces/{space}/operations/"+id, `{"version":1,"note":"n"}`)
	for _, path := range []string{"/members", "/accounts", "/categories", "/operations", "/operations/" + id, "/operations/" + id + "/history",
		"/payees?prefix=a", "/summary?from=2026-01-01", "/reports/spending?by=category", "/reports/spending?by=payee",
		"/reports/spending?by=account", "/reports/net-worth?step=month&from=2026-01-01", "/reports/net-worth?step=month&from=2026-01-01&securities=true", "/reports/forecast?months=12",
		"/operations?category=none&side=spent", "/operations?payee=none&side=received",
		"/operations?text=1&or_amount=1&amount_currency=CHF", "/operations?amount_gte=1&amount_lte=1", "/copy",
		"/reports/net-worth?step=auto&account=" + account,
		"/reports/running?category=none&side=spent&currency=CHF",
		"/budgets", "/goals", "/reports/saved", "/budgets/proposal?currency=CHF&account=" + account,
		"/reports/situation", "/portfolio", "/todo"} {
		call("GET", "/spaces/{space}"+path, "")
	}
	made := `{"rule":{"text":"shop","sense":"expense","excluded":true},"apply":true}`
	call("POST", "/spaces/{space}/import-rules/preview", made)
	call("POST", "/spaces/{space}/import-rules", made)
	call("GET", "/spaces/{space}/import-rules", "")
	call("POST", "/spaces/{space}/reports/saved", `{"name":"Own","period":"month","back":0,"side":"spent","by":"category","account_ids":["`+account+`"]}`)
	call("GET", "/spaces/{space}/reports/saved", "")
	series := uuid.NewV7().String()
	rule := `"amount":{"amount":"-1.00","currency":"CHF"},"every":1,"unit":"month","start":"2100-01-01"`
	call("POST", "/spaces/{space}/schedules", `{"id":"`+series+`","account_id":"`+account+`",`+rule+`}`)
	call("GET", "/spaces/{space}/schedules?until=2100-06-01", "")
	call("PATCH", "/spaces/{space}/schedules/"+series, `{"version":1,`+rule+`,"auto_confirm":true}`)
	call("PUT", "/spaces/{space}/accounts/"+account+"/minimum", `{"minimum":{"amount":"5.00","currency":"CHF"}}`)
	call("DELETE", "/spaces/{space}/schedules/"+series, `{"version":2}`)
	invest := field(t, call("POST", "/spaces/{space}/accounts",
		`{"name":"Own broker","type":"invest","currency":"CHF","opening_balance":{"amount":"100","currency":"CHF"},"opening_date":"2026-01-01"}`), "id")
	call("POST", "/spaces/{space}/accounts/"+invest+"/quote-search", `{"query":"HIDDEN0"}`)
	holding := uuid.NewV7().String()
	call("POST", "/spaces/{space}/holdings", `{"id":"`+holding+`","account_id":"`+invest+`","name":"Own","symbol":"HID1","nature":"security","currency":"CHF"}`)
	call("POST", "/spaces/{space}/trades", `{"id":"`+uuid.NewV7().String()+`","holding_id":"`+holding+`","day":"2026-02-01","kind":"buy","quantity":"1","amount":{"amount":"2","currency":"CHF"}}`)
	call("POST", "/spaces/{space}/trades", `{"id":"`+uuid.NewV7().String()+`","holding_id":"`+holding+`","day":"2025-12-02","kind":"buy","quantity":"1","amount":{"amount":"2","currency":"CHF"},"opening":{"date":"2025-12-01","balance":{"amount":"102","currency":"CHF"},"was_date":"2026-01-01","was_balance":{"amount":"100","currency":"CHF"}}}`)
	call("PUT", "/spaces/{space}/holdings/"+holding+"/prices", `{"day":"2026-02-02","price":"3"}`)
	call("POST", "/spaces/{space}/prices", `{"data":"symbol;day;price;currency\nHID1;2026-02-03;4;CHF\n"}`)
	for _, path := range []string{"/accounts", "/accounts/" + invest + "/portfolio", "/holdings/" + holding,
		"/reports/net-worth?step=month&from=2026-01-01", "/reports/net-worth?step=month&from=2026-01-01&securities=true", "/reports/forecast?months=12", "/reports/net-worth?step=auto&account=" + invest,
		"/reports/situation", "/portfolio", "/todo"} {
		call("GET", "/spaces/{space}"+path, "")
	}
	preview := call("GET", "/spaces/{space}/undo", "")
	call("POST", "/spaces/{space}/undo", undoBody(t, preview))
	call("GET", "/spaces/{space}/undo", "")

	// A file of Alice's private account, with an amount that her hidden operations hold too.
	file := base64.StdEncoding.EncodeToString(camtFile("CH9300762011623852957", "2026-02-01", "-1.00", "text"))
	sent := call("POST", "/spaces/{space}/imports", `{"name":"f","data":"`+file+`"}`)
	var p imports.Preview
	if err := json.Unmarshal([]byte(sent), &p); err != nil {
		t.Fatal(err)
	}
	call("PATCH", "/spaces/{space}/imports/preview", `{"accounts":[{"key":"`+p.Accounts[0].Key+`","currency":"CHF","account_id":"`+account+`"}]}`)
	call("GET", "/spaces/{space}/imports/preview/rows", "")
	now := call("GET", "/spaces/{space}/imports/preview", "")
	done := field(t, call("POST", "/spaces/{space}/imports/preview/commit", `{"digest":"`+field(t, now, "digest")+`"}`), "id")
	call("GET", "/spaces/{space}/imports", "")
	call("GET", "/spaces/{space}/todo", "")
	call("GET", "/spaces/{space}/undo", "")
	call("DELETE", "/spaces/{space}/imports/"+done, "")
	call("GET", "/spaces/{space}/imports", "")

	statements := "/spaces/{space}/accounts/" + account + "/statements"
	draft := field(t, call("POST", statements, `{"to_on":"2026-02-28","closing":{"amount":"-1.00","currency":"CHF"}}`), "id")
	call("PUT", "/spaces/{space}/statements/"+draft+"/ticks", `{"operation_ids":["`+id+`"],"ticked":true}`)
	call("POST", "/spaces/{space}/statements/"+draft+"/close", "")
	call("GET", statements, "")
	call("GET", "/spaces/{space}/statements/"+draft, "")
	call("POST", "/spaces/{space}/statements/"+draft+"/unlock", "")
	call("DELETE", "/spaces/{space}/statements/"+draft, "")

	// The export too: its JSON and CSV are those of a world where nothing hidden was done.
	files := unzip(t, s.export(t, person, "fr"))
	for _, name := range slices.Sorted(maps.Keys(files)) {
		log.WriteString(random.ReplaceAllString(name+" "+files[name], "*") + "\n")
	}
	return log.String()
}

type headerLine struct{ b *strings.Builder }

func (h *headerLine) Write(p []byte) (int, error) {
	h.b.WriteString(" " + random.ReplaceAllString(strings.TrimSpace(string(p)), "*"))
	return len(p), nil
}

func field(t *testing.T, body, name string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	v, ok := m[name].(string)
	if !ok {
		t.Fatalf("no %s in %s", name, body)
	}
	return v
}

// undoBody takes back what preview shows.
func undoBody(t *testing.T, preview string) string {
	return `{"action_ref":"` + field(t, preview, "action_ref") + `"}`
}
