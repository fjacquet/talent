package ledger

import (
	"context"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Savings goals: a target that the balance of an account fills. Each is its owner's alone, and needs
// the account to be read.

// GoalInput says what a goal is.
type GoalInput struct {
	Name    string      `json:"name"`
	Account uuid.UUID   `json:"account_id"`
	Target  money.Money `json:"target"`
	Due     *Date       `json:"due_on"`
}

// Goal is a goal and where it stands. Monthly is what is needed each month to be there by Due, over Months;
// Arrival is the day expected at the pace of the last three months, for a goal without a date.
type Goal struct {
	ID      uuid.UUID    `json:"id"`
	Name    string       `json:"name"`
	Account uuid.UUID    `json:"account_id"`
	Target  money.Money  `json:"target"`
	Due     *Date        `json:"due_on,omitempty"`
	Saved   *money.Money `json:"saved,omitempty"`
	Monthly *money.Money `json:"monthly,omitempty"`
	Months  int          `json:"months,omitempty"`
	Arrival *Date        `json:"arrival_on,omitempty"`
	Reached bool         `json:"reached"`
	// Late: the date has passed and the target is not reached.
	Late bool `json:"late"`
}

// monthsLeft counts the monthly dates that remain until due, today excluded; one at least.
func monthsLeft(today, due time.Time) int {
	n := monthNumber(due) - monthNumber(today)
	if addMonths(today, n).After(due) {
		n--
	}
	return max(n, 1)
}

// pace fills what follows from the balance, the target and the dates. past is the balance three months
// before today, nil when the account had not opened.
func (g *Goal) pace(saved apd.Decimal, past *apd.Decimal, today time.Time) error {
	currency := g.Target.Currency
	g.Saved = asMoney(&saved, currency)
	var left apd.Decimal
	if _, err := sum.Sub(&left, &g.Target.Amount, &saved); err != nil {
		return err
	}
	if left.Sign() <= 0 {
		g.Reached = true
		return nil
	}
	if g.Due != nil {
		due, err := time.Parse(time.DateOnly, string(*g.Due))
		if err != nil {
			return err
		}
		if due.Before(today) {
			g.Late = true
			return nil
		}
		g.Months = monthsLeft(today, due)
		// Rounded up: a little more each month rather than a last one that is short.
		zero, err := money.Parse("0", currency)
		if err != nil {
			return err
		}
		up := apd.BaseContext.WithPrecision(38)
		up.Rounding = apd.RoundCeiling
		var each apd.Decimal
		if _, err := up.Quo(&each, &left, apd.New(int64(g.Months), 0)); err != nil {
			return err
		}
		if _, err := up.Quantize(&each, &each, zero.Amount.Exponent); err != nil {
			return err
		}
		g.Monthly = asMoney(&each, currency)
		return nil
	}
	if past == nil {
		return nil
	}
	var gained, months apd.Decimal
	if _, err := sum.Sub(&gained, &saved, past); err != nil {
		return err
	}
	if gained.Sign() <= 0 {
		return nil
	}
	up := apd.BaseContext.WithPrecision(38)
	up.Rounding = apd.RoundCeiling
	if _, err := sum.Mul(&months, &left, apd.New(3, 0)); err != nil {
		return err
	}
	if _, err := up.Quo(&months, &months, &gained); err != nil {
		return err
	}
	if _, err := up.Ceil(&months, &months); err != nil {
		return err
	}
	// Beyond a century it is no estimate.
	n, err := months.Int64()
	if err != nil || n > 1200 {
		return nil
	}
	day := day2date(addMonths(today, int(n)))
	g.Arrival = &day
	return nil
}

// goals reads the goals of the caller, on the accounts they read.
func (s *Service) goals(ctx context.Context, tx pgx.Tx) (list []Goal, err error) {
	today, err := s.today(ctx, tx)
	if err != nil {
		return nil, err
	}
	mine := ""
	if !s.SkipAccessChecks {
		mine = " AND g.owner_id = " + curUser
	}
	// An account that changed currency keeps its goal, without figures.
	rows, err := tx.Query(ctx, `SELECT g.id, g.name, g.account_id, g.currency, a.currency, g.target::text, g.due::text,
		balance_today(g.account_id)::text,
		(SELECT p.opening_balance + coalesce((SELECT sum(o.amount) FROM operation o WHERE o.space_id = g.space_id
		  AND o.account_id = g.account_id AND o.state = 'posted' AND o.op_date <= $1::date), 0)
		  FROM account_private p WHERE p.space_id = g.space_id AND p.account_id = g.account_id AND p.opening_date <= $1::date)::text
		FROM goal g JOIN account a ON a.space_id = g.space_id AND a.id = g.account_id
		WHERE g.space_id = `+curSpace+mine+s.readable("g")+` ORDER BY g.due NULLS LAST, g.name, g.id`, addMonths(today, -3))
	if err != nil {
		return nil, err
	}
	list = []Goal{}
	var g Goal
	var currency, of, target, balance string
	var due, past *string
	_, err = pgx.ForEachRow(rows, []any{&g.ID, &g.Name, &g.Account, &currency, &of, &target, &due, &balance, &past}, func() (err error) {
		row := Goal{ID: g.ID, Name: g.Name, Account: g.Account}
		if row.Target, err = money.Parse(target, currency); err != nil {
			return err
		}
		if due != nil {
			d := Date(*due)
			row.Due = &d
		}
		if of != currency {
			list = append(list, row)
			return nil
		}
		saved, _, err := apd.NewFromString(balance)
		if err != nil {
			return err
		}
		var before *apd.Decimal
		if past != nil {
			if before, _, err = apd.NewFromString(*past); err != nil {
				return err
			}
		}
		if err := row.pace(*saved, before, today); err != nil {
			return err
		}
		list = append(list, row)
		return nil
	})
	return list, err
}

// Goals gives the goals of the caller.
func (s *Service) Goals(ctx context.Context, who store.Who) (list []Goal, err error) {
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		list, err = s.goals(ctx, tx)
		return err
	})
	return list, err
}

