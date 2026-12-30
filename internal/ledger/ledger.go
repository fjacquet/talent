// Package ledger holds the books of a space: accounts, rights, categories and their history.
package ledger

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/label"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Levels of a right on an account, as account_access stores them (droits.md).
const (
	LevelNone = iota
	LevelBalance
	LevelRead
	LevelEdit
	LevelHolder
)

var levelNames = [...]string{"none", "balance", "read", "edit", "holder"}

// ParseLevel reads the name the API gives a level.
func ParseLevel(name string) (int, bool) {
	for level, n := range levelNames {
		if n == name {
			return level, true
		}
	}
	return 0, false
}

// Service writes and reads on the talent_app pool, always on behalf of someone.
type Service struct {
	// SkipAccessChecks is for tests only: it switches the Go checks of rights off, to prove that
	// the database alone refuses. Never set it in the server.
	SkipAccessChecks bool
	// CopyLimit is the most operations in a copy; 0 means 20 000. Smaller in tests.
	CopyLimit int
	// Quotes is where the closes of what is held come from; nil asks nothing outside. Log gets what fails
	// in the background, never a symbol.
	Quotes quotes.Source
	Log    *slog.Logger

	quoting atomic.Bool
	asking  sync.WaitGroup
	// choosing holds who has a run of ChooseQuotes; tried, the day a holding was last searched.
	choosing, tried sync.Map

	markets markets
	indices []index

	db        *store.Store
	now       func() time.Time
	starting  []startingCategory
	merchants []merchant
	// Suggests says that an AI service is set: previews then say how many merchants it could be asked about.
	Suggests bool
}

// New returns the service on the talent_app pool.
func New(db *store.Store, now func() time.Time) *Service {
	s := &Service{db: db, now: now}
	if err := s.UseCategories(defaultCategories); err != nil {
		panic(err) // the file is part of the program, and a test reads it
	}
	if err := s.UseMerchants(defaultMerchants); err != nil {
		panic(err) // the same
	}
	var err error
	if s.indices, err = readIndices(defaultIndices); err != nil {
		panic(err) // the same
	}
	return s
}

// write is the only way to change the ledger. next_seq comes first: it locks the space, so that the
// changes of a space happen one at a time and their numbers follow. All the history of fn takes seq.
func (s *Service) write(ctx context.Context, who store.Who, fn func(tx pgx.Tx, seq int64) error) error {
	return translate(s.db.Write(ctx, who, func(tx pgx.Tx) error {
		var seq *int64
		if err := tx.QueryRow(ctx, "SELECT next_seq()").Scan(&seq); err != nil {
			return err
		}
		if seq == nil { // not a member
			return ErrNotFound
		}
		return fn(tx, *seq)
	}))
}

func (s *Service) read(ctx context.Context, who store.Who, fn func(pgx.Tx) error) error {
	return translate(s.db.Read(ctx, who, fn))
}

// The settings of the transaction, for the statements that name the caller.
const (
	curSpace = "current_setting('app.space_id')::uuid"
	curUser  = "current_setting('app.user_id')::uuid"
)

// require answers ErrNotFound for an account the caller may not know of, and ErrForbidden for one
// they see without the level min. The database refuses the same things on its own.
func (s *Service) require(ctx context.Context, tx pgx.Tx, account uuid.UUID, min int) error {
	if s.SkipAccessChecks {
		return nil
	}
	var level int
	err := tx.QueryRow(ctx, "SELECT level FROM account_access WHERE space_id = "+curSpace+
		" AND account_id = $1 AND user_id = "+curUser, account).Scan(&level)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case level < min:
		return ErrForbidden
	}
	return nil
}

func cleanName(s, field string) (string, error) {
	s, ok := label.Clean(s)
	if !ok {
		return "", invalid(field)
	}
	return s, nil
}
