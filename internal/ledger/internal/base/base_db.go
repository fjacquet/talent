// Package base is what the domains of the ledger share below them: the access to the books and its
// checks of rights, the history, the sums and the SQL they all say.
package base

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Settings are those that every domain shares.
type Settings struct {
	// SkipAccessChecks is for tests only: it switches the Go checks of rights off, to prove that
	// the database alone refuses. Never set it in the server.
	SkipAccessChecks bool
}

// DB is the books as the domains reach them: on the talent_app pool, always on behalf of someone.
// Never embed it: whoever reaches the service would then write the books.
type DB struct {
	store *store.Store
	now   func() time.Time
	set   *Settings
}

// New returns the access on the talent_app pool.
func New(db *store.Store, now func() time.Time, set *Settings) *DB {
	return &DB{store: db, now: now, set: set}
}

// SkipAccessChecks reports the setting that the domains share, for tests only.
func (s *DB) SkipAccessChecks() bool { return s.set.SkipAccessChecks }

// Now is the clock of the service.
func (s *DB) Now() time.Time { return s.now() }

// Write is the only way to change the ledger with a history; WriteUnnumbered is for the restore of an
// export, logos, sites and quotes, and nothing new takes it. next_seq comes first: it locks the space,
// so that the changes of a space happen one at a time and their numbers follow. All the history of fn
// takes seq.
func (s *DB) Write(ctx context.Context, who store.Who, fn func(tx pgx.Tx, seq int64) error) error {
	return Translate(s.store.Write(ctx, who, func(tx pgx.Tx) error {
		var seq *int64
		if err := tx.QueryRow(ctx, "SELECT next_seq()").Scan(&seq); err != nil {
			return err
		}
		if seq == nil { // not a member
			return terms.ErrNotFound
		}
		return fn(tx, *seq)
	}))
}

// WriteUnnumbered writes without next_seq, so with no lock on the space and no number for a history:
// the caller answers for both (the restore of an export, logos, sites, quotes). The refusal of the
// database comes as it is.
func (s *DB) WriteUnnumbered(ctx context.Context, who store.Who, fn func(pgx.Tx) error) error {
	return s.store.Write(ctx, who, fn)
}

// Read reads on behalf of who.
func (s *DB) Read(ctx context.Context, who store.Who, fn func(pgx.Tx) error) error {
	return Translate(s.store.Read(ctx, who, fn))
}

// ReadUntranslated is Read with the refusal of the database as it comes.
func (s *DB) ReadUntranslated(ctx context.Context, who store.Who, fn func(pgx.Tx) error) error {
	return s.store.Read(ctx, who, fn)
}

// The settings of the transaction, for the statements that name the caller.
const (
	CurSpace = "current_setting('app.space_id')::uuid"
	CurUser  = "current_setting('app.user_id')::uuid"
)

// Require answers ErrNotFound for an account the caller may not know of, and ErrForbidden for one
// they see without the level min. The database refuses the same things on its own.
func (s *DB) Require(ctx context.Context, tx pgx.Tx, account uuid.UUID, min int) error {
	if s.set.SkipAccessChecks {
		return nil
	}
	var level int
	err := tx.QueryRow(ctx, "SELECT level FROM account_access WHERE space_id = "+CurSpace+
		" AND account_id = $1 AND user_id = "+CurUser, account).Scan(&level)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return terms.ErrNotFound
	case err != nil:
		return err
	case level < min:
		return terms.ErrForbidden
	}
	return nil
}
