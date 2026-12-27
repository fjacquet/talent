package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// expect sends the request of person and checks its status.
func (s *stage) expect(person, want int, method, path, body string) string {
	s.t.Helper()
	res := s.clients[person].do(method, s.fill(path, person), s.fill(body, person))
	if res.Code != want {
		s.t.Fatalf("%s: %s %s = %d %s, want %d", personNames[person], method, path, res.Code, res.Body, want)
	}
	return res.Body.String()
}

func TestRemovingAMember(t *testing.T) {
	s := newStage(t, false)
	s.t = t
	s.values["bruno"] = s.userOf(t, "Bruno")
	account := `{"name":"Own-of-Bruno","type":"cash","currency":"CHF","opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2026-01-01"}`
	first := field(t, s.expect(editor, 201, "POST", "/spaces/{space}/accounts", account), "id")

	one := s.expect(holder, 409, "DELETE", "/spaces/{space}/members/{bruno}", "")
	second := field(t, s.expect(editor, 201, "POST", "/spaces/{space}/accounts", account), "id")
	two := s.expect(holder, 409, "DELETE", "/spaces/{space}/members/{bruno}", "")
	// Neither which account nor how many.
	if one != two || !strings.Contains(one, `"member_holds_accounts"`) || strings.Contains(one, first) || strings.Contains(one, "Own-of") {
		t.Errorf("refusals = %s and %s", one, two)
	}
	if got := s.expect(editor, 409, "DELETE", "/spaces/{space}/members/{bruno}", ""); got != one {
		t.Errorf("leaving = %s", got)
	}

	// A closed account keeps its holder; an open one must find another, or go.
	s.expect(editor, 204, "POST", "/spaces/{space}/accounts/"+first+"/close", "")
	s.expect(editor, 204, "DELETE", "/spaces/{space}/accounts/"+second, "")
	s.expect(holder, 204, "DELETE", "/spaces/{space}/members/{bruno}", "")

	// At once, and the session stays good.
	s.expect(editor, 404, "GET", "/spaces/{space}/operations/{jointOp}", "")
	s.expect(editor, 200, "GET", "/me", "")
	if got := s.expect(holder, 200, "GET", "/spaces/{space}/accounts/{joint}/access", ""); strings.Contains(got, s.values["bruno"]) {
		t.Errorf("access still holds the removed member: %s", got)
	}
	// The closed account is shown to nobody, the administrator included.
	if got := s.expect(holder, 200, "GET", "/spaces/{space}/accounts", ""); strings.Contains(got, first) {
		t.Errorf("the closed account of the removed member shows: %s", got)
	}
	if n := s.count("SELECT count(*) FROM talent.change_log WHERE object = 'membership' AND action = 'delete'"); n != 2 { // Gina too
		t.Errorf("removals in the history = %d", n)
	}

	// Coming back gives the closed account back, and no right that another had given.
	s.expect(editor, 200, "POST", "/invitations/join", `{"token":"`+s.invited(t)+`"}`)
	var got struct{ Accounts []struct{ ID string } }
	if err := json.Unmarshal([]byte(s.expect(editor, 200, "GET", "/spaces/{space}/accounts", "")), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Accounts) != 1 || got.Accounts[0].ID != first {
		t.Errorf("accounts after coming back = %+v, want the closed one only", got.Accounts)
	}
}

func TestAdministrators(t *testing.T) {
	s := newStage(t, false)
	s.t = t
	s.values["alice"], s.values["bruno"], s.values["frank"] = s.userOf(t, "Alice"), s.userOf(t, "Bruno"), s.userOf(t, "Frank")
	// Another administrator is removed or steps down; nobody takes the role from them.
	s.expect(holder, 403, "PATCH", "/spaces/{space}/members/{frank}", `{"role":"member"}`)
	s.expect(admin, 204, "PATCH", "/spaces/{space}/members/{frank}", `{"role":"member"}`)
	last := s.expect(holder, 409, "PATCH", "/spaces/{space}/members/{alice}", `{"role":"member"}`)
	if !strings.Contains(last, `"last_admin"`) {
		t.Errorf("last administrator stepping down = %s", last)
	}
	s.expect(holder, 400, "PATCH", "/spaces/{space}/members/{bruno}", `{"role":"owner"}`)
	s.expect(holder, 204, "PATCH", "/spaces/{space}/members/{bruno}", `{"role":"admin"}`)
	s.expect(holder, 204, "PATCH", "/spaces/{space}/members/{alice}", `{"role":"member"}`)
	s.expect(holder, 403, "POST", "/spaces/{space}/invitations", "")
	// The role gives no account.
	s.expect(editor, 404, "GET", "/spaces/{space}/operations/{privateOp}", "")
}

func TestPendingInvitations(t *testing.T) {
	s := newStage(t, false)
	s.t = t
	token := s.invited(t)
	list := s.expect(holder, 200, "GET", "/spaces/{space}/invitations", "")
	if strings.Contains(list, token) || strings.Contains(list, "invitation#") {
		t.Errorf("the list gives a link back: %s", list)
	}
	var got struct {
		Invitations []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(list), &got); err != nil || len(got.Invitations) != 2 {
		t.Fatalf("list = %s, %v", list, err)
	}
	for _, i := range got.Invitations {
		s.expect(holder, 204, "DELETE", "/spaces/{space}/invitations/"+i.ID, "")
	}
	s.expect(ownSpace, http.StatusGone, "POST", "/invitations/join", `{"token":"`+token+`"}`)
}

// invited is the token of a new invitation of Alice into her space.
func (s *stage) invited(t *testing.T) string {
	t.Helper()
	return tokenOf(field(t, s.expect(holder, 201, "POST", "/spaces/{space}/invitations", ""), "url"))
}

func (s *stage) userOf(t *testing.T, name string) (id string) {
	t.Helper()
	if err := s.db.Super.QueryRow(t.Context(), "SELECT id::text FROM talent.app_user WHERE name = $1",
		"Hidden-person-"+name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// The right left behind on a closed account is no reader: it makes no payee common.
func TestRemovedHolderIsNoReader(t *testing.T) {
	s := newStage(t, false)
	s.t = t
	s.values["bruno"], s.values["chloe"] = s.userOf(t, "Bruno"), s.userOf(t, "Chloe")
	account := field(t, s.expect(editor, 201, "POST", "/spaces/{space}/accounts",
		`{"name":"Own","type":"cash","currency":"CHF","opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2026-01-01"}`), "id")
	s.expect(editor, 204, "PUT", "/spaces/{space}/accounts/"+account+"/access/{chloe}", `{"level":"edit"}`)
	s.expect(editor, 201, "POST", "/spaces/{space}/operations",
		`{"id":"{newOp}","account_id":"`+account+`","amount":{"amount":"0.00","currency":"CHF"},"operated_on":"2026-02-01"}`)
	s.expect(editor, 204, "POST", "/spaces/{space}/accounts/"+account+"/close", "")
	s.expect(holder, 204, "DELETE", "/spaces/{space}/members/{bruno}", "")
	s.expect(reader, 200, "PATCH", "/spaces/{space}/operations/{newOp}", `{"version":1,"payee":"Only-of-Chloe"}`)
	if n := s.count("SELECT count(*) FROM talent.payee WHERE name = 'Only-of-Chloe' AND NOT shared"); n != 1 {
		t.Errorf("the payee became common")
	}
}
