package reconcile

import (
	"slices"
	"strconv"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/money"
)

// side is one operation of account n; awaiting says that it is a transfer already.
func side(t *testing.T, account byte, day int, amount, currency string, awaiting bool, seconds ...string) *found {
	t.Helper()
	m, err := money.Parse(amount, currency)
	if err != nil {
		t.Fatal(err)
	}
	f := &found{Side: entries.Side{ID: uuid.NewV7(), Account: uuid.UUID{account}, Day: day, Moved: m, Awaiting: awaiting, Seconds: seconds}}
	if awaiting {
		id := uuid.NewV7()
		f.transfer = &id
	}
	if len(seconds) > 0 {
		f.Sources = []string{"revolut"}
	}
	return f
}

// told says each proposal by the places of its sides in list: "0-1", "0-1,2?" when it is to confirm.
func told(list []*found, proposals []Proposal) (out []string) {
	at := func(id uuid.UUID) string {
		return strconv.Itoa(slices.IndexFunc(list, func(f *found) bool { return f.ID == id }))
	}
	for _, p := range proposals {
		s := at(p.Left.ID) + "-"
		for i, r := range p.Right {
			if i > 0 {
				s += ","
			}
			s += at(r.ID)
		}
		if !p.Sure {
			s += "?"
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func TestPropose(t *testing.T) {
	const at, later = "2026-01-05T10:00:00", "2026-01-06T11:00:00"
	for name, x := range map[string]struct {
		list []*found
		want []string
	}{
		"both await":               {[]*found{side(t, 1, 10, "-500", "CHF", true), side(t, 2, 11, "500", "CHF", true)}, []string{"0-1"}},
		"one is an expense":        {[]*found{side(t, 1, 10, "-500", "CHF", false), side(t, 2, 11, "500", "CHF", true)}, []string{"0-1?"}},
		"an expense and an income": {[]*found{side(t, 1, 10, "-500", "CHF", false), side(t, 2, 11, "500", "CHF", false)}, []string{"0-1?"}},
		"two may arrive": {[]*found{side(t, 1, 10, "-80", "CHF", true), side(t, 2, 10, "80", "CHF", true), side(t, 3, 11, "80", "CHF", true)},
			[]string{"0-1,2?"}},
		"one arrives, two leave": {[]*found{side(t, 1, 10, "-80", "CHF", true), side(t, 3, 10, "-80", "CHF", true), side(t, 2, 10, "80", "CHF", true)},
			[]string{"0-2?", "1-2?"}},
		"the same each day, told by the second": {[]*found{side(t, 1, 10, "-1", "CHF", true, at), side(t, 1, 11, "-1", "CHF", true, later),
			side(t, 2, 10, "1", "CHF", true, at), side(t, 2, 11, "1", "CHF", true, later)}, []string{"0-2", "1-3"}},
		"the moment wins over the amount": {[]*found{side(t, 1, 10, "-1", "CHF", true, at), side(t, 2, 10, "1", "CHF", true, at),
			side(t, 3, 10, "1", "CHF", false)}, []string{"0-1"}},
		"a fee":          {[]*found{side(t, 1, 10, "-500", "CHF", true), side(t, 2, 10, "495", "CHF", true)}, []string{"0-1?"}},
		"nothing to say": {[]*found{side(t, 1, 10, "-500", "CHF", true), side(t, 2, 20, "500", "CHF", true)}, nil},
	} {
		if got := told(x.list, propose(x.list, nil)); !slices.Equal(got, x.want) {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
}

func TestProposeSaysTheFeeAndTheLock(t *testing.T) {
	list := []*found{side(t, 1, 10, "-500", "CHF", false), side(t, 2, 10, "495", "CHF", true)}
	list[0].locked = true
	got := propose(list, nil)
	if len(got) != 1 || got[0].Sure || got[0].Right[0].Fee == nil || got[0].Right[0].Fee.String() != "5.00" ||
		got[0].Right[0].Locked == nil || *got[0].Right[0].Locked != list[0].Account {
		t.Fatalf("proposals = %+v", got)
	}
	// Two sides that await may be tied though a statement holds one of them: only the other changes.
	list = []*found{side(t, 1, 10, "-500", "CHF", true), side(t, 2, 10, "500", "CHF", true)}
	list[0].locked = true
	if got := propose(list, nil); len(got) != 1 || !got[0].Sure || got[0].Right[0].Locked != nil {
		t.Fatalf("one locked: %+v", got)
	}
	list[1].locked = true
	if got := propose(list, nil); len(got) != 1 || got[0].Sure || got[0].Right[0].Locked == nil {
		t.Fatalf("both locked: %+v", got)
	}
}

func TestProposeForgetsWhatWasRefused(t *testing.T) {
	list := []*found{side(t, 1, 10, "-80", "CHF", true), side(t, 2, 10, "80", "CHF", true), side(t, 3, 11, "80", "CHF", true)}
	refused := map[[2]uuid.UUID]bool{pairOf(list[1].ID, list[0].ID): true}
	if got := told(list, propose(list, refused)); !slices.Equal(got, []string{"0-2"}) {
		t.Fatalf("%q", got)
	}
}

// Each arrival says what tying it would write.
func TestProposeSaysTheFeeOfEachArrival(t *testing.T) {
	list := []*found{side(t, 1, 10, "-500", "CHF", true), side(t, 2, 10, "495", "CHF", true), side(t, 3, 10, "497", "CHF", true)}
	got := propose(list, nil)
	if len(got) != 1 || len(got[0].Right) != 2 || got[0].Right[0].Fee.String() != "5.00" || got[0].Right[1].Fee.String() != "3.00" {
		t.Fatalf("proposals = %+v", got)
	}
}
