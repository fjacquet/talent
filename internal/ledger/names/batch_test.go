package names_test

import (
	"fmt"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
)

func TestSetKnownLabels(t *testing.T) {
	b := ledgertest.New(t)
	name := func(label string) names.KnownLabel {
		return names.KnownLabel{Kind: "name", Sense: "expense", Label: label}
	}
	for _, label := range []string{"Corner Shop", "Kiosk"} {
		l := name(label)
		l.Category = b.Food
		b.Must(b.Names.SetKnownLabel(ctx, b.Alice, l))
	}
	_, err := b.DB.Super.Exec(ctx, "INSERT INTO talent.label_once (space_id, sense, label, category_id) "+
		"SELECT space_id, 'expense', 'kiosk', id FROM talent.category WHERE id = $1", b.Fees)
	b.Must(err)
	list := func() (got []names.KnownLabel) {
		got, _, err := b.Names.KnownLabels(ctx, b.Alice, "", true)
		b.Must(err)
		return got
	}

	two := []names.KnownLabel{name("corner shop"), name("Kiosk"), name("kiosk")}
	n, err := b.Names.SetKnownLabels(ctx, b.Bruno, two, &b.Fees)
	b.Must(err)
	if got := list(); n != 2 || len(got) != 2 || got[0].Category != b.Fees || got[1].Category != b.Fees {
		t.Fatalf("changed %d: %+v", n, got)
	}
	var once int
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.label_once").Scan(&once))
	if once != 0 {
		t.Error("the pair said for once is still there")
	}

	absent := []names.KnownLabel{name("Kiosk"), name("Nowhere")}
	_, err = b.Names.SetKnownLabels(ctx, b.Alice, absent, &b.Food)
	ledgertest.Code(t, err, "not_found")
	_, err = b.Names.SetKnownLabels(ctx, b.Alice, absent, nil)
	ledgertest.Code(t, err, "not_found")
	_, err = b.Names.SetKnownLabels(ctx, b.Alice, two, new(uuid.NewV7()))
	ledgertest.Code(t, err, "not_found")
	many := make([]names.KnownLabel, 1001)
	for i := range many {
		many[i] = name(fmt.Sprint("shop ", i))
	}
	_, err = b.Names.SetKnownLabels(ctx, b.Alice, many, nil)
	ledgertest.Code(t, err, "invalid_request")
	if got := list(); len(got) != 2 || got[1].Category != b.Fees {
		t.Fatalf("a refusal changed something: %+v", got)
	}

	if n, err = b.Names.SetKnownLabels(ctx, b.Alice, two, nil); err != nil || n != 2 || len(list()) != 0 {
		t.Fatalf("forgot %d, %v", n, err)
	}
}
