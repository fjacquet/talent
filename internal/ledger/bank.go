package ledger

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// BankText is what the bank said of an operation that a line of its statement is linked to. The file and
// its day are for the person who imported it alone: an import is private to its author.
type BankText struct {
	Text     string `json:"text"`
	FileName string `json:"file_name,omitempty"`
	Date     Date   `json:"date,omitempty"`
	// Left is what no line accounts for; Lines are those linked, oldest first.
	Left  money.Money  `json:"left"`
	Lines []LinkedLine `json:"lines"`
}

// LinkedLine is a bank line on an operation, with the part of it that is on that operation.
type LinkedLine struct {
	ID     uuid.UUID   `json:"id"`
	Date   Date        `json:"date"`
	Amount money.Money `json:"amount"`
	Text   string      `json:"text"`
}

// bankText is what the lines linked to the operation say, the first of them above all, or nil.
func bankText(ctx context.Context, tx pgx.Tx, o Operation) (*BankText, error) {
	operation := o.ID
	var out BankText
	err := tx.QueryRow(ctx, `SELECT l.text, coalesce(i.file_name, ''), coalesce(i.done_at::date::text, '')
		FROM allocation a
		JOIN bank_line l ON l.space_id = a.space_id AND l.id = a.line_id
		LEFT JOIN import i ON i.space_id = l.space_id AND i.id = l.import_id
		WHERE a.space_id = `+curSpace+` AND a.operation_id = $1
		ORDER BY a.at, a.line_id LIMIT 1`, operation).Scan(&out.Text, &out.FileName, &out.Date)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT l.id, coalesce(l.booked_on, l.operated_on, l.value_on)::text, a.amount::text, l.text
		FROM allocation a JOIN bank_line l ON l.space_id = a.space_id AND l.id = a.line_id
		WHERE a.space_id = `+curSpace+` AND a.operation_id = $1 ORDER BY 2, l.id`, operation)
	if err != nil {
		return nil, err
	}
	out.Left = o.Amount
	var line LinkedLine
	var amount string
	_, err = pgx.ForEachRow(rows, []any{&line.ID, &line.Date, &amount, &line.Text}, func() (err error) {
		if line.Amount, err = money.Parse(amount, o.Amount.Currency); err != nil {
			return err
		}
		out.Lines = append(out.Lines, line)
		out.Left, err = out.Left.Add(line.Amount.Neg())
		return err
	})
	return &out, err
}
