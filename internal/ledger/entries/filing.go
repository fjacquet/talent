package entries

import (
	"cmp"
	"context"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Filing by the known names, and what it would do, asked first.

// oneLine reports that one category says what the whole of o is.
func oneLine(o *Operation) bool { return len(o.Splits) == 1 && o.Splits[0].Kind == "category" }

// filing is the category that the known names give o, for the preview and the action alike: nil leaves o as
// it is. One that has a category keeps it unless refile, and also when it is a refund, or when its payee and
// that category were said to be for once.
type filing func(o *Operation, refile bool) (*names.Category, error)

// filingByNames reads what decides for the operations of ids. A known name of the payee wins over one of the
// bank's text; the rest is asked the bank's text of an operation, then its payee.
func filingByNames(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (filing, error) {
	known, err := names.LoadKnownTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	once, err := names.OnceTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "SELECT a.operation_id, l.text FROM allocation a JOIN bank_line l ON (l.space_id, l.id) = (a.space_id, a.line_id)"+
		" WHERE a.space_id = "+base.CurSpace+" AND a.operation_id = ANY($1) ORDER BY l.id", ids)
	if err != nil {
		return nil, err
	}
	texts := map[uuid.UUID][]string{}
	var id uuid.UUID
	var text string
	if _, err := pgx.ForEachRow(rows, []any{&id, &text}, func() error { texts[id] = append(texts[id], text); return nil }); err != nil {
		return nil, err
	}
	read := map[uuid.UUID]*names.Category{}
	category := func(id uuid.UUID) (*names.Category, error) {
		if read[id] == nil {
			c, err := names.CategoryTx(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			read[id] = &c
		}
		return read[id], nil
	}
	return func(o *Operation, refile bool) (*names.Category, error) {
		if !oneLine(o) || o.Splits[0].Category != nil && !refile {
			return nil, nil
		}
		sense := "expense"
		if o.Amount.Amount.Sign() > 0 {
			sense = "income"
		}
		to := known.Exact(sense, append([]string{o.Payee}, texts[o.ID]...)...)
		if to == nil {
			to = known.Guess(sense, append(texts[o.ID], o.Payee)...)
		}
		if to == nil {
			return nil, nil
		}
		if present := o.Splits[0].Category; present != nil {
			if *present == *to || o.Splits[0].Refund || once.Has(sense, o.Payee, *present) {
				return nil, nil
			}
			// Money that goes the other way than its category is a refund, marked or not.
			was, err := category(*present)
			if err != nil || was.Sense != sense && was.Sense != "both" {
				return nil, err
			}
		}
		return category(*to)
	}, nil
}

// Refiling counts the operations of one payee that the names would take from one category to another.
type Refiling struct {
	Name  string    `json:"name"`
	From  uuid.UUID `json:"from_category_id"`
	To    uuid.UUID `json:"to_category_id"`
	Count int       `json:"count"`
}

// Forecast says what filing by the known names would do. Of those without a category, Unfiled would get one
// and Unknown none; Changes are those filed otherwise, which only Refile takes along.
type Forecast struct {
	Unfiled int        `json:"unfiled"`
	Unknown int        `json:"unknown"`
	Changes []Refiling `json:"changes"`
}

// PreviewFilings says what FileOperations by the known names would do, with its rights and refusals, and
// writes nothing. Changes are said with and without Refile, for the person to choose.
func (s *Service) PreviewFilings(ctx context.Context, who store.Who, f Filings) (out Forecast, err error) {
	if !f.Known || f.Category.Present || f.Project.Present {
		return out, base.Invalid("known_names")
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		list, err := s.toFileTx(ctx, tx, f.Operations)
		if err != nil {
			return err
		}
		byNames, err := filingByNames(ctx, tx, f.Operations)
		if err != nil {
			return err
		}
		out = Forecast{Changes: []Refiling{}}
		changes := map[Refiling]int{}
		for i := range list {
			o := &list[i]
			to, err := byNames(o, true)
			if err != nil {
				return err
			}
			switch {
			case !oneLine(o):
			case o.Splits[0].Category != nil:
				if to != nil {
					changes[Refiling{Name: o.Payee, From: *o.Splits[0].Category, To: to.ID}]++
				}
			case to != nil:
				out.Unfiled++
			default:
				out.Unknown++
			}
		}
		for c, n := range changes {
			c.Count = n
			out.Changes = append(out.Changes, c)
		}
		slices.SortFunc(out.Changes, func(a, b Refiling) int {
			return cmp.Or(b.Count-a.Count, cmp.Compare(a.Name, b.Name), a.From.Compare(b.From), a.To.Compare(b.To))
		})
		return nil
	})
	return out, err
}
