package httpapi

import (
	"context"
	"testing"
	"time"
)

// The time of the last backup is given with a family that one administers, and with no other. Nothing is
// said on a server that never made one.
func TestLastBackupIsForAdministrators(t *testing.T) {
	w := newWorld(t)
	ann, hers := w.founder("Ann")
	bob, his := w.founder("Bob")
	// Bob also joins Ann's family, as a member.
	bob.want(bob.do("POST", "/invitations/join", map[string]string{"token": ann.invite(hers)}), 200)

	given := func(c *client) map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, path := range []string{"/me", "/spaces"} {
			for _, s := range c.want(c.do("GET", path, nil), 200)["spaces"].([]any) {
				space := s.(map[string]any)
				if at, ok := space["last_backup_at"].(string); ok {
					out[space["id"].(string)] = at
				}
			}
		}
		return out
	}
	if a, b := given(ann), given(bob); len(a) != 0 || len(b) != 0 {
		t.Fatalf("before any backup: %v, %v", a, b)
	}
	if _, err := w.db.Super.Exec(context.Background(), "SELECT talent.record_backup()"); err != nil {
		t.Fatal(err)
	}
	a, b := given(ann), given(bob)
	if when, err := time.Parse(time.RFC3339, a[hers]); err != nil || time.Since(when) > time.Minute || len(a) != 1 {
		t.Fatalf("administrator = %v", a)
	}
	// Administrator of one family and member of the other: with the first alone.
	if b[his] == "" || len(b) != 1 {
		t.Fatalf("Bob = %v, administrator of %s and member of %s", b, his, hers)
	}
}
