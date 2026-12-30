package accounts

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5"
)

// PositionsAllowTx refuses a change of an account that its movements forbid: another type while it has
// holdings, an opening after one of them.
func PositionsAllowTx(ctx context.Context, tx pgx.Tx, account uuid.UUID, p AccountPatch) error {
	var holdings, early bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM holding WHERE space_id = "+base.CurSpace+" AND account_id = $1),"+
		" EXISTS (SELECT FROM trade WHERE space_id = "+base.CurSpace+" AND account_id = $1 AND day < $2::text::date)",
		account, p.OpeningDate).Scan(&holdings, &early); err != nil {
		return err
	}
	switch {
	case holdings && p.Type != nil && *p.Type != "invest":
		return base.Conflict("has_positions")
	case early:
		return &terms.ErrRule{Code: "before_opening"}
	}
	return nil
}
