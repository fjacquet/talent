package entries_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

var ctx = context.Background()

func TestOperationsByIDKeepTheirOrder(t *testing.T) {
	b := ledgertest.New(t)
	x, y, z := b.Spend(b.Joint, "-1.00"), b.Spend(b.Joint, "-2.00"), b.Spend(b.Private, "-3.00")
	b.Create(b.Alice, x)
	b.Create(b.Alice, y)
	b.Create(b.Alice, z)
	// Twice, unknown and out of Bruno's sight.
	list, err := b.Entries.Operations(ctx, b.Bruno, []uuid.UUID{y.ID, z.ID, uuid.NewV7(), x.ID, y.ID})
	b.Must(err)
	var got []uuid.UUID
	for _, o := range list {
		got = append(got, o.ID)
	}
	if !slices.Equal(got, []uuid.UUID{y.ID, x.ID}) {
		t.Fatalf("got = %v", got)
	}
}
