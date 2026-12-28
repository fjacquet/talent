package ledger_test

import (
	"slices"
	"testing"
	"uuid"
)

func TestOperationsByIDKeepTheirOrder(t *testing.T) {
	b := newBook(t)
	x, y, z := b.spend(b.Joint, "-1.00"), b.spend(b.Joint, "-2.00"), b.spend(b.Private, "-3.00")
	b.create(b.Alice, x)
	b.create(b.Alice, y)
	b.create(b.Alice, z)
	// Twice, unknown and out of Bruno's sight.
	list, err := b.Operations(ctx, b.Bruno, []uuid.UUID{y.ID, z.ID, uuid.NewV7(), x.ID, y.ID})
	b.must(err)
	var got []uuid.UUID
	for _, o := range list {
		got = append(got, o.ID)
	}
	if !slices.Equal(got, []uuid.UUID{y.ID, x.ID}) {
		t.Fatalf("got = %v", got)
	}
}
