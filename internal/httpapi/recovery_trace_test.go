package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// D2: a recovery by a link of the operator stays in the history of each family of the person.
func TestOperatorRecoveryStaysInTheHistory(t *testing.T) {
	w := newWorld(t)
	ann, home := w.founder("Ann")
	carl, club := w.founder("Carl")
	ann.want(ann.do("POST", "/invitations/join", map[string]string{"token": carl.invite(club)}), http.StatusOK)
	ben := w.client()
	ben.accept(map[string]string{"token": ann.invite(home), "name": "Ben"})
	lines := func() int { return w.count("SELECT count(*) FROM talent.change_log WHERE object = 'recovery'") }
	// Its own codes are no act of the operator.
	ann.want(ann.do("POST", "/auth/recovery", map[string]string{"code": ann.codes[0]}), 204)
	if lines() != 0 {
		t.Fatal("a recovery code wrote a line")
	}

	var id string
	if err := w.db.Super.QueryRow(context.Background(), "SELECT id::text FROM talent.app_user WHERE name = 'Ann'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	link, err := w.svc.InviteRecovery(context.Background(), uuidOf(t, id))
	if err != nil {
		t.Fatal(err)
	}
	fresh := w.client()
	fresh.accept(map[string]string{"token": tokenOf(link)})

	if lines() != 2 || w.count("SELECT count(DISTINCT space_id) FROM talent.change_log WHERE object = 'recovery' AND object_id = $1 AND author = $1", id) != 2 {
		t.Fatalf("%d lines, want one in each of the two families", lines())
	}
	for _, x := range []struct {
		who   *client
		space string
	}{{ben, home}, {carl, club}} {
		for _, m := range x.who.want(x.who.do("GET", "/spaces/"+x.space+"/members", nil), 200)["members"].([]any) {
			member := m.(map[string]any)
			if _, said := member["recovered_at"]; said != (member["id"] == id) {
				t.Errorf("member %v", member)
			}
		}
	}
	// Nothing to take back.
	if body := fresh.do("GET", "/spaces/"+home+"/undo", nil).Body.String(); strings.Contains(body, `"possible":true`) {
		t.Fatalf("undo = %s", body)
	}
}
