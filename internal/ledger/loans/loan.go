package loans

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/loan"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Loans (CPT-7). An account of type loan owes: its balance is minus the capital still due. The table
// is computed on reading from that balance and the terms; an instalment is recorded as a transfer
// from the paying account for all that was paid, and an expense on the loan for interest and insurance.

const maxInstalments = 1200

// LoanRate is the annual rate in percent from a day on. Repayment is the instalment of a fixed loan
// without insurance (absent: computed), or the capital paid back each time on an interest one.
type LoanRate struct {
	From      terms.Date   `json:"from_on"`
	Rate      string       `json:"rate"`
	Repayment *money.Money `json:"repayment,omitempty"`
}

// LoanTerms is what a loan was agreed on.
type LoanTerms struct {
	Kind              string      `json:"kind"`
	Every             int         `json:"every_months"`
	FirstOn           terms.Date  `json:"first_on"`
	Count             int         `json:"instalments,omitempty"`
	Insurance         money.Money `json:"insurance"`
	Rates             []LoanRate  `json:"rates"`
	InterestCategory  *uuid.UUID  `json:"interest_category_id,omitempty"`
	InsuranceCategory *uuid.UUID  `json:"insurance_category_id,omitempty"`
	// Paying is told to who reads that account only.
	Paying *uuid.UUID `json:"paying_account_id,omitempty"`
}

// LoanInput replaces the terms. A paying account that is absent stays, null removes it.
type LoanInput struct {
	Kind              string                      `json:"kind"`
	Every             int                         `json:"every_months"`
	FirstOn           terms.Date                  `json:"first_on"`
	Count             int                         `json:"instalments"`
	Insurance         money.Money                 `json:"insurance"`
	Rates             []LoanRate                  `json:"rates"`
	InterestCategory  *uuid.UUID                  `json:"interest_category_id"`
	InsuranceCategory *uuid.UUID                  `json:"insurance_category_id"`
	Paying            entries.Nullable[uuid.UUID] `json:"paying_account_id"`
}

// LoanTransfer is money that already came to the loan and records no instalment yet.
type LoanTransfer struct {
	ID     uuid.UUID   `json:"id"`
	Date   terms.Date  `json:"date"`
	Amount money.Money `json:"amount"`
}

// LoanView is a loan today. Without terms there is the capital alone.
type LoanView struct {
	Terms *LoanTerms `json:"terms,omitempty"`
	// Capital still due, zero when nothing is.
	Capital money.Money `json:"capital"`
	// Rows are the instalments not recorded yet, oldest first.
	Rows []loan.Row `json:"rows"`
	// EndOn and InterestLeft are absent when the capital is never all paid back.
	EndOn        terms.Date     `json:"end_on,omitempty"`
	InterestLeft *money.Money   `json:"interest_left,omitempty"`
	NeverRepaid  bool           `json:"never_repaid,omitempty"`
	Transfers    []LoanTransfer `json:"transfers"`
}

// InstalmentInput records the instalment of Day, paid on Date. Paid is all that was paid; interest and
// insurance are the part of it that is spent. It is a new transfer (ID, OutID, InID, From), or one that
// is there already, named by its arrival on the loan.
type InstalmentInput struct {
	Day       terms.Date  `json:"day"`
	Date      terms.Date  `json:"date"`
	Paid      money.Money `json:"paid"`
	Interest  money.Money `json:"interest"`
	Insurance money.Money `json:"insurance"`
	ExpenseID uuid.UUID   `json:"expense_id"`
	ID        uuid.UUID   `json:"id"`
	OutID     uuid.UUID   `json:"out_id"`
	InID      uuid.UUID   `json:"in_id"`
	From      uuid.UUID   `json:"from"`
	Existing  uuid.UUID   `json:"existing_id"`
}

// Recorded is what an instalment wrote, or found written.
type Recorded struct {
	Operations []entries.Operation `json:"operations"`
	replayed   bool
}

// Replayed reports that the instalment was recorded already and nothing was written.
func (r Recorded) Replayed() bool { return r.replayed }

