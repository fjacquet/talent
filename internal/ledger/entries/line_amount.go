package entries

import (
	"context"
	"encoding/json"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// A bank line is evidence and never changes, but for one case: a file that says less than the bank did, the fee
// of a trade of crypto within its value. The line then leaves and comes back with the amount of the bank, the
// same in all else, so that the file is known again.

// LineAmount is what the history keeps of such a line, as object `bank_line`.
type LineAmount struct {
	Operation uuid.UUID   `json:"operation_id"`
	Amount    money.Money `json:"amount"`
}

// ReamountTx runs change, which gives the operation the amount to, while its only bank line is away, and brings
// the line back with that amount. ErrNotFound but for the author of its import: the database hides it from the
// others. The caller must have required edit on the account.
func ReamountTx(ctx context.Context, tx pgx.Tx, seq, undoes int64, action string, operation uuid.UUID, to money.Money, change func() error) error {
	links, err := LinksOfTx(ctx, tx, operation)
	if err != nil {
		return err
	}
	if len(links) != 1 {
		return base.Conflict("invalid_state")
	}
	link := links[0]
	var line json.RawMessage
	var account uuid.UUID
	var was string
	if err := tx.QueryRow(ctx, "SELECT to_jsonb(l), l.account_id, l.amount::text FROM bank_line l WHERE space_id = "+base.CurSpace+" AND id = $1",
		link.Line).Scan(&line, &account, &was); err != nil {
		return err
	}
	before, err := money.Parse(was, to.Currency)
	if err != nil {
		return err
	}
	if err := UnlinkAllTx(ctx, tx, []uuid.UUID{operation}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM bank_line WHERE space_id = "+base.CurSpace+" AND id = $1", link.Line); err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO bank_line SELECT (jsonb_populate_record(NULL::bank_line,
		$1::jsonb || jsonb_build_object('amount', $2::text::numeric))).*`, string(line), to.String()); err != nil {
		return err
	}
	link.Amount = to.String()
	if err := AddLinksTx(ctx, tx, &Operation{ID: operation, Account: account, Amount: to}, []opLink{link}); err != nil {
		return err
	}
	return base.Record(ctx, tx, seq, base.Change{Object: "bank_line", ID: link.Line, Account: account, Action: action, Version: 1,
		Before: LineAmount{operation, before}, After: LineAmount{operation, to}, Undoes: undoes})
}

// ReamountedTx is the line whose amount the action seq of the caller replaced for operation, nil without one.
func ReamountedTx(ctx context.Context, tx pgx.Tx, seq int64, operation uuid.UUID) (*LineAmount, error) {
	var was LineAmount
	err := tx.QueryRow(ctx, "SELECT before FROM change_log WHERE space_id = "+base.CurSpace+" AND seq = $1 AND author = "+base.CurUser+
		" AND object = 'bank_line' AND before->>'operation_id' = $2::text", seq, operation.String()).Scan(&was)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &was, err
}

// Funding is the other side of the transfer that paid the trade whose money is o, or got it: the account of the
// trade is left as it was.
func Funding(o Operation, transfer uuid.UUID) Operation {
	o.ID, o.Version, o.Amount = uuid.NewV7(), 1, o.Amount.Neg()
	o.Payee, o.PayeeID, o.Note, o.Original, o.Trade, o.Transfer, o.StatementID = "", nil, "", nil, nil, nil, nil
	o.Splits = []Split{{ID: uuid.NewV7(), Kind: "transfer", Amount: o.Amount, Transfer: &transfer}}
	o.Status = o.Label()
	return o
}
