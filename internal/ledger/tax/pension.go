package tax

import (
	"context"
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The most that can be deducted for the 3a in a year by who is in a pension fund, in francs: one line
// per year, as the federal social insurance office publishes it.
//
//go:embed pension.csv
var pensionCSV string

func ceiling(year int) *money.Money {
	for line := range strings.Lines(pensionCSV) {
		y, amount, _ := strings.Cut(strings.TrimSpace(line), ",")
		if y == strconv.Itoa(year) {
			if m, err := money.Parse(amount, "CHF"); err == nil {
				return &m
			}
		}
	}
	return nil
}

// Contribution is what was paid into the 3a accounts of a person in a year: the transfers that came
// in, less those that went back out to an account that is no 3a. An account whose one holder the
// caller cannot tell stands alone, with no User and no Ceiling.
type Contribution struct {
	User     uuid.UUID    `json:"user_id,omitzero"`
	Paid     money.Money  `json:"paid"`
	Ceiling  *money.Money `json:"ceiling,omitempty"`
	Accounts []uuid.UUID  `json:"accounts"`
}

// PensionYear is the answer for one year.
type PensionYear struct {
	Year          int            `json:"year"`
	Contributions []Contribution `json:"contributions"`
}

// Pension reads the contributions of a year to the 3a accounts that the caller reads; 0 is the current one.
func (s *Service) Pension(ctx context.Context, who store.Who, year int) (out PensionYear, err error) {
	if year != 0 && (year < 1900 || year > 2200) {
		return out, base.Invalid("year")
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) (err error) {
		today, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		if out.Year = year; year == 0 {
			out.Year = today.Year()
		}
		out.Contributions, err = s.contributions(ctx, tx, out.Year)
		return err
	})
	return out, err
}

// contributions covers the 3a accounts that the caller reads.
func (s *Service) contributions(ctx context.Context, tx pgx.Tx, year int) ([]Contribution, error) {
	// Only the holders of an account see its rights: to anybody else it has no holder here. A second
	// line of a transfer on a 3a, seen and not cancelled, makes it a move within the 3a; one out of
	// sight, or still awaited, does not.
	rows, err := tx.Query(ctx, `SELECT a.id, a.currency,
		(SELECT CASE WHEN count(*) = 1 THEN min(h.user_id::text) END FROM account_access h
		 WHERE h.space_id = a.space_id AND h.account_id = a.id AND h.level = 4),
		coalesce((SELECT sum(t.amount) FROM split t JOIN operation o ON o.space_id = t.space_id AND o.id = t.operation_id
		 WHERE t.space_id = a.space_id AND t.account_id = a.id AND t.kind = 'transfer' AND o.state = 'posted'
		   AND o.op_date >= make_date($1, 1, 1) AND o.op_date <= make_date($1, 12, 31)
		   AND NOT EXISTS (SELECT FROM split u
		     JOIN operation p ON p.space_id = u.space_id AND p.id = u.operation_id
		     JOIN account b ON b.space_id = u.space_id AND b.id = u.account_id
		     WHERE u.space_id = t.space_id AND u.transfer_id = t.transfer_id AND u.id <> t.id
		       AND b.pension = '3a' AND p.state <> 'cancelled'`+s.db.Readable("u")+`)), 0)::text`+
		base.Counted+` JOIN account_private v3 ON v3.space_id = a.space_id AND v3.account_id = a.id
		WHERE a.space_id = `+base.CurSpace+` AND a.pension = '3a'`+s.db.AtRead()+` ORDER BY a.name, a.id`, year)
	if err != nil {
		return nil, err
	}
	var lines []pensionLine
	var line pensionLine
	_, err = pgx.ForEachRow(rows, []any{&line.account, &line.currency, &line.holder, &line.sum}, func() error {
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return contributionsOf(lines, year)
}

// pensionLine is what one 3a account took in during a year, with its one holder when the caller sees it.
type pensionLine struct {
	account  uuid.UUID
	currency string
	holder   *string
	sum      string
}

// contributionsOf adds up the accounts of one holder per currency; only francs have a ceiling.
func contributionsOf(lines []pensionLine, year int) ([]Contribution, error) {
	list := []Contribution{}
	for _, l := range lines {
		paid, err := money.Parse(l.sum, l.currency)
		if err != nil {
			return nil, err
		}
		c := Contribution{Paid: paid, Accounts: []uuid.UUID{l.account}}
		if l.holder != nil {
			if c.User, err = uuid.Parse(*l.holder); err != nil {
				return nil, err
			}
			if l.currency == "CHF" {
				c.Ceiling = ceiling(year)
			}
			i := slices.IndexFunc(list, func(x Contribution) bool { return x.User == c.User && x.Paid.Currency == l.currency })
			if i >= 0 {
				if list[i].Paid, err = list[i].Paid.Add(paid); err != nil {
					return nil, err
				}
				list[i].Accounts = append(list[i].Accounts, l.account)
				continue
			}
		}
		list = append(list, c)
	}
	return list, nil
}
