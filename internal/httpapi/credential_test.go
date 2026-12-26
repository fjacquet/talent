package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/descope/virtualwebauthn"
)

// addKey registers one more key on the signed-in client and returns the client's last one.
func (c *client) addKey() virtualwebauthn.Credential {
	c.w.t.Helper()
	c.w.pass(time.Second) // the list is in order of creation
	c.want(c.do("POST", "/me/credentials/finish", c.attest(c.do("POST", "/me/credentials/begin", nil))), 204)
	return c.key.Credentials[len(c.key.Credentials)-1]
}

func (c *client) keys() (list []map[string]any) {
	c.w.t.Helper()
	for _, k := range c.want(c.do("GET", "/me/credentials", nil), 200)["credentials"].([]any) {
		list = append(list, k.(map[string]any))
	}
	return list
}

func TestListAndDeleteKeys(t *testing.T) {
	w := newWorld(t)
	phone, _ := w.founder("Ann")
	one := phone.keys()
	if len(one) != 1 || one[0]["current"] != true || one[0]["device"] != "Safari · iPhone" || one[0]["created_at"] == nil || one[0]["last_used_at"] == nil {
		t.Fatalf("keys = %v", one)
	}
	first := one[0]["id"].(string)
	phone.problem(phone.do("DELETE", "/me/credentials/"+first, nil), 409, "last_credential")

	// A thief with the session and a recent verification adds a key and signs in with it.
	thief := w.client()
	thief.cookies = map[string]*http.Cookie{sessionCookie: phone.cookies[sessionCookie]}
	thief.addKey()
	thief.want(thief.login(), 204)

	w.pass(time.Minute)
	list := phone.keys()
	if len(list) != 2 || list[0]["id"] != first || list[1]["current"] != false {
		t.Fatalf("keys = %v", list)
	}
	added := list[1]["id"].(string)

	other, _ := w.founder("Cleo")
	other.problem(other.do("DELETE", "/me/credentials/"+added, nil), 404, "not_found")
	phone.problem(phone.do("DELETE", "/me/credentials/not%20base64", nil), 404, "not_found")

	phone.want(phone.do("DELETE", "/me/credentials/"+added, nil), 204)
	thief.problem(thief.do("GET", "/me", nil), 401, "unauthenticated")
	clear(thief.cookies)
	thief.problem(thief.login(), 401, "login_failed")
	phone.want(phone.do("GET", "/me", nil), 200)
	if len(phone.keys()) != 1 {
		t.Fatal("the key is still there")
	}
}

// Deleting the key of one's own session keeps that session, and ends the others opened with it.
func TestDeleteTheCurrentKey(t *testing.T) {
	w := newWorld(t)
	phone, _ := w.founder("Ann")
	laptop := w.client()
	laptop.key = phone.key
	laptop.want(laptop.login(), 204)
	phone.addKey()
	first := phone.keys()[0]["id"].(string)
	phone.want(phone.do("DELETE", "/me/credentials/"+first, nil), 204)
	laptop.problem(laptop.do("GET", "/me", nil), 401, "unauthenticated")
	phone.want(phone.do("GET", "/me", nil), 200)
}

// A session opened with a recovery code belongs, once it adds a key, to that key.
func TestKeyAddedByARecoveryCodeSession(t *testing.T) {
	w := newWorld(t)
	ann, _ := w.founder("Ann")
	thief := w.client()
	thief.want(thief.do("POST", "/auth/recovery", map[string]string{"code": ann.codes[0]}), 204)
	thief.addKey()
	ann.want(ann.do("DELETE", "/me/credentials/"+ann.keys()[1]["id"].(string), nil), 204)
	thief.problem(thief.do("GET", "/me", nil), 401, "unauthenticated")
}

func TestKeyRoutesNeedRecentVerification(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	id := c.keys()[0]["id"].(string)
	w.pass(11 * time.Minute)
	c.problem(c.do("DELETE", "/me/credentials/"+id, nil), 403, "reauth_required")
}

// Someone back in control of their account voids the recovery link left unused.
func TestNewKeyVoidsRecoveryLink(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	var id string
	if err := w.db.Super.QueryRow(context.Background(), "SELECT id::text FROM talent.app_user").Scan(&id); err != nil {
		t.Fatal(err)
	}
	url, err := w.svc.InviteRecovery(context.Background(), uuidOf(t, id))
	if err != nil {
		t.Fatal(err)
	}
	c.addKey()
	holder := w.client()
	holder.problem(holder.do("POST", "/invitations/accept/begin", map[string]string{"token": tokenOf(url)}), 410, "invitation_unusable")
}

func TestCredentialIDAlreadyRegistered(t *testing.T) {
	w := newWorld(t)
	ann, _ := w.founder("Ann")
	c := w.client()
	options := c.do("POST", "/invitations/accept/begin", acceptBody(w.spaceInvitation(), "Eve"))
	o, err := virtualwebauthn.ParseAttestationOptions(options.Body.String())
	if err != nil {
		t.Fatal(err)
	}
	stolen := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	stolen.ID = ann.key.Credentials[0].ID
	body := `{"credential":` + virtualwebauthn.CreateAttestationResponse(rp, c.key, stolen, *o) + `}`
	c.problem(c.finish(body), 401, "ceremony_failed")
	if n := w.count("SELECT count(*) FROM talent.app_user"); n != 1 {
		t.Fatalf("%d users", n)
	}
	ann.want(ann.login(), 204)
}

func TestRegistrationAnswerIsNotALogin(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	registration := c.attest(c.do("POST", "/me/credentials/begin", nil))
	c.want(c.do("POST", "/auth/login/begin", nil), 200)
	c.problem(c.do("POST", "/auth/login/finish", registration), 401, "login_failed")
}

func TestCeremonyOfAnotherSession(t *testing.T) {
	w := newWorld(t)
	phone, _ := w.founder("Ann")
	laptop := w.client()
	laptop.key = phone.key
	laptop.want(laptop.login(), 204)

	body := phone.assert(phone.do("POST", "/auth/reauth/begin", nil))
	laptop.cookies[ceremonyCookie] = phone.cookies[ceremonyCookie]
	laptop.problem(laptop.do("POST", "/auth/reauth/finish", body), 401, "login_failed")

	body = phone.attest(phone.do("POST", "/me/credentials/begin", nil))
	laptop.cookies[ceremonyCookie] = phone.cookies[ceremonyCookie]
	laptop.problem(laptop.do("POST", "/me/credentials/finish", body), 401, "ceremony_failed")
	if n := w.count("SELECT count(*) FROM talent.credential"); n != 1 {
		t.Fatalf("%d keys", n)
	}
}

func TestCloneWarningIsLogged(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	c.key.Credentials[0].Counter = 5
	c.want(c.login(), 204)
	if strings.Contains(w.log.String(), "clone") {
		t.Fatal("warned about a counter that goes up")
	}
	c.key.Credentials[0].Counter = 2
	c.want(c.login(), 204)
	log := w.log.String()
	if !strings.Contains(log, "clone") || strings.Contains(log, "Ann") {
		t.Fatalf("log = %s", log)
	}
}

func TestTimeZoneAlias(t *testing.T) {
	w := newWorld(t)
	body := acceptBody(w.spaceInvitation(), "Ann")
	body["timezone"] = "Asia/Calcutta"
	w.client().accept(body)
}