// loanDays are the days still to pay, from the day from on: one instalment in a month at most, and a
// month that has a record has its instalment. count 0: no end.
func loanDays(first terms.Date, every, count int, from terms.Date, done map[string]bool) []string {
	start, err := time.Parse(time.DateOnly, string(first))
	if err != nil || every < 1 {
		return nil
	}
	var days []string
	for k := 0; len(days) < maxInstalments && (count == 0 || k < count); k++ {
		d := base.AddMonths(start, every*k)
		if d.Year() > 2200 {
			break
		}
		if day := d.Format(time.DateOnly); day >= string(from) && !done[day[:7]] {
			days = append(days, day)
		}
	}
	return days
}

// loanRecord is what recorded the instalment of a day; Stands when both its operations are still there.
type loanRecord struct {
	Day     terms.Date
	Arrival uuid.UUID
	Expense *uuid.UUID
	Stands  bool
}

// LoanRecordsTx reads what was recorded of the instalments of a loan account. It does not check rights: the
// account must be one that the caller reads.
func LoanRecordsTx(ctx context.Context, tx pgx.Tx, account uuid.UUID) ([]loanRecord, error) {
	there := func(id string) string {
		return `EXISTS (SELECT FROM operation o WHERE o.space_id = r.space_id AND o.id = ` + id +
			` AND o.account_id = r.account_id AND o.state <> 'cancelled')`
	}
	rows, err := tx.Query(ctx, "SELECT r.day::text, r.arrival_id, r.expense_id, "+there("r.arrival_id")+
		" AND (r.expense_id IS NULL OR "+there("r.expense_id")+") FROM loan_record r WHERE r.space_id = "+base.CurSpace+
		" AND r.account_id = $1", account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[loanRecord])
}

// recordedMonths are the months, "2030-01", whose instalment is recorded.
func recordedMonths(records []loanRecord) map[string]bool {
	done := map[string]bool{}
	for _, r := range records {
		if r.Stands {
			done[string(r.Day[:7])] = true
		}
	}
	return done
}