// SetGoal makes a goal, or changes the one of id when it is not nil.
func (s *Service) SetGoal(ctx context.Context, who store.Who, id uuid.UUID, in GoalInput) (out uuid.UUID, err error) {
	name, err := cleanName(in.Name, "name")
	if err != nil {
		return id, err
	}
	if in.Target.Currency == "" || in.Target.Amount.Sign() <= 0 {
		return id, invalid("target")
	}
	if in.Due != nil {
		if err := checkDate(string(*in.Due), "due_on"); err != nil {
			return id, err
		}
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		action := "update"
		if id != uuid.Nil() {
			if err := s.hasGoal(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := s.require(ctx, tx, in.Account, LevelRead); err != nil {
			return err
		}
		currency, err := accountCurrency(ctx, tx, in.Account)
		if err != nil {
			return err
		}
		if currency != in.Target.Currency {
			return &ErrRule{Code: "currency_mismatch"}
		}
		if id == uuid.Nil() {
			id, action = uuid.NewV7(), "create"
			_, err = tx.Exec(ctx, `INSERT INTO goal (space_id, id, owner_id, account_id, currency, name, target, due)
				VALUES (`+curSpace+`, $1, `+curUser+`, $2, $3, $4, $5::text::numeric, nullif($6, '')::date)`,
				id, in.Account, currency, name, in.Target.String(), in.Due.text())
		} else {
			err = one(ctx, tx, `UPDATE goal SET account_id = $2, currency = $3, name = $4, target = $5::text::numeric,
				due = nullif($6, '')::date WHERE space_id = `+curSpace+` AND id = $1`, id, in.Account, currency, name, in.Target.String(), in.Due.text())
		}
		if err != nil {
			return err
		}
		return recordOwn(ctx, tx, seq, who, "goal", id, action, in)
	})
	return id, err
}

func (s *Service) hasGoal(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	mine := ""
	if !s.SkipAccessChecks {
		mine = " AND g.owner_id = " + curUser
	}
	var found bool
	err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM goal g WHERE g.space_id = "+curSpace+" AND g.id = $1"+mine+s.readable("g")+")", id).Scan(&found)
	if err == nil && !found {
		err = ErrNotFound
	}
	return err
}

// DeleteGoal removes a goal of the caller.
func (s *Service) DeleteGoal(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.hasGoal(ctx, tx, id); err != nil {
			return err
		}
		if err := one(ctx, tx, "DELETE FROM goal WHERE space_id = "+curSpace+" AND id = $1", id); err != nil {
			return err
		}
		return recordOwn(ctx, tx, seq, who, "goal", id, "delete", nil)
	})
}
