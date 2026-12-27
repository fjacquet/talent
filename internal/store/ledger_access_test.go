package store_test

import (
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// The history of the rights of an account is for its holders: droits.md keeps the levels from the others.
func TestAccessHistoryIsForHolders(t *testing.T) {
	l := newLedger(t)
	// The number is taken by a statement of its own: the policy does not see one taken by the INSERT itself.
	must(t, l.write(l.Alice, func(tx pgx.Tx) error {
		var seq int64
		if err := tx.QueryRow(t.Context(), "SELECT next_seq()").Scan(&seq); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO change_log (space_id, seq, object, object_id, account_id, action, author)
			VALUES (`+curSpace+`, $1, 'access', uuidv7(), $2, 'update', `+curUser+`)`, seq, l.Joint)
		return err
	}))
	count := "SELECT count(*) FROM change_log WHERE object <> 'membership'"
	if a, b, c := get[int](l, l.Alice, count), get[int](l, l.Bruno, count), get[int](l, l.Chloe, count); a != 1 || b != 0 || c != 0 {
		t.Fatalf("lines seen: Alice %d, Bruno %d, Chloe %d", a, b, c)
	}
}

// A category goes through delete_category only: a plain DELETE would fail when a hidden line uses it,
// and so would tell.
func TestDeleteCategoryFunction(t *testing.T) {
	l := newLedger(t)
	hidden := simple(l.Private, "-1.00")
	hidden.Lines[0].Category = l.Food
	must(t, l.add(l.Alice, hidden))
	code(t, l.run(l.Bruno, "DELETE FROM category WHERE id = $1", l.Food), "42501")

	outsider := l.David
	outsider.Space = l.Alice.Space
	refused(t, l.run(outsider, "SELECT delete_category($1, NULL)", l.Food), "not_found")
	refused(t, l.run(l.Bruno, "SELECT delete_category($1, NULL)", uuid.NewV7()), "not_found")
	refused(t, l.run(l.Bruno, "SELECT delete_category($1, $1)", l.Food), "category_replacement")
	must(t, l.run(l.Bruno, "SELECT delete_category($1, $2)", l.Food, l.Fees))
	if got := get[uuid.UUID](l, l.Alice, "SELECT category_id FROM split WHERE operation_id = $1", hidden.ID); got != l.Fees {
		t.Fatalf("category = %s", got)
	}
}