// TermsTx reads the terms of the loan account, nil when none are set. It does not check rights: the
// account must be one that the caller reads. Paying is only an account that the caller reads; currency is
// that of the account.
func (s *Service) TermsTx(ctx context.Context, tx pgx.Tx, account uuid.UUID, currency string) (*LoanTerms, error) {
	t := &LoanTerms{}
	var insurance string
	err := tx.QueryRow(ctx, `SELECT kind, every_months, first_on::text, coalesce(instalments, 0), insurance::text,
		interest_category_id, insurance_category_id FROM loan WHERE space_id = `+base.CurSpace+` AND account_id = $1`, account).
		Scan(&t.Kind, &t.Every, &t.FirstOn, &t.Count, &insurance, &t.InterestCategory, &t.InsuranceCategory)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if t.Insurance, err = money.Parse(insurance, currency); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT from_on::text, trim_scale(rate)::text, repayment::text FROM loan_rate
		WHERE space_id = `+base.CurSpace+` AND account_id = $1 ORDER BY from_on`, account)
	if err != nil {
		return nil, err
	}
	var r LoanRate
	var repayment string
	if _, err := pgx.ForEachRow(rows, []any{&r.From, &r.Rate, &repayment}, func() error {
		m, err := money.Parse(repayment, currency)
		if err != nil {
			return err
		}
		r.Repayment = nil
		if !m.IsZero() {
			r.Repayment = &m
		}
		t.Rates = append(t.Rates, r)
		return nil
	}); err != nil {
		return nil, err
	}
	visible := ""
	if !s.db.SkipAccessChecks() {
		visible = " AND payer_id IN (SELECT account_id FROM account_access WHERE space_id = " + base.CurSpace +
			" AND user_id = " + base.CurUser + " AND level >= 2)"
	}
	err = tx.QueryRow(ctx, "SELECT payer_id FROM loan_payer WHERE space_id = "+base.CurSpace+" AND account_id = $1"+visible+
		" ORDER BY set_at DESC, payer_id LIMIT 1", account).Scan(&t.Paying)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return t, err
}

// reckon is the table of terms from capital, for the days not recorded from the opening of the account.
func reckon(t LoanTerms, capital money.Money, opened terms.Date, records []loanRecord) ([]loan.Row, error) {
	terms := loan.Terms{Fixed: t.Kind == "fixed", Every: t.Every, Insurance: t.Insurance.Amount}
	for _, r := range t.Rates {
		rate, _, err := apd.NewFromString(r.Rate)
		if err != nil {
			return nil, err
		}
		x := loan.Rate{From: string(r.From), Rate: *rate}
		if r.Repayment != nil {
			x.Repayment = r.Repayment.Amount
		}
		terms.Rates = append(terms.Rates, x)
	}
	return loan.Table(capital, terms, loanDays(t.FirstOn, t.Every, t.Count, opened, recordedMonths(records)))
}

// loanAccount is the account of a loan that the caller reads; any other is not found.
func (s *Service) loanAccount(ctx context.Context, tx pgx.Tx, id uuid.UUID, min int) (accounts.Account, error) {
	a, err := s.accounts.AccountTx(ctx, tx, id)
	if err != nil {
		return a, err
	}
	if a.Type != "loan" {
		return a, terms.ErrNotFound
	}
	return a, s.db.Require(ctx, tx, id, min)
}

// DueOf is the capital still due on the loan account a, never less than nothing. An error
// amount_range when the balance of a is not known.
func DueOf(a accounts.Account) (money.Money, error) {
	if a.Balance == nil {
		return money.Money{}, &terms.ErrRule{Code: "amount_range"}
	}
	due := a.Balance.Neg()
	if due.Amount.Sign() < 0 {
		return money.Parse("0", a.Currency)
	}
	return due, nil
}

// Loan reads the loan of an account, for who reads the account.
func (s *Service) Loan(ctx context.Context, who store.Who, account uuid.UUID) (out LoanView, err error) {
	out.Rows, out.Transfers = []loan.Row{}, []LoanTransfer{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		a, err := s.loanAccount(ctx, tx, account, terms.LevelRead)
		if err != nil {
			return err
		}
		if out.Capital, err = DueOf(a); err != nil {
			return err
		}
		if out.Terms, err = s.TermsTx(ctx, tx, account, a.Currency); err != nil || out.Terms == nil {
			return err
		}
		records, err := LoanRecordsTx(ctx, tx, account)
		if err != nil {
			return err
		}
		rows, err := reckon(*out.Terms, out.Capital, terms.Date(a.OpeningDate), records)
		if errors.Is(err, loan.ErrNeverRepaid) {
			out.NeverRepaid = true
			return nil
		}
		if err != nil {
			return err
		}
		out.Rows = rows
		if n := len(rows); n > 0 && rows[n-1].Remaining.IsZero() {
			out.EndOn = terms.Date(rows[n-1].Day)
			total, err := money.Parse("0", a.Currency)
			for _, r := range rows {
				if err == nil {
					total, err = total.Add(r.Interest)
				}
			}
			if err != nil {
				return &terms.ErrRule{Code: "amount_range"}
			}
			out.InterestLeft = &total
		}
		out.Transfers, err = s.loanTransfers(ctx, tx, a, records)
		return err
	})
	return out, err
}

// loanTransfers are the latest arrivals on the loan that record no instalment.
func (s *Service) loanTransfers(ctx context.Context, tx pgx.Tx, a accounts.Account, records []loanRecord) ([]LoanTransfer, error) {
	used := []uuid.UUID{}
	for _, r := range records {
		if r.Stands {
			used = append(used, r.Arrival)
		}
	}
	rows, err := tx.Query(ctx, `SELECT o.id, o.op_date::text, s.amount::text FROM operation o
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'transfer' AND s.amount > 0
		WHERE o.space_id = `+base.CurSpace+` AND o.account_id = $1 AND o.state = 'posted' AND o.id <> ALL($2)
		ORDER BY o.op_date DESC, o.id DESC LIMIT 12`, a.ID, used)
	if err != nil {
		return nil, err
	}
	list := []LoanTransfer{}
	var x LoanTransfer
	var amount string
	_, err = pgx.ForEachRow(rows, []any{&x.ID, &x.Date, &amount}, func() (err error) {
		x.Amount, err = money.Parse(amount, a.Currency)
		list = append(list, x)
		return err
	})
	return list, err
}

// Check verifies the terms of a loan in currency. On an interest loan it sets Count to 0.
func (in *LoanInput) Check(currency string) error {
	switch {
	case in.Kind != "fixed" && in.Kind != "interest":
		return base.Invalid("kind")
	case !slices.Contains([]int{1, 3, 6, 12}, in.Every):
		return base.Invalid("every_months")
	case in.Kind == "fixed" && (in.Count < 1 || in.Count > maxInstalments):
		return base.Invalid("instalments")
	case len(in.Rates) == 0 || len(in.Rates) > 100:
		return base.Invalid("rates")
	}
	if in.Kind != "fixed" {
		in.Count = 0
	}
	if err := accounts.CheckDate(string(in.FirstOn), "first_on"); err != nil {
		return err
	}
	if err := base.CheckAmount(in.Insurance, currency); err != nil {
		return err
	}
	seen := map[terms.Date]bool{}
	for _, r := range in.Rates {
		if err := accounts.CheckDate(string(r.From), "from_on"); err != nil {
			return err
		}
		if seen[r.From] {
			return base.Invalid("from_on")
		}
		seen[r.From] = true
		d, _, err := apd.NewFromString(r.Rate)
		if err != nil || d.Form != apd.Finite || d.Negative || d.Cmp(apd.New(100, 0)) > 0 || d.Exponent < -6 || len(r.Rate) > 12 {
			return base.Invalid("rate")
		}
		if r.Repayment != nil {
			if err := base.CheckAmount(*r.Repayment, currency); err != nil {
				return err
			}
		}
	}
	return nil
}

// SetLoan writes the terms of a loan, for the holder of its account. Terms that would never repay the
// capital are kept, and the reading says so: the capital may change.
func (s *Service) SetLoan(ctx context.Context, who store.Who, account uuid.UUID, in LoanInput) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		a, err := s.loanAccount(ctx, tx, account, terms.LevelHolder)
		if err != nil {
			return err
		}
		if err := in.Check(a.Currency); err != nil {
			return err
		}
		for _, c := range []*uuid.UUID{in.InterestCategory, in.InsuranceCategory} {
			var there bool
			if c == nil {
				continue
			}
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+base.CurSpace+" AND id = $1)", *c).
				Scan(&there); err != nil {
				return err
			}
			if !there {
				return base.Invalid("category_id")
			}
		}
		before, err := s.TermsTx(ctx, tx, account, a.Currency)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO loan (space_id, account_id, kind, every_months, first_on, instalments, insurance,
			interest_category_id, insurance_category_id)
			VALUES (`+base.CurSpace+`, $1, $2, $3, $4::text::date, nullif($5, 0), $6::text::numeric, $7, $8)
			ON CONFLICT (space_id, account_id) DO UPDATE SET kind = excluded.kind, every_months = excluded.every_months,
			  first_on = excluded.first_on, instalments = excluded.instalments, insurance = excluded.insurance,
			  interest_category_id = excluded.interest_category_id, insurance_category_id = excluded.insurance_category_id`,
			account, in.Kind, in.Every, string(in.FirstOn), in.Count, in.Insurance.String(), in.InterestCategory,
			in.InsuranceCategory); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM loan_rate WHERE space_id = "+base.CurSpace+" AND account_id = $1", account); err != nil {
			return err
		}
		for _, r := range in.Rates {
			repayment := "0"
			if r.Repayment != nil {
				repayment = r.Repayment.String()
			}
			if _, err := tx.Exec(ctx, "INSERT INTO loan_rate (space_id, account_id, from_on, rate, repayment) VALUES ("+
				base.CurSpace+", $1, $2::text::date, $3::text::numeric, $4::text::numeric)", account, string(r.From), r.Rate, repayment); err != nil {
				return err
			}
		}
		if err := s.setPayer(ctx, tx, account, in.Paying); err != nil {
			return err
		}
		after, err := s.TermsTx(ctx, tx, account, a.Currency)
		if err != nil {
			return err
		}
		// The history is read by all who read the loan: the paying account stays out of it.
		after.Paying = nil
		c := base.Change{Object: "loan", ID: account, Account: account, Action: "create", After: after}
		if before != nil {
			before.Paying = nil
			c.Action, c.Before = "update", before
		}
		return base.Record(ctx, tx, seq, c)
	})
}

