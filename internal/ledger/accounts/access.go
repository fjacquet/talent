package accounts

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Right is the level of one person on an account.
type Right struct {
	User  uuid.UUID `json:"user_id"`
	Level string    `json:"level"`
}

// Access lists who has which right on an account, for its holders.
func (s *Service) Access(ctx context.Context, who store.Who, account uuid.UUID) (list []Right, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelHolder); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT user_id, level FROM account_access WHERE space_id = "+base.CurSpace+
			" AND account_id = $1 ORDER BY level DESC, user_id", account)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (r Right, err error) {
			var level int
			err = row.Scan(&r.User, &level)
			r.Level = terms.LevelNames[level]
			return r, err
		})
		// An account has a holder: nothing to show means there is nothing to see.
		if err == nil && len(list) == 0 {
			return terms.ErrNotFound
		}
		return err
	})
	return list, err
}

// SharePreview counts the caller's private payees that sharing the account would make common.
func (s *Service) SharePreview(ctx context.Context, who store.Who, account uuid.UUID) (payees int, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelHolder); err != nil {
			return err
		}
		// A name and the one it was merged into are one payee. A series names one too.
		err := tx.QueryRow(ctx, `SELECT count(DISTINCT coalesce(p.merged_into, p.id)) FROM account a
			LEFT JOIN (SELECT space_id, account_id, payee_id FROM operation UNION ALL
			  SELECT space_id, account_id, (template ->> 'payee_id')::uuid FROM schedule) o
			  ON o.space_id = a.space_id AND o.account_id = a.id
			LEFT JOIN payee p ON p.space_id = o.space_id AND p.id = o.payee_id AND NOT p.shared AND p.owner_id = `+base.CurUser+`
			WHERE a.space_id = `+base.CurSpace+` AND a.id = $1 GROUP BY a.id`, account).Scan(&payees)
		if errors.Is(err, pgx.ErrNoRows) {
			return terms.ErrNotFound
		}
		return err
	})
	return payees, err
}

// SetAccess gives a member of the space the level on an account, or removes it with LevelNone.
// The API asks for a recent verification first.
func (s *Service) SetAccess(ctx context.Context, who store.Who, account, user uuid.UUID, level int) error {
	if level < terms.LevelNone || level > terms.LevelHolder {
		return base.Invalid("level")
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelHolder); err != nil {
			return err
		}
		var member bool
		var old int
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM membership WHERE space_id = `+base.CurSpace+` AND user_id = $2),
			coalesce((SELECT level FROM account_access WHERE space_id = `+base.CurSpace+` AND account_id = $1 AND user_id = $2), 0)`,
			account, user).Scan(&member, &old)
		if err != nil {
			return err
		}
		if !member {
			return terms.ErrNotFound
		}
		if old == level {
			return nil
		}
		// Recorded first: a holder who steps down may not write about the account afterwards.
		action := map[bool]string{true: "delete", false: "update"}[level == terms.LevelNone]
		err = base.Record(ctx, tx, seq, base.Change{Object: "access", ID: user, Account: account, Action: action,
			Before: Right{user, terms.LevelNames[old]}, After: Right{user, terms.LevelNames[level]}})
		if err != nil {
			return err
		}
		if level == terms.LevelNone {
			tag, err := tx.Exec(ctx, "DELETE FROM account_access WHERE space_id = "+base.CurSpace+
				" AND account_id = $1 AND user_id = $2", account, user)
			if err == nil && tag.RowsAffected() != 1 {
				return terms.ErrNotFound
			}
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO account_access (space_id, account_id, user_id, level)
			VALUES (`+base.CurSpace+`, $1, $2, $3)
			ON CONFLICT (space_id, account_id, user_id) DO UPDATE SET level = excluded.level`, account, user, level)
		return err
	})
}

// View is how one person arranges one account.
type View struct {
	Account  uuid.UUID `json:"account_id"`
	Group    string    `json:"group"`
	Position int32     `json:"position"`
	Hidden   bool      `json:"hidden"`
	InTotal  *bool     `json:"in_total"` // when absent, true but for a pension account
}

// SetView replaces the whole arrangement of who. It is personal and leaves no history.
func (s *Service) SetView(ctx context.Context, who store.Who, views []View) error {
	seen := map[uuid.UUID]bool{}
	for i, v := range views {
		if seen[v.Account] {
			return base.Invalid("account_id")
		}
		seen[v.Account] = true
		if v.Group != "" {
			var err error
			if views[i].Group, err = base.CleanName(v.Group, "group"); err != nil {
				return err
			}
		}
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		// Reset rather than removed: a row also holds the minimum of its account.
		_, err := tx.Exec(ctx, "UPDATE account_view SET group_name = NULL, position = 0, hidden = false, in_total = NULL"+
			" WHERE space_id = "+base.CurSpace+" AND user_id = "+base.CurUser)
		if err != nil {
			return err
		}
		for _, v := range views {
			if err := s.db.Require(ctx, tx, v.Account, terms.LevelBalance); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO account_view (space_id, user_id, account_id, group_name, position, hidden, in_total)
				VALUES (`+base.CurSpace+`, `+base.CurUser+`, $1, nullif($2, ''), $3, $4,
				  -- What the mark says anyway is not a choice: it must follow a mark set later.
				  nullif($5::boolean, (SELECT pension IS NULL FROM account WHERE space_id = `+base.CurSpace+` AND id = $1)))
				ON CONFLICT (space_id, user_id, account_id) DO UPDATE SET group_name = excluded.group_name,
				  position = excluded.position, hidden = excluded.hidden, in_total = excluded.in_total`,
				v.Account, v.Group, v.Position, v.Hidden, v.InTotal)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// SetMinimum sets the balance of an account under which who wants to be warned, or removes it with
// nil (CPT-4). It is personal and leaves no history.
func (s *Service) SetMinimum(ctx context.Context, who store.Who, account uuid.UUID, minimum *money.Money) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelBalance); err != nil {
			return err
		}
		currency, err := base.AccountCurrency(ctx, tx, account)
		if err != nil {
			return err
		}
		var amount, code *string
		if minimum != nil {
			if minimum.Currency != currency {
				return &terms.ErrRule{Code: "currency_mismatch"}
			}
			text := minimum.String()
			amount, code = &text, &minimum.Currency
		}
		_, err = tx.Exec(ctx, `INSERT INTO account_view (space_id, user_id, account_id, minimum, minimum_currency)
			VALUES (`+base.CurSpace+`, `+base.CurUser+`, $1, $2::text::numeric, $3)
			ON CONFLICT (space_id, user_id, account_id) DO UPDATE SET minimum = excluded.minimum,
			  minimum_currency = excluded.minimum_currency`, account, amount, code)
		return err
	})
}

// Member is one of the people of a space.
type Member struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Role string    `json:"role"`
	// RecoveredAt is the last time a link of the operator gave this person's access back.
	RecoveredAt *time.Time `json:"recovered_at,omitempty"`
}

// Members lists the people of the space of who.
func (s *Service) Members(ctx context.Context, who store.Who) (list []Member, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT u.id, u.name, m.role, (SELECT max(c.at) FROM change_log c
			WHERE c.space_id = m.space_id AND c.object = 'recovery' AND c.object_id = m.user_id)
			FROM membership m JOIN app_user u ON u.id = m.user_id
			WHERE m.space_id = `+base.CurSpace+` ORDER BY u.name, u.id`)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Member])
		return err
	})
	return list, err
}
