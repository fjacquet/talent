package reconcile

import (
	"slices"
	"strconv"
	"testing"
	"uuid"
)

// coin is a trade of crypto of the account 9 that nothing paid, with its fee on top as the file was read.
func coin(t *testing.T, day int, amount, fee string) *unpaid {
	t.Helper()
	f := side(t, 9, day, amount, "CHF", false)
	return &unpaid{found: *f, kind: "buy", fee: side(t, 9, day, fee, "CHF", false).Moved, mine: true}
}

func TestProposeTrades(t *testing.T) {
	bank := func(day int, amount string) *found { return side(t, 1, day, amount, "CHF", true) }
	for name, x := range map[string]struct {
		trades []*unpaid
		banks  []*found
		want   []string // trade-bank, "!" when the fee was within, "?" to confirm
	}{
		"as it was read":         {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{bank(10, "-101")}, []string{"0-0"}},
		"fee within":             {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{bank(10, "-100")}, []string{"0-0!"}},
		"another day":            {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{bank(11, "-101")}, nil},
		"another amount":         {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{bank(10, "-90")}, nil},
		"the other way":          {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{bank(10, "101")}, nil},
		"two of the same":        {[]*unpaid{coin(t, 10, "-101", "1"), coin(t, 10, "-101", "1")}, []*found{bank(10, "-101"), bank(10, "-101")}, []string{"0-0", "1-1"}},
		"one line for two":       {[]*unpaid{coin(t, 10, "-101", "1"), coin(t, 10, "-101", "1")}, []*found{bank(10, "-101")}, []string{"0-0"}},
		"two readings":           {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{bank(10, "-101"), bank(10, "-100")}, []string{"0-0,1!?"}},
		"two trades":             {[]*unpaid{coin(t, 10, "-101", "1"), coin(t, 10, "-100", "2")}, []*found{bank(10, "-100")}, []string{"0-0!?", "1-0?"}},
		"more lines than trades": {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{bank(10, "-101"), bank(10, "-101")}, []string{"0-0,1?"}},
		// The line may as well have gone to a pocket: another account waits for it.
		"an arrival waits": {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{bank(10, "-101"), side(t, 2, 11, "101", "CHF", true)}, []string{"0-0?"}},
		// And here it did: their second says so.
		"an arrival of its second": {[]*unpaid{coin(t, 10, "-101", "1")}, []*found{
			side(t, 1, 10, "-101", "CHF", true, "2026-01-05T10:00:00"), side(t, 2, 10, "101", "CHF", true, "2026-01-05T10:00:00")}, nil},
	} {
		var got []string
		proposals, _ := proposeTrades(x.trades, x.banks, nil)
		for _, p := range proposals {
			s := strconv.Itoa(slices.IndexFunc(x.trades, func(u *unpaid) bool { return u.ID == p.Left.ID })) + "-"
			for i, r := range p.Right {
				if i > 0 {
					s += ","
				}
				s += strconv.Itoa(slices.IndexFunc(x.banks, func(f *found) bool { return f.ID == r.ID }))
				if r.Fee != nil {
					s += "!"
				}
			}
			if !p.Sure {
				s += "?"
			}
			got = append(got, s)
		}
		if slices.Sort(got); !slices.Equal(got, x.want) {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
}

func TestProposeTradesOfAnother(t *testing.T) {
	c, line := coin(t, 10, "-101", "1"), side(t, 1, 10, "-100", "CHF", true)
	c.mine = false
	if p, _ := proposeTrades([]*unpaid{c}, []*found{line}, nil); len(p) != 1 || p[0].Sure || !p[0].Right[0].NotMine {
		t.Fatalf("its import is another's: %+v", p)
	}
	refused := map[[2]uuid.UUID]bool{pairOf(line.ID, c.ID): true}
	if p, _ := proposeTrades([]*unpaid{c}, []*found{line}, refused); len(p) != 0 {
		t.Fatalf("refused: %+v", p)
	}
}

func TestWithoutPaid(t *testing.T) {
	a, b := coin(t, 10, "-101", "1"), coin(t, 10, "-101", "1")
	money := side(t, 9, 10, "101", "CHF", true)
	if got := withoutPaid([]*unpaid{a, b}, []*found{money}); len(got) != 1 {
		t.Fatalf("%d left unpaid", len(got))
	}
}