// setPayer replaces the paying accounts that the caller sees; the others are not theirs to touch.
func (s *Service) setPayer(ctx context.Context, tx pgx.Tx, account uuid.UUID, payer entries.Nullable[uuid.UUID]) error {
	if !payer.Present {
		return nil
	}
	if p := payer.Value; p != nil {
		if *p == account {
			return base.Invalid("paying_account_id")
		}
		if err := s.db.Require(ctx, tx, *p, terms.LevelRead); err != nil {
			return err
		}
		if _, err := base.AccountCurrency(ctx, tx, *p); err != nil {
			return err
		}
	}
	visible := ""
	if !s.db.SkipAccessChecks() {
		visible = " AND payer_id IN (SELECT account_id FROM account_access WHERE space_id = " + base.CurSpace +
			" AND user_id = " + base.CurUser + " AND level >= 2)"
	}
	if _, err := tx.Exec(ctx, "DELETE FROM loan_payer WHERE space_id = "+base.CurSpace+" AND account_id = $1"+visible, account); err != nil {
		return err
	}
	if payer.Value == nil {
		return nil
	}
	_, err := tx.Exec(ctx, "INSERT INTO loan_payer (space_id, account_id, payer_id) VALUES ("+base.CurSpace+", $1, $2)",
		account, *payer.Value)
	return err
}

