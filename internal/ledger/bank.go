package ledger

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// BankText is what the bank said of an operation that a line of its statement is linked to. The file and
// its day are for the person who imported it alone: an import is private to its author.
type BankText struct {
	Text     string `json:"text"`
	FileName string `json:"file_name,omitempty"`
	Date     Date   `json:"date,omitempty"`
}

// bankText is that of the first line linked to the operation, or nil.
func bankText(ctx context.Context, tx pgx.Tx, operation uuid.UUID) (*BankText, error) {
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
	return &out, err
}
