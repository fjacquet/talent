package names_test

import (
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/store"
)

func TestSetKnownLabels(t *testing.T) {
	b := ledgertest.New(t)
	set := func(who store.Who, list []names.KnownLabel, category *uuid.UUID) (int, error) {
		n, _, err := b.Learnt.SetNames(ctx, who, list, category, false)
		return n, err
	}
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
	n, err := set(b.Bruno, two, &b.Fees)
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
	_, err = set(b.Alice, absent, &b.Food)
	ledgertest.Code(t, err, "not_found")
	_, err = set(b.Alice, absent, nil)
	ledgertest.Code(t, err, "not_found")
	_, err = set(b.Alice, two, new(uuid.NewV7()))
	ledgertest.Code(t, err, "not_found")
	many := make([]names.KnownLabel, 1001)
	for i := range many {
		many[i] = name(fmt.Sprint("shop ", i))
	}
	_, err = set(b.Alice, many, nil)
	ledgertest.Code(t, err, "invalid_request")
	if got := list(); len(got) != 2 || got[1].Category != b.Fees {
		t.Fatalf("a refusal changed something: %+v", got)
	}

	if n, err = set(b.Alice, two, nil); err != nil || n != 2 || len(list()) != 0 {
		t.Fatalf("forgot %d, %v", n, err)
	}

	// Forgetting a name, alone or among many, forgets what was said "just this once" of it.
	pairs := func() (n int) {
		b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.label_once").Scan(&n))
		return n
	}
	for _, forget := range []func(names.KnownLabel) error{
		func(l names.KnownLabel) error { return b.Names.DeleteKnownLabel(ctx, b.Alice, l) },
		func(l names.KnownLabel) error {
			_, err := set(b.Alice, []names.KnownLabel{l}, nil)
			return err
		},
	} {
		l := name("Kiosk")
		l.Category = b.Food
		b.Must(b.Names.SetKnownLabel(ctx, b.Alice, l))
		_, err := b.DB.Super.Exec(ctx, "INSERT INTO talent.label_once (space_id, sense, label, category_id) "+
			"SELECT space_id, s, 'kiosk', id FROM talent.category, unnest(ARRAY['expense', 'income']) s WHERE id = $1", b.Fees)
		b.Must(err)
		b.Must(forget(name("KIOSK")))
		if n := pairs(); n != 1 {
			t.Fatalf("%d pairs left, want that of the other sense", n)
		}
		_, err = b.DB.Super.Exec(ctx, "DELETE FROM talent.label_once")
		b.Must(err)
	}
}

// A file may hold a name longer than what is searched for: it is changed and forgotten as another.
func TestLongKnownName(t *testing.T) {
	b := ledgertest.New(t)
	l := names.KnownLabel{Kind: "name", Sense: "expense", Label: strings.Repeat("long ", 30), Category: b.Food}
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, l))
	_, _, err := b.Learnt.SetNames(ctx, b.Alice, []names.KnownLabel{l}, &b.Fees, false)
	b.Must(err)
	b.Must(b.Names.DeleteKnownLabel(ctx, b.Alice, l))
}

// A name given a category by hand forgets that the two were said to be for once.
func TestSetKnownLabelForgetsOnce(t *testing.T) {
	b := ledgertest.New(t)
	_, err := b.DB.Super.Exec(ctx, "INSERT INTO talent.label_once (space_id, sense, label, category_id) "+
		"SELECT space_id, 'expense', 'kiosk', id FROM talent.category WHERE id = $1", b.Fees)
	b.Must(err)
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "Kiosk", Category: b.Fees}))
	var n int
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.label_once").Scan(&n))
	if n != 0 {
		t.Fatal("the pair is still there")
	}
}

// A last category that was for once is not offered at the next entry, on the device either.
func TestSuggestionLeavesOnce(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-1.00")
	in.Payee = "Kiosk"
	b.Create(b.Alice, in)
	suggested := func() *uuid.UUID {
		list, err := b.Names.SuggestPayees(ctx, b.Alice, "Kio")
		b.Must(err)
		if len(list) != 1 {
			t.Fatalf("%+v", list)
		}
		return list[0].Category
	}
	if got := suggested(); got == nil || *got != b.Food {
		t.Fatalf("suggested %v", got)
	}
	_, err := b.DB.Super.Exec(ctx, "INSERT INTO talent.label_once (space_id, sense, label, category_id) "+
		"SELECT space_id, 'expense', 'kiosk', id FROM talent.category WHERE id = $1", b.Food)
	b.Must(err)
	if got := suggested(); got != nil {
		t.Fatalf("suggested %v for once", got)
	}
}
