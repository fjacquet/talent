package ledgertest

import (
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Operation writes one operation with one line. No service writes them yet.
func (b Book) Operation(account uuid.UUID, currency, amount, state string, cleared bool, payee, category any) uuid.UUID {
	b.T.Helper()
	id := uuid.NewV7()
	b.Must(b.DB.App.Write(ctx, b.Alice, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO operation
			(space_id, id, account_id, currency, amount, operated_on, state, cleared_by, cleared_at, payee_id, created_by)
			VALUES ($1, $2, $3, $4, $5::text::numeric, '2026-02-01', $6, CASE WHEN $7 THEN $8::uuid END,
			  CASE WHEN $7 THEN now() END, $9, $8)`,
			b.Alice.Space, id, account, currency, amount, state, cleared, b.Alice.User, payee)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO split (space_id, id, operation_id, account_id, currency, amount, kind, category_id)
			VALUES ($1, $2, $3, $4, $5, $6::text::numeric, 'category', $7)`,
			b.Alice.Space, uuid.NewV7(), id, account, currency, amount, category)
		return err
	}))
	return id
}

// Spend is a CHF operation of one line in Food, on 2026-02-01.
func (b Book) Spend(account uuid.UUID, a string) entries.OperationInput {
	return entries.OperationInput{ID: uuid.NewV7(), Account: account, Amount: Amount("CHF", a), OperatedOn: Date("2026-02-01"),
		Splits: []entries.SplitInput{{Category: &b.Food, Amount: Amount("CHF", a)}}}
}

func (b Book) Create(who store.Who, in entries.OperationInput) entries.Operation {
	b.T.Helper()
	op, err := b.Entries.CreateOperation(ctx, who, in)
	b.Must(err)
	return op
}

func (b Book) Get(who store.Who, id uuid.UUID) entries.Operation {
	b.T.Helper()
	op, err := b.Entries.GetOperation(ctx, who, id)
	b.Must(err)
	return op
}

func (b Book) Patch(who store.Who, id uuid.UUID, version int, p entries.OperationPatch) entries.Operation {
	b.T.Helper()
	op, err := b.Entries.UpdateOperation(ctx, who, id, version, p)
	b.Must(err)
	return op
}

func (b Book) Move(who store.Who, op entries.Operation, action string) entries.Operation {
	b.T.Helper()
	op, err := b.Entries.Transition(ctx, who, op.ID, op.Version, action)
	b.Must(err)
	return op
}

func (b Book) Balance(who store.Who, account uuid.UUID) string {
	b.T.Helper()
	return Find(b.T, b.AccountList(who), account).Balance.String()
}

func (b Book) SummaryLines(who store.Who) (s []string) {
	b.T.Helper()
	sum, err := b.Entries.Summary(ctx, who, "2026-01-01", "2026-12-31")
	b.Must(err)
	for _, c := range sum.Currencies {
		s = append(s, c.Spent.Currency+" "+c.Spent.String()+" "+c.Received.String())
	}
	return s
}

func (b Book) Rows() (n int) {
	b.T.Helper()
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.change_log WHERE object = 'operation'").Scan(&n))
	return n
}

func January31(a string) entries.StatementInput {
	return entries.StatementInput{To: "2026-01-31", Closing: Amount("CHF", a)}
}

func (b Book) Enter(account uuid.UUID, a, operated, booked string) entries.Operation {
	b.T.Helper()
	in := entries.OperationInput{ID: uuid.NewV7(), Account: account, Amount: Amount("CHF", a)}
	if operated != "" {
		in.OperatedOn = (*terms.Date)(&operated)
	}
	if booked != "" {
		in.BookedOn = (*terms.Date)(&booked)
	}
	o, err := b.Entries.CreateOperation(ctx, b.Alice, in)
	b.Must(err)
	return o
}

func (b Book) Open(account uuid.UUID, in entries.StatementInput) entries.StatementView {
	b.T.Helper()
	v, err := b.Entries.OpenStatement(ctx, b.Alice, account, in)
	b.Must(err)
	return v
}

// OpenedBefore opens a draft on an account of securities as if it had not been one yet, which is how one
// that exists got there.
func (b Book) OpenedBefore(account uuid.UUID, in entries.StatementInput) entries.StatementView {
	b.T.Helper()
	b.SetType(account, "current")
	v := b.Open(account, in)
	b.SetType(account, "invest")
	return v
}

func (b Book) SetType(account uuid.UUID, kind string) {
	b.T.Helper()
	_, err := b.DB.Super.Exec(ctx, "UPDATE talent.account SET type = $2 WHERE id = $1", account, kind)
	b.Must(err)
}

func Money2(currency, a string) *money.Money { m := Amount(currency, a); return &m }

// Chf is a CHF transfer on 2026-02-01, without fee.
func Chf(from, to uuid.UUID, a string) entries.TransferInput {
	return entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from, To: to,
		Sent: Amount("CHF", a), Received: Amount("CHF", a), Date: "2026-02-01"}
}

func (b Book) Transfer(who store.Who, in entries.TransferInput) entries.Transfer {
	b.T.Helper()
	tr, err := b.Entries.CreateTransfer(ctx, who, in)
	b.Must(err)
	return tr
}

// Shape is the lines of an operation as "kind amount [category]".
func (b Book) Shape(op entries.Operation) string {
	var out []string
	for _, l := range op.Splits {
		s := l.Kind + " " + l.Amount.String()
		if l.Category != nil {
			s += map[uuid.UUID]string{b.Food: " food", b.Fees: " fees"}[*l.Category]
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

// OperationCount is how many operations who lists on an account.
func (b Book) OperationCount(who store.Who, account uuid.UUID) int {
	b.T.Helper()
	page, err := b.Entries.ListOperations(ctx, who, entries.ListFilter{Account: &account})
	b.Must(err)
	return page.Count
}
