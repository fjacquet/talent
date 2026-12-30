package ledger

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// fold is text without case nor accents. unaccent rather than an ICU collation: it also takes "œ" for
// "oe", and a search by position needs no escaping of wildcards. Fast enough at 100 000 operations.
func fold(sql string) string {
	return "lower(public.unaccent('public.unaccent'::regdictionary, " + sql + "))"
}

// readable says again in SQL what row-level security does: the operations of alias on the accounts
// the caller reads.
func (s *Service) readable(alias string) string {
	if s.SkipAccessChecks {
		return ""
	}
	return " AND " + alias + ".account_id IN (SELECT account_id FROM account_access WHERE space_id = " + curSpace +
		" AND user_id = " + curUser + " AND level >= 2)"
}

// atRead keeps those of counted that the caller reads.
func (s *Service) atRead() string {
	if s.SkipAccessChecks {
		return ""
	}
	return " AND x.level >= 2"
}

// clone keeps an id that the next row would overwrite.
func clone(id *uuid.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	c := *id
	return &c
}

// one runs a statement that must touch a row: one that row-level security leaves untouched is a refusal.
func one(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	tag, err := tx.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return err
}

func accountCurrency(ctx context.Context, tx pgx.Tx, account uuid.UUID) (currency string, err error) {
	err = tx.QueryRow(ctx, "SELECT currency FROM account WHERE space_id = "+curSpace+" AND id = $1", account).Scan(&currency)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return currency, err
}