// instalment is what an input records: what it spends, the arrival on the loan it names, and its expense.
type instalment struct {
	spent   money.Money
	arrival uuid.UUID
	expense *uuid.UUID
}

// instalmentOf checks in against the terms of the loan, in currency and opened on that day.
func instalmentOf(t LoanTerms, currency string, opened terms.Date, in InstalmentInput) (out instalment, err error) {
	if err := accounts.CheckDate(string(in.Day), "day"); err != nil {
		return out, err
	}
	if !slices.Contains(loanDays(t.FirstOn, t.Every, t.Count, opened, nil), string(in.Day)) {
		return out, base.Invalid("day")
	}
	if err := accounts.CheckDate(string(in.Date), "date"); err != nil {
		return out, err
	}
	for _, part := range []struct {
		field string
		m     money.Money
	}{{"interest", in.Interest}, {"insurance", in.Insurance}} {
		if err := base.CheckAmount(part.m, currency); err != nil {
			return out, &terms.ErrRule{Code: "invalid_request", Field: part.field}
		}
	}
	if out.spent, err = in.Interest.Add(in.Insurance); err != nil {
		return out, &terms.ErrRule{Code: "amount_range"}
	}
	if (in.ExpenseID == uuid.Nil()) != out.spent.IsZero() {
		return out, base.Invalid("expense_id")
	}
	out.arrival = cmp.Or(in.Existing, in.InID)
	if !out.spent.IsZero() {
		out.expense = &in.ExpenseID
	}
	return out, nil
}

// priorRecords says what the records hold of the instalment of day: the operations it wrote, when it is
// recorded already, else the records to drop, whose operations are gone.
func priorRecords(records []loanRecord, day terms.Date, x instalment) (written []uuid.UUID, stale []loanRecord, err error) {
	for _, r := range records {
		switch {
		case r.Day[:7] != day[:7] && !(r.Stands && r.Arrival == x.arrival):
		case r.Stands && r.Day[:7] == day[:7] && r.Arrival == x.arrival && entries.Same(r.Expense, x.expense):
			written = []uuid.UUID{r.Arrival}
			if x.expense != nil {
				written = append(written, *x.expense)
			}
			return written, nil, nil
		case r.Stands:
			return nil, nil, base.Conflict("loan_recorded")
		default:
			stale = append(stale, r)
		}
	}
	return nil, stale, nil
}

