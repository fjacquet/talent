package ledgertest

import (
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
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
func (b Book) Spend(account uuid.UUID, a string) ledger.OperationInput {
	return ledger.OperationInput{ID: uuid.NewV7(), Account: account, Amount: Amount("CHF", a), OperatedOn: Date("2026-02-01"),
		Splits: []ledger.SplitInput{{Category: &b.Food, Amount: Amount("CHF", a)}}}
}

func (b Book) Create(who store.Who, in ledger.OperationInput) ledger.Operation {
	b.T.Helper()
	op, err := b.CreateOperation(ctx, who, in)
	b.Must(err)
	return op
}

func (b Book) Get(who store.Who, id uuid.UUID) ledger.Operation {
	b.T.Helper()
	op, err := b.GetOperation(ctx, who, id)
	b.Must(err)
	return op
}

func (b Book) Patch(who store.Who, id uuid.UUID, version int, p ledger.OperationPatch) ledger.Operation {
	b.T.Helper()
	op, err := b.UpdateOperation(ctx, who, id, version, p)
	b.Must(err)
	return op
}

func (b Book) Move(who store.Who, op ledger.Operation, action string) ledger.Operation {
	b.T.Helper()
	op, err := b.Transition(ctx, who, op.ID, op.Version, action)
	b.Must(err)
	return op
}

func (b Book) Balance(who store.Who, account uuid.UUID) string {
	b.T.Helper()
	return Find(b.T, b.Accounts(who), account).Balance.String()
}

func (b Book) SummaryLines(who store.Who) (s []string) {
	b.T.Helper()
	sum, err := b.Summary(ctx, who, "2026-01-01", "2026-12-31")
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

func January31(a string) ledger.StatementInput {
	return ledger.StatementInput{To: "2026-01-31", Closing: Amount("CHF", a)}
}

func (b Book) Enter(account uuid.UUID, a, operated, booked string) ledger.Operation {
	b.T.Helper()
	in := ledger.OperationInput{ID: uuid.NewV7(), Account: account, Amount: Amount("CHF", a)}
	if operated != "" {
		in.OperatedOn = (*ledger.Date)(&operated)
	}
	if booked != "" {
		in.BookedOn = (*ledger.Date)(&booked)
	}
	o, err := b.CreateOperation(ctx, b.Alice, in)
	b.Must(err)
	return o
}

func (b Book) Open(account uuid.UUID, in ledger.StatementInput) ledger.StatementView {
	b.T.Helper()
	v, err := b.OpenStatement(ctx, b.Alice, account, in)
	b.Must(err)
	return v
}

// OpenedBefore opens a draft on an account of securities as if it had not been one yet, which is how one
// that exists got there.
func (b Book) OpenedBefore(account uuid.UUID, in ledger.StatementInput) ledger.StatementView {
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
func Chf(from, to uuid.UUID, a string) ledger.TransferInput {
	return ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from, To: to,
		Sent: Amount("CHF", a), Received: Amount("CHF", a), Date: "2026-02-01"}
}

func (b Book) Transfer(who store.Who, in ledger.TransferInput) ledger.Transfer {
	b.T.Helper()
	tr, err := b.CreateTransfer(ctx, who, in)
	b.Must(err)
	return tr
}

// Shape is the lines of an operation as "kind amount [category]".
func (b Book) Shape(op ledger.Operation) string {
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
