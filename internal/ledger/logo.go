package ledger

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Logos are no part of the books: they are written without next_seq and leave no history.

// LogoOf names what carries a logo.
type LogoOf string

// The two things that have a logo.
const (
	AccountLogo LogoOf = "account_id"
	PayeeLogo   LogoOf = "payee_id"
)

// seenPayee says again in SQL which payees row-level security shows.
const seenPayee = "SELECT id FROM payee WHERE space_id = " + curSpace + " AND (shared OR owner_id = " + curUser + ")"

// ownName leaves out the payees that were merged into another: they are only names of it now.
const ownName = " AND merged_into IS NULL"

// mayChangeLogo asks what a change of the name asks: holder for an account, sight for a payee.
func (s *Service) mayChangeLogo(ctx context.Context, tx pgx.Tx, of LogoOf, id uuid.UUID) error {
	sql := "SELECT EXISTS (SELECT FROM account WHERE space_id = " + curSpace + " AND id = $1)"
	if of == AccountLogo {
		if err := s.require(ctx, tx, id, LevelHolder); err != nil {
			return err
		}
	} else {
		sql = "SELECT EXISTS (SELECT FROM payee WHERE space_id = " + curSpace + " AND id = $1" + ownName + ")"
		if !s.SkipAccessChecks {
			sql = "SELECT $1 IN (" + seenPayee + ownName + ")"
		}
	}
	var seen bool
	if err := tx.QueryRow(ctx, sql, id).Scan(&seen); err != nil {
		return err
	}
	if !seen {
		return ErrNotFound
	}
	return nil
}

// MayChangeLogo is asked before the work of finding or drawing an image; SetLogo asks again.
func (s *Service) MayChangeLogo(ctx context.Context, who store.Who, of LogoOf, id uuid.UUID) error {
	return s.read(ctx, who, func(tx pgx.Tx) error { return s.mayChangeLogo(ctx, tx, of, id) })
}

// SetLogo puts image, a PNG, in the place of the logo there may be, and gives its new id.
func (s *Service) SetLogo(ctx context.Context, who store.Who, of LogoOf, id uuid.UUID, site string, image []byte) (uuid.UUID, error) {
	logo := uuid.NewV7()
	err := translate(s.db.Write(ctx, who, func(tx pgx.Tx) error {
		if err := s.mayChangeLogo(ctx, tx, of, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO logo (space_id, id, "+string(of)+", site, image) VALUES ("+curSpace+
			", $1, $2, nullif($3, ''), $4) ON CONFLICT (space_id, "+string(of)+
			") DO UPDATE SET id = excluded.id, site = excluded.site, image = excluded.image", logo, id, site, image)
		return err
	}))
	return logo, err
}

// DeleteLogo removes the logo, if there is one.
func (s *Service) DeleteLogo(ctx context.Context, who store.Who, of LogoOf, id uuid.UUID) error {
	return translate(s.db.Write(ctx, who, func(tx pgx.Tx) error {
		if err := s.mayChangeLogo(ctx, tx, of, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "DELETE FROM logo WHERE space_id = "+curSpace+" AND "+string(of)+" = $1", id)
		return err
	}))
}

// readableLogo says again in SQL who reads a logo: who sees what carries it.
func (s *Service) readableLogo() string {
	if s.SkipAccessChecks {
		return ""
	}
	// The payee of that logo alone, by its key: a list of all those seen calls is_member for each of them.
	// Every query that takes this names the table logo.
	return " AND (account_id IN (SELECT account_id FROM account_access WHERE space_id = " + curSpace +
		" AND user_id = " + curUser + ") OR EXISTS (SELECT FROM payee p WHERE p.space_id = logo.space_id" +
		" AND p.id = logo.payee_id AND (p.shared OR p.owner_id = " + curUser + ")))"
}

// Logo gives the image of a logo.
func (s *Service) Logo(ctx context.Context, who store.Who, id uuid.UUID) (image []byte, err error) {
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "SELECT image FROM logo WHERE space_id = "+curSpace+" AND id = $1"+s.readableLogo(), id).Scan(&image)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return image, err
}

// payeeLogos sets the logo beside the payee of each operation, as the caller may see it.
func (s *Service) payeeLogos(ctx context.Context, tx pgx.Tx, ops []*Operation) error {
	var ids []uuid.UUID
	for _, o := range ops {
		o.Logo = nil
		if o.PayeeID != nil {
			ids = append(ids, *o.PayeeID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, "SELECT payee_id, id FROM logo WHERE space_id = "+curSpace+" AND payee_id = ANY($1)"+
		s.readableLogo(), ids)
	if err != nil {
		return err
	}
	logos := map[uuid.UUID]uuid.UUID{}
	var payee, logo uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&payee, &logo}, func() error {
		logos[payee] = logo
		return nil
	}); err != nil {
		return err
	}
	for _, o := range ops {
		if o.PayeeID != nil {
			if logo, ok := logos[*o.PayeeID]; ok {
				o.Logo = &logo
			}
		}
	}
	return nil
}

// previewLogos sets on each row the logo of the payee that the row would reuse, as resolvePayees picks it.
// It comes after the digest: a logo changes nothing of what an import writes.
func (s *Service) previewLogos(ctx context.Context, tx pgx.Tx, p *Preview) error {
	var names []string
	for _, r := range p.Rows {
		if r.Payee != "" {
			names = append(names, r.Payee)
		}
	}
	if len(names) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT p.name, logo.id FROM (`+payeesByName+`) p(name, id, stored)
		JOIN logo ON logo.space_id = `+curSpace+` AND logo.payee_id = p.id`+s.readableLogo(), names)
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