// checkPaid checks all that was paid into a loan in currency, of which spent is spent.
func checkPaid(currency string, paid, spent money.Money) error {
	if err := entries.RequirePositive("paid", paid); err != nil {
		return err
	}
	if paid.Currency != currency {
		return &terms.ErrRule{Code: "currency_mismatch"}
	}
	if rest, err := entries.Minus(paid, spent); err != nil || rest.Amount.Sign() < 0 {
		return &terms.ErrRule{Code: "loan_parts"}
	}
	return nil
}

// dropRecords removes the records, with what their instalments had spent: it is replaced, not spent twice.
func (s *Service) dropRecords(ctx context.Context, tx pgx.Tx, seq int64, account uuid.UUID, stale []loanRecord) error {
	for _, r := range stale {
		if r.Expense != nil {
			old, err := s.entries.OperationTx(ctx, tx, *r.Expense)
			if err != nil {
				return err
			}
			if old != nil && old.Account == account {
				if err := s.entries.ApplyTx(ctx, tx, seq, "delete", old, nil, 0); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, "DELETE FROM loan_record WHERE space_id = "+base.CurSpace+
			" AND account_id = $1 AND day = $2::text::date", account, string(r.Day)); err != nil {
			return err
		}
	}
	return nil
}

// existingArrival is the transfer that is there already, named by its arrival on the loan.
func (s *Service) existingArrival(ctx context.Context, tx pgx.Tx, account, id uuid.UUID) (*entries.Operation, error) {
	o, err := s.entries.VisibleTx(ctx, tx, id, terms.LevelEdit)
	if err != nil {
		return nil, err
	}
	if o.Account != account || o.State != "posted" || o.TransferLine() == nil || entries.Departs(o) {
		return nil, &terms.ErrRule{Code: "loan_transfer"}
	}
	// Both accounts, as for a new one; a transfer whose other side is awaited has none yet.
	if o.Transfer.State == "complete" {
		both, err := s.entries.EditsBothTx(ctx, tx, o)
		if err != nil {
			return nil, err
		}
		if !both {
			return nil, terms.ErrForbidden
		}
	}
	return o, nil
}

// enterArrival writes the new transfer of an instalment and gives its operations.
func (s *Service) enterArrival(ctx context.Context, tx pgx.Tx, seq int64, who store.Who, account uuid.UUID,
	in InstalmentInput) ([]entries.Operation, error) {
	transfer := entries.TransferInput{ID: in.ID, OutID: in.OutID, InID: in.InID, From: in.From, To: account,
		Sent: in.Paid, Received: in.Paid, Date: in.Date}
	leaving, arriving, err := transfer.Drafts()
	if err != nil {
		return nil, err
	}
	made, err := s.entries.EnterTransferTx(ctx, tx, seq, who, in.ID, &leaving, &arriving)
	if err != nil {
		return nil, err
	}
	// Ids that a transfer used already record nothing new.
	if made.Replayed() {
		return nil, base.Conflict("id_reused")
	}
	return made.Operations, nil
}

// RecordInstalment writes one instalment in one write, so that one undo takes back both operations.
// Sent again it answers what it wrote. It is for who may edit the loan and, when it writes the transfer,
// the paying account; a repeated call and an arrival already written ask for the loan alone.
func (s *Service) RecordInstalment(ctx context.Context, who store.Who, account uuid.UUID, in InstalmentInput) (out Recorded, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		a, err := s.loanAccount(ctx, tx, account, terms.LevelEdit)
		if err != nil {
			return err
		}
		t, err := s.TermsTx(ctx, tx, account, a.Currency)
		if err != nil {
			return err
		}
		if t == nil {
			return &terms.ErrRule{Code: "loan_terms"}
		}
		x, err := instalmentOf(*t, a.Currency, terms.Date(a.OpeningDate), in)
		if err != nil {
			return err
		}
		records, err := LoanRecordsTx(ctx, tx, account)
		if err != nil {
			return err
		}
		written, stale, err := priorRecords(records, in.Day, x)
		if err != nil {
			return err
		}
		if written != nil {
			out.replayed = true
			out.Operations, err = s.entries.OperationsTx(ctx, tx, written)
			return err
		}
		latest, err := s.entries.LatestTx(ctx, tx)
		if err != nil {
			return err
		}
		if in.Date > latest {
			return &terms.ErrRule{Code: "date_in_future"}
		}
		if err := s.dropRecords(ctx, tx, seq, account, stale); err != nil {
			return err
		}
		paid, date := in.Paid, in.Date
		var existing *entries.Operation
		if in.Existing != uuid.Nil() {
			if existing, err = s.existingArrival(ctx, tx, account, in.Existing); err != nil {
				return err
			}
			paid, date = existing.TransferLine().Amount, existing.Effective()
		}
		if err := checkPaid(a.Currency, paid, x.spent); err != nil {
			return err
		}
		if existing != nil {
			out.Operations = []entries.Operation{*existing}
		} else if out.Operations, err = s.enterArrival(ctx, tx, seq, who, account, in); err != nil {
			return err
		}
		if x.expense != nil {
			o, err := s.enterSpent(ctx, tx, seq, who, a, t, *x.expense, date, in)
			if err != nil {
				return err
			}
			out.Operations = append(out.Operations, o)
		}
		_, err = tx.Exec(ctx, `INSERT INTO loan_record (space_id, account_id, day, arrival_id, expense_id)
			VALUES (`+base.CurSpace+`, $1, $2::text::date, $3, $4)`, account, string(in.Day), x.arrival, x.expense)
		return err
	})
	return out, err
}

