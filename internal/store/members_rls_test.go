package store_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The role policy, asked as talent_app: no administrator takes the role from another.
func TestAdministratorDemotesNobodyElse(t *testing.T) {
	l := newLedger(t)
	must(t, l.run(l.Alice, "UPDATE membership SET role = 'admin' WHERE space_id = "+curSpace+" AND user_id = $1", l.Bruno.User))
	code(t, l.run(l.Alice, "UPDATE membership SET role = 'member' WHERE space_id = "+curSpace+" AND user_id = $1", l.Bruno.User), "42501")
	must(t, l.run(l.Bruno, "UPDATE membership SET role = 'member' WHERE space_id = "+curSpace+" AND user_id = "+curUser))
}

const giveRead = "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES (" + curSpace + ", $1, $2, 2)"

// What the foreign key of account_access refused: a right for someone who is not a member.
func TestNoRightForAStranger(t *testing.T) {
	l := newLedger(t)
	code(t, l.run(l.Alice, giveRead, l.Private, l.David.User), "23503")

	// Nor for someone being removed: the insertion waits for the removal, then refuses.
	given := make(chan error, 1)
	must(t, l.run(l.Alice, "DELETE FROM account_access WHERE space_id = "+curSpace+" AND user_id = $1", l.Bruno.User))
	must(t, l.write(l.Alice, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "DELETE FROM membership WHERE space_id = "+curSpace+" AND user_id = $1", l.Bruno.User); err != nil {
			return err
		}
		go func() { given <- l.run(l.Alice, giveRead, l.Private, l.Bruno.User) }()
		select {
		case err := <-given:
			t.Errorf("the right did not wait: %v", err)
			given <- err
		case <-time.After(time.Second):
		}
		return nil
	}))
	code(t, <-given, "23503")
}
