package accounts

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/label"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// requireAdmin refuses who does not administer the space. The database refuses the same on its own.
func (s *Service) requireAdmin(ctx context.Context, tx pgx.Tx) error {
	if s.db.SkipAccessChecks() {
		return nil
	}
	var admin bool
	if err := tx.QueryRow(ctx, "SELECT is_admin()").Scan(&admin); err != nil {
		return err
	}
	if !admin {
		return terms.ErrNotAdmin
	}
	return nil
}

// RemoveMember takes user out of the space: an administrator removes anyone, anyone leaves.
// The refusal for a sole holder says neither which accounts nor how many.
// The API asks for a recent verification first.
func (s *Service) RemoveMember(ctx context.Context, who store.Who, user uuid.UUID) error {
	err := s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if user != who.User {
			if err := s.requireAdmin(ctx, tx); err != nil {
				return err
			}
		}
		// The triggers of the database remove the rights and keep the history.
		tag, err := tx.Exec(ctx, "DELETE FROM membership WHERE space_id = "+base.CurSpace+" AND user_id = $1", user)
		if err == nil && tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		return err
	})
	var refused *terms.ErrConflict
	if errors.As(err, &refused) && refused.Code == "last_holder" {
		return base.Conflict("member_holds_accounts")
	}
	return err
}

// DeleteSpace makes the family unreachable for everyone, for an administrator who typed its name. It is
// erased 30 days later (auth.Service.Purge); until then the operator may take it back.
// The API asks for a recent verification first.
func (s *Service) DeleteSpace(ctx context.Context, who store.Who, name string) error {
	name, _ = label.Clean(name)
	// write locks the space: what is being written there is finished first.
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if err := s.requireAdmin(ctx, tx); err != nil {
			return err
		}
		var real string
		err := tx.QueryRow(ctx, "SELECT name FROM space WHERE id = "+base.CurSpace).Scan(&real)
		if errors.Is(err, pgx.ErrNoRows) {
			return terms.ErrNotFound
		}
		if err != nil {
			return err
		}
		if name != real {
			return &terms.ErrRule{Code: "name_mismatch", Field: "name"}
		}
		var done bool
		if err := tx.QueryRow(ctx, "SELECT delete_space()").Scan(&done); err != nil {
			return err
		}
		if !done {
			return terms.ErrNotAdmin
		}
		return nil
	})
}

// SetRole names an administrator, or lets the caller stop being one.
// The API asks for a recent verification first.
func (s *Service) SetRole(ctx context.Context, who store.Who, user uuid.UUID, role string) error {
	if role != "admin" && role != "member" {
		return base.Invalid("role")
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if err := s.requireAdmin(ctx, tx); err != nil {
			return err
		}
		if role == "member" && user != who.User && !s.db.SkipAccessChecks() {
			return terms.ErrForbidden
		}
		tag, err := tx.Exec(ctx, "UPDATE membership SET role = $2 WHERE space_id = "+base.CurSpace+" AND user_id = $1", user, role)
		if err == nil && tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		return err
	})
}
