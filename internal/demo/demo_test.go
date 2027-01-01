package demo

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
)

func TestFill(t *testing.T) {
	ctx := context.Background()
	// The books stop at today: the ends of a month and of a year are where dates go wrong.
	for _, today := range []string{"2027-01-01", "2028-02-29", "2027-07-31"} {
		t.Run(today, func(t *testing.T) {
			db := testdb.New(t)
			at, err := time.Parse(time.DateOnly, today)
			if err != nil {
				t.Fatal(err)
			}
			now := func() time.Time { return at.Add(12 * time.Hour) }
			signer, err := auth.New(db.Auth, "http://localhost:8080", now)
			if err != nil {
				t.Fatal(err)
			}
			book := ledger.New(db.App, now)

			if _, err := signer.OpenDemo(ctx, uuid.MustParse("01900000-0000-7000-8000-000000000011"), ""); err != auth.ErrNotFound {
				t.Fatalf("entering while there is no demonstration: %v, want %v", err, auth.ErrNotFound)
			}
			signer.Demo = true
			if err := Fill(ctx, signer, book, now()); err != nil {
				t.Fatal(err)
			}
			spaceOf := func(user uuid.UUID) (space uuid.UUID) {
				t.Helper()
				if err := db.Super.QueryRow(ctx, "SELECT space_id FROM talent.membership WHERE user_id = $1", user).Scan(&space); err != nil {
					t.Fatal(err)
				}
				return space
			}
			count := func(user uuid.UUID) (accounts, operations int) {
				t.Helper()
				token, err := signer.OpenDemo(ctx, user, "")
				if err != nil {
					t.Fatal(err)
				}
				sess, err := signer.Authenticate(ctx, token)
				if err != nil {
					t.Fatal(err)
				}
				me, err := signer.Me(ctx, sess.User)
				if err != nil {
					t.Fatal(err)
				}
				who := store.Who{User: user, Space: me.Spaces[0].ID}
				a, err := book.Accounts.ListAccounts(ctx, who)
				if err != nil {
					t.Fatal(err)
				}
				p, err := book.Entries.ListOperations(ctx, who, entries.ListFilter{})
				if err != nil {
					t.Fatal(err)
				}
				return len(a.Accounts), p.Count
			}
			people := signer.DemoPeople()
			alix, first := count(people[0].ID)
			sacha, _ := count(people[1].ID)
			if alix != 6 || sacha != 4 || first < 100 {
				t.Errorf("Alix has %d accounts and %d operations, Sacha %d accounts; want 6, 100 or more, and 4", alix, first, sacha)
			}
			series, err := book.Plan.Schedules(ctx, store.Who{User: people[0].ID, Space: spaceOf(people[0].ID)}, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(series) != 2 {
				t.Errorf("%d series, want the rent and a salary", len(series))
			}
			// Both see the budget of the shared account, and Alix a goal.
			space := func(user uuid.UUID) store.Who { return store.Who{User: user, Space: spaceOf(user)} }
			for _, p := range people {
				budgets, err := book.Budgets.Budgets(ctx, space(p.ID), "")
				if err != nil {
					t.Fatal(err)
				}
				if len(budgets) != 1 || len(budgets[0].Lines) < 3 {
					t.Errorf("budgets of %s = %+v", p.Name, budgets)
				}
			}
			goalBook, err := book.Budgets.GoalBook(ctx, space(people[0].ID))
			if err != nil {
				t.Fatal(err)
			}
			goals := goalBook.Goals
			if len(goals) != 2 || goals[0].Monthly == nil || goals[1].Monthly == nil {
				t.Errorf("goals = %+v", goals)
			}
			// The next start changes nothing.
			if err := Fill(ctx, signer, book, now()); err != nil {
				t.Fatal(err)
			}
			if _, again := count(people[0].ID); again != first {
				t.Errorf("%d operations after a second start, want %d", again, first)
			}

			// Whoever registers on the same server is not part of the demonstration.
			real := uuid.NewV7()
			if _, err := db.Super.Exec(ctx, "INSERT INTO talent.app_user (id, name) VALUES ($1, 'Real')", real); err != nil {
				t.Fatal(err)
			}
			if _, err := signer.OpenDemo(ctx, real, ""); err != auth.ErrNotFound {
				t.Errorf("entering as someone real: %v, want %v", err, auth.ErrNotFound)
			}
		})
	}
}

// Deleted in a demonstration, the family is whole again at the next start.
func TestFillAfterDeletion(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	signer, err := auth.New(db.Auth, "http://localhost:8080", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	book := ledger.New(db.App, time.Now)
	signer.Demo = true
	if err := Fill(ctx, signer, book, time.Now()); err != nil {
		t.Fatal(err)
	}
	rows := func() (n int) {
		t.Helper()
		err := db.Super.QueryRow(ctx, `SELECT (SELECT count(*) FROM talent.operation) + (SELECT count(*) FROM talent.account)
			+ (SELECT count(*) FROM talent.membership) + (SELECT count(*) FROM talent.category)`).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	whole := rows()
	// Still within the 30 days, then after them with and without the purge having run.
	for _, ago := range []string{"1 hour", "800 hours"} {
		if _, err := db.Super.Exec(ctx, "UPDATE talent.space SET deleted_at = now() - $1::interval", ago); err != nil {
			t.Fatal(err)
		}
		if err := Fill(ctx, signer, book, time.Now()); err != nil {
			t.Fatalf("start after a deletion %s ago: %v", ago, err)
		}
		var deleted int
		if err := db.Super.QueryRow(ctx, "SELECT count(*) FROM talent.space WHERE deleted_at IS NOT NULL").Scan(&deleted); err != nil {
			t.Fatal(err)
		}
		if got := rows(); deleted != 0 || got != whole {
			t.Errorf("after a deletion %s ago: %d rows, want %d; %d deleted", ago, got, whole, deleted)
		}
	}
}

// Erased while the server runs, the people of the demonstration are refused until the next start.
func TestEnteringAnErasedDemonstration(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	signer, err := auth.New(db.Auth, "http://localhost:8080", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	signer.Demo = true
	if err := Fill(ctx, signer, ledger.New(db.App, time.Now), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Super.Exec(ctx, "UPDATE talent.space SET deleted_at = now() - interval '800 hours'"); err != nil {
		t.Fatal(err)
	}
	if _, err := signer.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := signer.OpenDemo(ctx, signer.DemoPeople()[0].ID, ""); err != auth.ErrNotFound {
		t.Errorf("entering after the erasure: %v, want %v", err, auth.ErrNotFound)
	}
}

// On a server with real families, the night erases what visitors did and nothing of anybody else.
func TestReset(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	signer, err := auth.New(db.Auth, "https://talent.example.org", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	book := ledger.New(db.App, time.Now)
	signer.Demo = true
	other := uuid.NewV7()
	if _, err := db.Super.Exec(ctx, "INSERT INTO talent.space (id, name, timezone) VALUES ($1, 'Real', 'Europe/Zurich')", other); err != nil {
		t.Fatal(err)
	}
	// The first time there is nothing to erase.
	if err := Reset(ctx, signer, book, time.Now()); err != nil {
		t.Fatal(err)
	}
	alix := signer.DemoPeople()[0].ID
	token, err := signer.OpenDemo(ctx, alix, "")
	if err != nil {
		t.Fatal(err)
	}
	count := func(sql string) (n int) {
		t.Helper()
		if err := db.Super.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const operations = "SELECT count(*) FROM talent.operation"
	whole := count(operations)
	if _, err := db.Super.Exec(ctx, "UPDATE talent.app_user SET name = 'Changed' WHERE id = $1", alix); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Super.Exec(ctx, "UPDATE talent.account SET name = 'Changed'"); err != nil {
		t.Fatal(err)
	}
	if err := Reset(ctx, signer, book, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := count(operations); got != whole {
		t.Errorf("%d operations after the night, want %d", got, whole)
	}
	if n := count("SELECT (SELECT count(*) FROM talent.account WHERE name = 'Changed') + (SELECT count(*) FROM talent.app_user WHERE name = 'Changed')"); n != 0 {
		t.Errorf("%d changes of visitors are still there", n)
	}
	if n := count("SELECT count(*) FROM talent.space WHERE name = 'Real' AND deleted_at IS NULL"); n != 1 {
		t.Error("the real family was touched")
	}
	if _, err := signer.Authenticate(ctx, token); err != auth.ErrNoSession {
		t.Errorf("a session from before the night: %v, want %v", err, auth.ErrNoSession)
	}

	token, err = signer.OpenDemo(ctx, alix, "")
	if err != nil {
		t.Fatal(err)
	}
	signer.Demo = false
	if _, err := signer.Authenticate(ctx, token); err != auth.ErrNoSession {
		t.Errorf("a session once the demonstration is off: %v, want %v", err, auth.ErrNoSession)
	}
}
