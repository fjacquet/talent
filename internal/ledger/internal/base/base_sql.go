package base

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5"
)

// Fold is text without case nor accents. unaccent rather than an ICU collation: it also takes "œ" for
// "oe", and a search by position needs no escaping of wildcards. Fast enough at 100 000 operations.
func Fold(sql string) string {
	return "lower(public.unaccent('public.unaccent'::regdictionary, " + sql + "))"
}

// Readable says again in SQL what row-level security does: the operations of alias on the accounts
// the caller reads.
func (s *DB) Readable(alias string) string {
	if s.set.SkipAccessChecks {
		return ""
	}
	return " AND " + alias + ".account_id IN (SELECT account_id FROM account_access WHERE space_id = " + CurSpace +
		" AND user_id = " + CurUser + " AND level >= 2)"
}

// Counted is a FROM clause (account a, access x, view v). It keeps the accounts at level 1 (balance only) too:
// follow it with WHERE a.space_id = CurSpace, and add AtRead() wherever operations are counted.
const Counted = ` FROM account a
	JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = ` + CurUser + `
	LEFT JOIN account_view v ON v.space_id = a.space_id AND v.account_id = a.id AND v.user_id = ` + CurUser

// AtRead keeps those of Counted that the caller reads: its x is the one of Counted. It is an AND condition, to
// append after that WHERE.
func (s *DB) AtRead() string {
	if s.set.SkipAccessChecks {
		return ""
	}
	return " AND x.level >= 2"
}

// Clone keeps an id that the next row would overwrite.
func Clone(id *uuid.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	c := *id
	return &c
}

// One runs a statement that must touch a row: one that row-level security leaves untouched is a refusal.
func One(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	tag, err := tx.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() != 1 {
		return terms.ErrNotFound
	}
	return err
}

// AccountCurrency is the currency of an account, ErrNotFound without one.
func AccountCurrency(ctx context.Context, tx pgx.Tx, account uuid.UUID) (currency string, err error) {
	err = tx.QueryRow(ctx, "SELECT currency FROM account WHERE space_id = "+CurSpace+" AND id = $1", account).Scan(&currency)
	if errors.Is(err, pgx.ErrNoRows) {
		err = terms.ErrNotFound
	}
	return currency, err
}
