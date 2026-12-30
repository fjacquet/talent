package ledgertest

import (
	"encoding/json"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/store"
)

func (b Book) Next(who store.Who) entries.UndoPreview {
	b.T.Helper()
	p, err := b.NextUndo(ctx, who)
	b.Must(err)
	return p
}

func (b Book) MustUndo(who store.Who) ledger.UndoResult {
	b.T.Helper()
	p := b.Next(who)
	if !p.Possible {
		b.T.Fatalf("undo not possible: %+v", p)
	}
	r, err := b.Undo(ctx, who, p.ActionRef)
	b.Must(err)
	return r
}

// Facts is an operation without its version, which only goes up.
func Facts(t *testing.T, op entries.Operation) string {
	t.Helper()
	op.Version, op.Transfer = 0, nil
	out, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func (b Book) Remove(who store.Who, id uuid.UUID, version int) {
	b.T.Helper()
	_, err := b.Entries.DeleteOperation(ctx, who, id, version)
	b.Must(err)
}
