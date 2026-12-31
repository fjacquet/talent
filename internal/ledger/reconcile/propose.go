package reconcile

import (
	"cmp"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// found is an operation that may be a side of a transfer.
type found struct {
	entries.Side
	version  int
	date     terms.Date
	amount   money.Money
	payee    string
	category *uuid.UUID
	// transfer is that of a side that awaits the other, own that its bank calls a plain line a move of one's
	// own, locked that a validated statement holds it, closed that its account is.
	transfer            *uuid.UUID
	own, locked, closed bool
}

func (f *found) shown() Shown {
	return Shown{ID: f.ID, Version: f.version, Account: f.Account, Date: f.date, Amount: f.amount, Payee: f.payee, Category: f.category,
		Awaiting: f.transfer != nil}
}

// pairOf names two operations, whichever comes first.
func pairOf(a, b uuid.UUID) [2]uuid.UUID {
	if a.Compare(b) > 0 {
		a, b = b, a
	}
	return [2]uuid.UUID{a, b}
}

// lockedAccount is the account whose statement keeps the two sides from being tied. A side that awaits the
// other and is held by a statement stays as it is: the other takes its transfer.
func lockedAccount(a, b *found, fit entries.Fit) *uuid.UUID {
	for _, f := range []*found{a, b} {
		other := b
		if f == b {
			other = a
		}
		if f.locked && (!f.Awaiting || f.transfer == nil || other.locked || fit == entries.FitFee) {
			return &f.Account
		}
	}
	return nil
}

type edge struct {
	out, in *found
	fit     entries.Fit
}

// edges are the pairs that go together, without those that a surer one of either side excludes.
func edges(list []*found, refused map[[2]uuid.UUID]bool) []edge {
	arrivals := map[int][]*found{}
	for _, f := range list {
		if f.Moved.Amount.Sign() > 0 {
			arrivals[f.Day] = append(arrivals[f.Day], f)
		}
	}
	var all []edge
	best := map[uuid.UUID]entries.Fit{}
	for _, out := range list {
		if out.Moved.Amount.Sign() >= 0 {
			continue
		}
		for day := out.Day - entries.NearDays; day <= out.Day+entries.NearDays; day++ {
			for _, in := range arrivals[day] {
				fit := entries.FitOf(out.Side, in.Side)
				if fit == entries.NoFit || refused[pairOf(out.ID, in.ID)] {
					continue
				}
				all = append(all, edge{out, in, fit})
				best[out.ID], best[in.ID] = max(best[out.ID], fit), max(best[in.ID], fit)
			}
		}
	}
	return slices.DeleteFunc(all, func(e edge) bool { return e.fit < best[e.out.ID] || e.fit < best[e.in.ID] })
}

// propose gives what may be tied, latest first.
func propose(list []*found, refused map[[2]uuid.UUID]bool) []Proposal {
	pairs := edges(list, refused)
	of := map[uuid.UUID]int{}
	for _, e := range pairs {
		of[e.out.ID]++
		of[e.in.ID]++
	}
	out, at := []Proposal{}, map[uuid.UUID]int{}
	for _, e := range pairs {
		if i, ok := at[e.out.ID]; ok {
			out[i].Right = append(out[i].Right, e.in.shown())
			continue
		}
		at[e.out.ID] = len(out)
		p := Proposal{Kind: "link", Left: e.out.shown(), Right: []Shown{e.in.shown()}}
		if of[e.out.ID] == 1 {
			p.Locked = lockedAccount(e.out, e.in, e.fit)
			if e.fit == entries.FitFee {
				p.Kind, p.Fee = "fee", entries.Lost(e.out.Side, e.in.Side)
			}
			p.Sure = of[e.in.ID] == 1 && e.fit >= entries.FitAmount && e.out.Awaiting && e.in.Awaiting && p.Locked == nil
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b Proposal) int { return cmp.Compare(b.Left.Date, a.Left.Date) })
	return out
}
