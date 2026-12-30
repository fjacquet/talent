package ledger

import (
	"context"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Savings goals: a target that the balance of an account fills. Each is its owner's alone, and needs
// the account to be read. Several on one account divide it by what is set aside for each: one franc
// never counts twice. A goal that comes back every few months is a provision (budget_provision.go).

// GoalInput says what a goal is.
type GoalInput struct {
	Name    string      `json:"name"`
	Account uuid.UUID   `json:"account_id"`
	Target  money.Money `json:"target"`
	Due     *terms.Date `json:"due_on"`
	// SetAside is left as it is when absent, and emptied by null or by another account.
	SetAside entries.Nullable[money.Money] `json:"set_aside,omitzero"`
	// Every makes it a provision that comes back every so many months. Left as it is when absent.
	Every entries.Nullable[int] `json:"every_months,omitzero"`
}

// Goal is a goal and where it stands. Monthly is what is needed each month to be there by Due, over Months;
// Arrival is the day expected at the pace of the last three months, for a goal without a date.
type Goal struct {
	ID      uuid.UUID   `json:"id"`
	Name    string      `json:"name"`
	Account uuid.UUID   `json:"account_id"`
	Target  money.Money `json:"target"`
	Due     *terms.Date `json:"due_on,omitempty"`
	// SetAside is the part of the account that the person gave this goal.
	SetAside *money.Money `json:"set_aside,omitempty"`
	// Undivided: the account carries several goals and nothing is set aside for this one.
	Undivided bool         `json:"undivided,omitempty"`
	Saved     *money.Money `json:"saved,omitempty"`
	Monthly   *money.Money `json:"monthly,omitempty"`
	Months    int          `json:"months,omitempty"`
	Arrival   *terms.Date  `json:"arrival_on,omitempty"`
	Reached   bool         `json:"reached"`
	// Late: the date has passed and the target is not reached.
	Late bool `json:"late"`
	// Every is set on a provision alone, which counts only what was set aside for it.
	Every int `json:"every_months,omitempty"`
	// SetThisMonth: the month's effort was already set aside: a provision's by its gesture, another goal's
	// by raising what is set aside for it.
	SetThisMonth bool `json:"set_this_month,omitempty"`
	// Raised is what was added this month to what is set aside, by the gesture of a provision or by hand.
	Raised *money.Money `json:"-"`
	// AskedThisMonth is what a provision or a dated goal still asks this month.
	AskedThisMonth *money.Money `json:"asked_this_month,omitempty"`
	// Version and Undo serve the gestures of a provision; Undo names the one that can be taken back.
	Version int    `json:"version"`
	Undo    string `json:"undo,omitempty"`
	// Anchor, SetOn and RaisedOn go to the export only.
	Anchor, SetOn, RaisedOn *terms.Date `json:"-"`
}

// monthsLeft counts the monthly dates that remain until due, today excluded; one at least.
func monthsLeft(today, due time.Time) int {
	n := MonthNumber(due) - MonthNumber(today)
	if base.AddMonths(today, n).After(due) {
		n--
	}
	return max(n, 1)
}

// GoalAccount is how the balance of an account is divided among the goals that share it. Left is
// negative when more is set aside than the account holds.
type GoalAccount struct {
	Account  uuid.UUID   `json:"account_id"`
	Balance  money.Money `json:"balance"`
	SetAside money.Money `json:"set_aside"`
	Left     money.Money `json:"left"`
}

// GoalBook is the goals of the caller, and the accounts that several of them share or that are short.
type GoalBook struct {
	Goals    []Goal        `json:"goals"`
	Accounts []GoalAccount `json:"accounts"`
}

// shareOut says where the goals of one account stand, all in its currency. past is the balance three
// months before today, nil when the account had not opened. The account is nil when a single goal
// takes no more than it holds.
func shareOut(goals []Goal, balance apd.Decimal, past *apd.Decimal, today time.Time) ([]Goal, *GoalAccount, error) {
	var aside apd.Decimal
	for _, g := range goals {
		if g.SetAside != nil {
			if _, err := base.Sum.Add(&aside, &aside, &g.SetAside.Amount); err != nil {
				return nil, nil, err
			}
		}
	}
	var left apd.Decimal
	if _, err := base.Sum.Sub(&left, &balance, &aside); err != nil {
		return nil, nil, err
	}
	// Alone without an amount, a goal is the whole account: nothing is divided, so nothing is short.
	// A provision is never the whole account.
	whole := len(goals) == 1 && goals[0].SetAside == nil && goals[0].Every == 0
	short := !whole && left.Sign() < 0 && (len(goals) > 1 || aside.Sign() > 0)
	// The pace of the account says nothing of one goal among several.
	var gained *apd.Decimal
	if len(goals) == 1 && past != nil {
		gained = new(apd.Decimal)
		if _, err := base.Sum.Sub(gained, &balance, past); err != nil {
			return nil, nil, err
		}
	}
	out := make([]Goal, len(goals))
	for i, g := range goals {
		saved := balance
		switch {
		case g.SetAside != nil:
			saved = g.SetAside.Amount
		case g.Every > 0:
			saved = apd.Decimal{}
		case !whole:
			g.Undivided = true
			out[i] = g
			continue
		}
		var err error
		if out[i], err = g.pace(saved, short, gained, today); err != nil {
			return nil, nil, err
		}
	}
	if len(goals) < 2 && !short {
		return out, nil, nil
	}
	currency := goals[0].Target.Currency
	held, set, rest := AsMoney(&balance, currency), AsMoney(&aside, currency), AsMoney(&left, currency)
	if held == nil || set == nil || rest == nil {
		// No amount holds the sum: the division is left unsaid, the goals are not.
		return out, nil, nil
	}
	return out, &GoalAccount{Account: goals[0].Account, Balance: *held, SetAside: *set, Left: *rest}, nil
}

// pace gives the goal with what follows from what is saved, the target and the dates. gained is what
// the account took in over three months, nil when it says nothing of this goal; short, that the
// account holds less than was set aside.
func (g Goal) pace(saved apd.Decimal, short bool, gained *apd.Decimal, today time.Time) (Goal, error) {
	currency := g.Target.Currency
	g.Saved = AsMoney(&saved, currency)
	var left apd.Decimal
	if _, err := base.Sum.Sub(&left, &g.Target.Amount, &saved); err != nil {
		return g, err
	}
	if left.Sign() <= 0 {
		g.Reached = !short
		g.Late = short && g.Due != nil && string(*g.Due) < today.Format(time.DateOnly)
		return g, nil
	}
	if g.Due != nil {
		due, err := time.Parse(time.DateOnly, string(*g.Due))
		if err != nil {
			return g, err
		}
		if due.Before(today) {
			g.Late = true
			// The bill of a provision is still to pay: all that lacks is for now.
			if g.Every == 0 {
				return g, nil
			}
		}
		g.Months = monthsLeft(today, due)
		// Rounded up: a little more each month rather than a last one that is short.
		zero, err := money.Parse("0", currency)
		if err != nil {
			return g, err
		}
		up := apd.BaseContext.WithPrecision(38)
		up.Rounding = apd.RoundCeiling
		var each apd.Decimal
		if _, err := up.Quo(&each, &left, apd.New(int64(g.Months), 0)); err != nil {
			return g, err
		}
		if _, err := up.Quantize(&each, &each, zero.Amount.Exponent); err != nil {
			return g, err
		}
		g.Monthly = AsMoney(&each, currency)
		return g, nil
	}
	if gained == nil || gained.Sign() <= 0 {
		return g, nil
	}
	var months apd.Decimal
	up := apd.BaseContext.WithPrecision(38)
	up.Rounding = apd.RoundCeiling
	if _, err := base.Sum.Mul(&months, &left, apd.New(3, 0)); err != nil {
		return g, err
	}
	if _, err := up.Quo(&months, &months, gained); err != nil {
		return g, err
	}
	if _, err := up.Ceil(&months, &months); err != nil {
		return g, err
	}
	// Beyond a century it is no estimate.
	n, err := months.Int64()
	if err != nil || n > 1200 {
		return g, nil
	}
	day := Day2date(base.AddMonths(today, int(n)))
	g.Arrival = &day
	return g, nil
}

// asked is what a goal still asks this month, nil when nothing: late, reached, without a date or already
// done. whole: the goal is all its account, so its effort is that of the balance of the 1st, start, less
// what the account gained since.
func (g Goal) asked(whole bool, balance, start apd.Decimal, today time.Time) (*money.Money, error) {
	if g.Monthly == nil || g.SetThisMonth {
		return nil, nil
	}
	if !whole {
		return g.Monthly, nil
	}
	// Counted from the 1st too: with fewer months left at each mid-month, an effort made would be asked again.
	first, err := Goal{Target: g.Target, Due: g.Due}.pace(start, false, nil, time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil || first.Monthly == nil {
		return nil, err
	}
	var gained, left apd.Decimal
	if _, err := base.Sum.Sub(&gained, &balance, &start); err != nil {
		return nil, err
	}
	// What the account lost is not asked on top.
	if gained.Sign() < 0 {
		gained = apd.Decimal{}
	}
	if _, err := base.Sum.Sub(&left, &first.Monthly.Amount, &gained); err != nil || left.Sign() <= 0 {
		return nil, err
	}
	return AsMoney(&left, g.Target.Currency), nil
}

// GoalsTx reads the goals of the caller, on the accounts they read; it filters by owner and by what the caller
// reads itself.
func (s *Service) GoalsTx(ctx context.Context, tx pgx.Tx) (book GoalBook, err error) {
	book = GoalBook{Goals: []Goal{}, Accounts: []GoalAccount{}}
	today, err := s.db.Today(ctx, tx)
	if err != nil {
		return book, err
	}
	mine := ""
	if !s.db.SkipAccessChecks() {
		mine = " AND g.owner_id = " + base.CurUser
	}
	// An account that changed currency keeps its goal, without figures.
	rows, err := tx.Query(ctx, `SELECT g.id, g.name, g.account_id, g.currency, a.currency, g.target::text, g.due::text,
		g.set_aside::text, coalesce(g.every_months, 0), g.due_anchor::text, g.set_on::text, g.raised::text, g.raised_on::text, g.version,
		CASE WHEN g.previous IS NULL THEN '' WHEN g.previous ->> 'due' IS DISTINCT FROM g.due::text THEN 'paid' ELSE 'put' END,
		balance_today(g.account_id)::text,
		(SELECT p.opening_balance + coalesce((SELECT sum(o.amount) FROM operation o WHERE o.space_id = g.space_id
		  AND o.account_id = g.account_id AND o.state = 'posted' AND o.op_date <= $1::date), 0)
		  FROM account_private p WHERE p.space_id = g.space_id AND p.account_id = g.account_id AND p.opening_date <= $1::date)::text,
		(SELECT p.opening_balance + coalesce((SELECT sum(o.amount) FROM operation o WHERE o.space_id = g.space_id
		  AND o.account_id = g.account_id AND o.state = 'posted' AND o.op_date < $2::date), 0)
		  FROM account_private p WHERE p.space_id = g.space_id AND p.account_id = g.account_id)::text
		FROM goal g JOIN account a ON a.space_id = g.space_id AND a.id = g.account_id
		WHERE g.space_id = `+base.CurSpace+mine+s.db.Readable("g")+` ORDER BY g.due NULLS LAST, g.name, g.id`, base.AddMonths(today, -3),
		time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return book, err
	}
	// The goals of one account that have figures, with their places in the list.
	type shared struct {
		account       uuid.UUID
		goals         []Goal
		at            []int
		balance, past *string
		start         string
	}
	var accounts []*shared
	byAccount := map[uuid.UUID]*shared{}
	var g Goal
	var currency, of, target, balance, start string
	var due, aside, past, raised *string
	var anchor, setOn, raisedOn *terms.Date
	_, err = pgx.ForEachRow(rows, []any{&g.ID, &g.Name, &g.Account, &currency, &of, &target, &due, &aside,
		&g.Every, &anchor, &setOn, &raised, &raisedOn, &g.Version, &g.Undo, &balance, &past, &start}, func() (err error) {
		row := Goal{ID: g.ID, Name: g.Name, Account: g.Account, Every: g.Every, Version: g.Version, Undo: g.Undo}
		row.Anchor, row.SetOn = anchor, setOn
		thisMonth := func(d *terms.Date) bool { return d != nil && string(*d)[:7] == today.Format("2006-01") }
		row.SetThisMonth = thisMonth(setOn)
		if row.Target, err = money.Parse(target, currency); err != nil {
			return err
		}
		if due != nil {
			d := terms.Date(*due)
			row.Due = &d
		}
		if aside != nil {
			m, err := money.Parse(*aside, currency)
			if err != nil {
				return err
			}
			row.SetAside = &m
		}
		if raised != nil && thisMonth(raisedOn) {
			m, err := money.Parse(*raised, currency)
			if err != nil {
				return err
			}
			row.Raised, row.RaisedOn = &m, raisedOn
		}
		book.Goals = append(book.Goals, row)
		if of != currency {
			return nil
		}
		a := byAccount[row.Account]
		if a == nil {
			a = &shared{account: row.Account, balance: new(balance), past: past, start: start}
			byAccount[row.Account], accounts = a, append(accounts, a)
		}
		a.goals, a.at = append(a.goals, row), append(a.at, len(book.Goals)-1)
		return nil
	})
	if err != nil {
		return book, err
	}
	for _, a := range accounts {
		goals, account, err := standing(a.goals, *a.balance, a.past, a.start, today)
		if err != nil {
			return book, err
		}
		for i, g := range goals {
			book.Goals[a.at[i]] = g
		}
		if account != nil {
			book.Accounts = append(book.Accounts, *account)
		}
	}
	return book, nil
}

// standing says where the goals of one account stand today and what each still asks this month. balance,
// past and start are the figures of the account as the database writes them: today, three months ago (nil
// before it opened) and at the start of the month.
func standing(goals []Goal, balance string, past *string, start string, today time.Time) ([]Goal, *GoalAccount, error) {
	now, _, err := apd.NewFromString(balance)
	if err != nil {
		return nil, nil, err
	}
	var before *apd.Decimal
	if past != nil {
		if before, _, err = apd.NewFromString(*past); err != nil {
			return nil, nil, err
		}
	}
	out, account, err := shareOut(goals, *now, before, today)
	if err != nil {
		return nil, nil, err
	}
	month, _, err := apd.NewFromString(start)
	if err != nil {
		return nil, nil, err
	}
	for i, g := range out {
		whole := len(out) == 1 && g.SetAside == nil && g.Every == 0
		if out[i].AskedThisMonth, err = g.asked(whole, *now, *month, today); err != nil {
			return nil, nil, err
		}
	}
	return out, account, nil
}

// GoalBook gives the goals of the caller and how their accounts are divided.
func (s *Service) GoalBook(ctx context.Context, who store.Who) (book GoalBook, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		book, err = s.GoalsTx(ctx, tx)
		return err
	})
	return book, err
}

