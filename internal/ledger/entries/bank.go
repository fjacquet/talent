package entries

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// BankText is what the bank said of an operation that a line of its statement is linked to. The file and
// its day are for the person who imported it alone: an import is private to its author.
type BankText struct {
	Text     string     `json:"text"`
	FileName string     `json:"file_name,omitempty"`
	Date     terms.Date `json:"date,omitempty"`
	// Left is what no line accounts for; Lines are those linked, oldest first.
	Left  money.Money  `json:"left"`
	Lines []LinkedLine `json:"lines"`
}

// LinkedLine is a bank line on an operation: Amount is the part of it that is on that operation,
// Total what the whole line says.
type LinkedLine struct {
	ID     uuid.UUID   `json:"id"`
	Date   terms.Date  `json:"date"`
	Amount money.Money `json:"amount"`
	Total  money.Money `json:"total"`
	Text   string      `json:"text"`
}

// bankSaid is the text of a bank line, after the name that the file gives apart when the text lacks it.
const bankSaid = `CASE WHEN strpos(regexp_replace(lower(l.text), '\s+', ' ', 'g'), lower(coalesce(l.payee, ''))) > 0 THEN l.text ELSE l.payee || ' · ' || l.text END`

// bankText is what the lines linked to the operation say, the first of them above all, or nil.
func bankText(ctx context.Context, tx pgx.Tx, o Operation) (*BankText, error) {
	operation := o.ID
	var out BankText
	err := tx.QueryRow(ctx, `SELECT `+bankSaid+`, coalesce(i.file_name, ''), coalesce(i.done_at::date::text, '')
		FROM allocation a
		JOIN bank_line l ON l.space_id = a.space_id AND l.id = a.line_id
		LEFT JOIN import i ON i.space_id = l.space_id AND i.id = l.import_id
		WHERE a.space_id = `+base.CurSpace+` AND a.operation_id = $1
		ORDER BY a.at, a.line_id LIMIT 1`, operation).Scan(&out.Text, &out.FileName, &out.Date)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines, err := linkedLines(ctx, tx, []uuid.UUID{operation}, o.Amount.Currency)
	if err != nil {
		return nil, err
	}
	out.Lines, out.Left = lines[operation], o.Amount
	for _, line := range out.Lines {
		if out.Left, err = out.Left.Add(line.Amount.Neg()); err != nil {
			return nil, err
		}
	}
	return &out, nil
}

// linkedLines are the bank lines on each of the operations, which all hold the currency, oldest first.
func linkedLines(ctx context.Context, tx pgx.Tx, operations []uuid.UUID, currency string) (map[uuid.UUID][]LinkedLine, error) {
	rows, err := tx.Query(ctx, `SELECT a.operation_id, l.id, coalesce(l.booked_on, l.operated_on, l.value_on)::text, a.amount::text, l.amount::text, `+bankSaid+`
		FROM allocation a JOIN bank_line l ON l.space_id = a.space_id AND l.id = a.line_id
		WHERE a.space_id = `+base.CurSpace+` AND a.operation_id = ANY($1) ORDER BY 3, l.id`, operations)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]LinkedLine{}
	var operation uuid.UUID
	var line LinkedLine
	var amount, total string
	_, err = pgx.ForEachRow(rows, []any{&operation, &line.ID, &line.Date, &amount, &total, &line.Text}, func() error {
		var err1, err2 error
		line.Amount, err1 = money.Parse(amount, currency)
		line.Total, err2 = money.Parse(total, currency)
		out[operation] = append(out[operation], line)
		return errors.Join(err1, err2)
	})
	return out, err
}
