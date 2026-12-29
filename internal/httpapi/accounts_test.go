package httpapi

import (
	"context"
	"testing"
	"time"
)

// share adds a second member to the space of c and returns their id.
func (w *world) share(c *client, space, name string) string {
	w.t.Helper()
	m := w.client()
	m.accept(acceptBody(c.invite(space), name))
	return m.want(m.do("GET", "/me", nil), 200)["id"].(string)
}

func account(name string) map[string]any {
	return map[string]any{"name": name, "type": "current", "currency": "CHF", "opening_date": "2026-01-01",
		"opening_balance": map[string]string{"amount": "10.00", "currency": "CHF"}}
}

func TestAccessChangeNeedsRecentAuth(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	ben := w.share(ann, space, "Ben")
	base := "/spaces/" + space + "/accounts"
	id := ann.want(ann.do("POST", base, account("Joint")), 201)["id"].(string)
	w.pass(11 * time.Minute)
	ann.problem(ann.do("PUT", base+"/"+id+"/access/"+ben, map[string]string{"level": "read"}), 403, "reauth_required")
	ann.want(ann.do("POST", "/auth/reauth/finish", ann.assert(ann.do("POST", "/auth/reauth/begin", nil))), 204)
	ann.want(ann.do("PUT", base+"/"+id+"/access/"+ben, map[string]string{"level": "read"}), 204)
	ann.problem(ann.do("PUT", base+"/"+id+"/access/"+ben, map[string]string{"level": "owner"}), 400, "invalid_request")
	me := ann.want(ann.do("GET", "/me", nil), 200)["id"].(string)
	ann.problem(ann.do("PUT", base+"/"+id+"/access/"+me, map[string]string{"level": "none"}), 409, "last_holder")
	got := ann.want(ann.do("GET", base+"/"+id+"/access", nil), 200)["access"].([]any)
	if len(got) != 2 {
		t.Fatalf("access = %v", got)
	}
}

func TestHugeBalanceAnswers(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	ben := w.client()
	ben.accept(acceptBody(ann.invite(space), "Ben"))
	benID := ben.want(ben.do("GET", "/me", nil), 200)["id"].(string)
	base := "/spaces/" + space + "/accounts"
	body := account("Huge")
	body["opening_balance"] = map[string]string{"amount": "999999999999999.00", "currency": "CHF"}
	id := ann.want(ann.do("POST", base, body), 201)["id"].(string)
	ann.want(ann.do("POST", base, body), 201)
	ann.want(ann.do("PUT", base+"/"+id+"/access/"+benID, map[string]string{"level": "balance"}), 204)
	if _, err := w.db.Super.Exec(context.Background(), `WITH o AS (INSERT INTO talent.operation
		  (space_id, id, account_id, currency, amount, operated_on, state, created_by)
		  SELECT space_id, uuidv7(), account_id, 'CHF', 1, '2026-02-01', 'posted', user_id
		  FROM talent.account_access WHERE account_id = '`+id+`' AND level = 4 RETURNING *)
		INSERT INTO talent.split (space_id, id, operation_id, account_id, currency, amount, kind)
		SELECT space_id, uuidv7(), id, account_id, currency, amount, 'category' FROM o`); err != nil {
		t.Fatal(err)
	}
	got := ben.want(ben.do("GET", base, nil), 200)
	first := got["accounts"].([]any)[0].(map[string]any)
	if first["balance"] != nil || first["balance_out_of_range"] != true || got["totals_out_of_range"].([]any)[0] != "CHF" {
		t.Fatalf("answer = %v", got)
	}
	ann.want(ann.do("GET", base, nil), 200)
}

func TestAccountInputIsChecked(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	base := "/spaces/" + space + "/accounts"
	for field, value := range map[string]any{
		"name": " ", "type": "shares", "currency": "XXX", "opening_date": "2026-13-01", "iban": "CH0000000000000000000",
		"opening_balance": map[string]string{"amount": "1.00", "currency": "EUR"},
	} {
		body := account("Wallet")
		body[field] = value
		got := ann.want(ann.do("POST", base, body), 400)
		if got["code"] != "invalid_request" {
			t.Errorf("%s: %v", field, got)
		}
	}
	id := ann.want(ann.do("POST", base, account("Wallet")), 201)["id"].(string)
	ann.problem(ann.do("POST", base+"/"+id+"/close", nil), 409, "balance_not_zero")
	ann.problem(ann.do("PATCH", base+"/nope", map[string]string{"name": "x"}), 404, "not_found")
	ann.problem(ann.do("PATCH", base+"/"+id, map[string]any{"opening_balance": map[string]string{"amount": "1", "currency": "EUR"}}), 400, "invalid_request")
}

func (w *world) categoryNames(c *client, space string) (names map[string]bool) {
	w.t.Helper()
	names = map[string]bool{}
	for _, x := range c.want(c.do("GET", "/spaces/"+space+"/categories", nil), 200)["categories"].([]any) {
		names[x.(map[string]any)["name"].(string)] = true
	}
	return names
}

func TestNewSpaceHasCategories(t *testing.T) {
	w := newWorld(t)
	ann := w.client()
	finish := ann.begin(acceptBody(w.spaceInvitation(), "Ann"))
	ann.problem(ann.finish(finish[:len(finish)-1]+`,"language":"es"}`), 400, "invalid_request")
	ann.want(ann.finish(finish[:len(finish)-1]+`,"language":"fr"}`), 201)
	first := ann.spaces()[0]
	if !w.categoryNames(ann, first)["Alimentation"] {
		t.Fatal("no French categories")
	}
	join := map[string]string{"token": w.spaceInvitation(), "space_name": "Second", "timezone": "Europe/Zurich", "language": "en"}
	second := ann.want(ann.do("POST", "/invitations/join", join), 200)["space_id"].(string)
	if !w.categoryNames(ann, second)["Food"] {
		t.Fatal("no English categories")
	}
}

// With no language, a space starts in French: at creation, on joining, and by the repair route.
func TestCategoriesDefaultToFrench(t *testing.T) {
	w := newWorld(t)
	ann, first := w.founder("Ann")
	join := map[string]string{"token": w.spaceInvitation(), "space_name": "Second", "timezone": "Europe/Zurich"}
	second := ann.want(ann.do("POST", "/invitations/join", join), 200)["space_id"].(string)
	for _, space := range []string{first, second} {
		if !w.categoryNames(ann, space)["Alimentation"] {
			t.Fatal("no French categories")
		}
	}
	if _, err := w.db.Super.Exec(context.Background(), "DELETE FROM talent.category WHERE parent_id IS NOT NULL; DELETE FROM talent.category"); err != nil {
		t.Fatal(err)
	}
	ann.want(ann.do("POST", "/spaces/"+first+"/categories/defaults", map[string]string{}), 204)
	if !w.categoryNames(ann, first)["Alimentation"] {
		t.Fatal("not repaired in French")
	}
}

func TestSeedingFailureDoesNotFailSignUp(t *testing.T) {
	w := newWorld(t)
	super := func(sql string) {
		if _, err := w.db.Super.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	super("REVOKE INSERT ON talent.category FROM talent_app")
	ann, space := w.founder("Ann")
	if len(w.categoryNames(ann, space)) != 0 {
		t.Fatal("categories appeared")
	}
	super("GRANT INSERT ON talent.category TO talent_app")
	ann.want(ann.do("POST", "/spaces/"+space+"/categories/defaults", map[string]string{"language": "en"}), 204)
	if !w.categoryNames(ann, space)["Food"] {
		t.Fatal("not repaired")
	}
}