// raisedBefore is, in SQL, what a goal was already raised by in the month of the day that arg names.
func raisedBefore(arg string) string {
	return "CASE WHEN date_trunc('month', raised_on) = date_trunc('month', " + arg + "::text::date) THEN raised ELSE 0 END"
}

// SetGoal makes a goal, or changes the one of id when it is not nil.
func (s *Service) SetGoal(ctx context.Context, who store.Who, id uuid.UUID, in GoalInput) (out uuid.UUID, err error) {
	name, err := base.CleanName(in.Name, "name")
	if err != nil {
		return id, err
	}
	if in.Target.Currency == "" || in.Target.Amount.Sign() <= 0 {
		return id, base.Invalid("target")
	}
	if in.Due != nil {
		if err := accounts.CheckDate(string(*in.Due), "due_on"); err != nil {
			return id, err
		}
	}
	if n := in.Every.Value; n != nil && (*n < 1 || *n > maxEvery) {
		return id, base.Invalid("every_months")
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		action := "update"
		if id != uuid.Nil() {
			if err := s.hasGoal(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := s.db.Require(ctx, tx, in.Account, terms.LevelRead); err != nil {
			return err
		}
		currency, err := base.AccountCurrency(ctx, tx, in.Account)
		if err != nil {
			return err
		}
		if currency != in.Target.Currency {
			return &terms.ErrRule{Code: "currency_mismatch"}
		}
		var aside *string
		if m := in.SetAside.Value; m != nil {
			if err := base.CheckAmount(*m, currency); err != nil {
				return err
			}
			aside = new(m.String())
		}
		every := in.Every.Value
		if !in.Every.Present && id != uuid.Nil() {
			if err := tx.QueryRow(ctx, "SELECT every_months FROM goal WHERE space_id = "+base.CurSpace+" AND id = $1", id).Scan(&every); err != nil {
				return err
			}
		}
		if every != nil && in.Due == nil {
			return base.Invalid("due_on")
		}
		if id == uuid.Nil() {
			id, action = uuid.NewV7(), "create"
			_, err = tx.Exec(ctx, `INSERT INTO goal (space_id, id, owner_id, account_id, currency, name, target, due, set_aside,
				every_months, due_anchor)
				VALUES (`+base.CurSpace+`, $1, `+base.CurUser+`, $2, $3, $4, $5::text::numeric, nullif($6, '')::date, $7::text::numeric,
				$8, nullif($6, '')::date)`,
				id, in.Account, currency, name, in.Target.String(), in.Due.Text(), aside, every)
		} else {
			var today terms.Date
			if today, err = s.db.Day(ctx, tx); err != nil {
				return err
			}
			err = base.One(ctx, tx, `UPDATE goal SET set_on = CASE WHEN $9::int IS NOT NULL THEN set_on
					WHEN account_id <> $2 OR currency <> $3 THEN NULL
					WHEN NOT $8 OR $7::text::numeric IS NOT DISTINCT FROM set_aside THEN set_on
					WHEN $7::text::numeric > coalesce(set_aside, 0) THEN $10::text::date END,
				raised = CASE WHEN account_id <> $2 OR currency <> $3 THEN NULL
					WHEN NOT $8 OR $7::text::numeric IS NOT DISTINCT FROM set_aside THEN raised
					ELSE greatest(0, `+raisedBefore("$10")+` + coalesce($7::text::numeric, 0) - coalesce(set_aside, 0)) END,
				raised_on = CASE WHEN NOT $8 OR $7::text::numeric IS NOT DISTINCT FROM set_aside THEN raised_on ELSE $10::text::date END,
				account_id = $2, currency = $3, name = $4, target = $5::text::numeric,
				due = nullif($6, '')::date, set_aside = CASE WHEN $8 THEN $7::text::numeric WHEN account_id = $2 AND currency = $3 THEN set_aside END,
				every_months = $9, due_anchor = CASE WHEN due IS DISTINCT FROM nullif($6, '')::date THEN nullif($6, '')::date ELSE due_anchor END,
				version = version + 1, previous = NULL
				WHERE space_id = `+base.CurSpace+` AND id = $1`, id, in.Account, currency, name, in.Target.String(), in.Due.Text(), aside, in.SetAside.Present, every, string(today))
		}
		if err != nil {
			return err
		}
		return RecordOwnTx(ctx, tx, seq, who, "goal", id, action, in)
	})
	return id, err
}

func (s *Service) hasGoal(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	mine := ""
	if !s.db.SkipAccessChecks() {
		mine = " AND g.owner_id = " + base.CurUser
	}
	var found bool
	err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM goal g WHERE g.space_id = "+base.CurSpace+" AND g.id = $1"+mine+s.db.Readable("g")+")", id).Scan(&found)
	if err == nil && !found {
		err = terms.ErrNotFound
	}
	return err
}

// DeleteGoal removes a goal of the caller.
func (s *Service) DeleteGoal(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.hasGoal(ctx, tx, id); err != nil {
			return err
		}
		if err := base.One(ctx, tx, "DELETE FROM goal WHERE space_id = "+base.CurSpace+" AND id = $1", id); err != nil {
			return err
		}
		return RecordOwnTx(ctx, tx, seq, who, "goal", id, "delete", nil)
	})
}