// enterSpent writes the expense of an instalment on the loan: one line for the interest, one for the
// insurance.
func (s *Service) enterSpent(ctx context.Context, tx pgx.Tx, seq int64, who store.Who, a accounts.Account, t *LoanTerms,
	id uuid.UUID, date terms.Date, in InstalmentInput) (o entries.Operation, err error) {
	total, err := in.Interest.Add(in.Insurance)
	if err != nil {
		return o, &terms.ErrRule{Code: "amount_range"}
	}
	input := entries.OperationInput{ID: id, Account: a.ID, Amount: total.Neg(), OperatedOn: &date}
	for _, l := range []entries.SplitInput{{Category: t.InterestCategory, Amount: in.Interest.Neg()},
		{Category: t.InsuranceCategory, Amount: in.Insurance.Neg()}} {
		if !l.Amount.IsZero() {
			input.Splits = append(input.Splits, l)
		}
	}
	if o, err = input.Draft(); err != nil {
		return o, err
	}
	if used, err := s.entries.ReplayTx(ctx, tx, o); used != nil || err != nil {
		return o, cmp.Or(err, base.Conflict("id_reused"))
	}
	o.State, o.CreatedBy = "posted", who.User
	if err := s.entries.ApplyTx(ctx, tx, seq, "create", nil, &o, 0); err != nil {
		return o, err
	}
	return o, s.entries.DecorateTx(ctx, tx, &o)
}

// LoanDue is a loan whose instalment of Day is past and not recorded.
type LoanDue struct {
	Account uuid.UUID  `json:"account_id"`
	Day     terms.Date `json:"day"`
}

// LoansDueTx says it of the open loans among accounts. It asks for no level: the caller must pass only
// accounts that it may edit.
func (s *Service) LoansDueTx(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID, today terms.Date) ([]LoanDue, error) {
	out := []LoanDue{}
	rows, err := tx.Query(ctx, `SELECT a.id FROM account a JOIN loan l ON l.space_id = a.space_id AND l.account_id = a.id
		WHERE a.space_id = `+base.CurSpace+` AND a.type = 'loan' AND a.id = ANY($1) ORDER BY a.name, a.id`, accounts)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		a, err := s.accounts.AccountTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		// Nothing is due once nothing is owed.
		if a.Balance == nil || a.Balance.Amount.Sign() >= 0 {
			continue
		}
		t, err := s.TermsTx(ctx, tx, id, a.Currency)
		if err != nil {
			return nil, err
		}
		records, err := LoanRecordsTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if days := loanDays(t.FirstOn, t.Every, t.Count, terms.Date(a.OpeningDate), recordedMonths(records)); len(days) > 0 && terms.Date(days[0]) < today {
			out = append(out, LoanDue{id, terms.Date(days[0])})
		}
	}
	return out, nil
}
