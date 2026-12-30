package imports

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/jackc/pgx/v5"
)

// previewLogos sets on each row the logo of the payee that the row would reuse, as resolvePayees picks it.
// It comes after the digest: a logo changes nothing of what an import writes.
func (s *Service) previewLogos(ctx context.Context, tx pgx.Tx, p *Preview) error {
	var wanted []string
	for _, r := range p.Rows {
		if r.Payee != "" {
			wanted = append(wanted, r.Payee)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT p.name, logo.id FROM (`+names.PayeesByName+`) p(name, id, stored)
		JOIN logo ON logo.space_id = `+base.CurSpace+` AND logo.payee_id = p.id`+s.entries.ReadableLogo(), wanted)
	if err != nil {
		return err
	}
	logos := map[string]uuid.UUID{}
	var name string
	var logo uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&name, &logo}, func() error {
		logos[name] = logo
		return nil
	}); err != nil {
		return err
	}
	for i := range p.Rows {
		if logo, ok := logos[p.Rows[i].Payee]; ok {
			p.Rows[i].Logo = &logo
		}
	}
	return nil
}
