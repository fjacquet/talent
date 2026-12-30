package reports

import (
	"context"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The saved reports (RAP-5): how the reports screen was set, private to its author.

const maxReportAccounts = 500

// ReportSettings is what a saved report keeps of the screen.
type ReportSettings struct {
	Name string `json:"name"`
	// Period is "month", "quarter", "year" or "free".
	Period string `json:"period"`
	// Back keeps a period relative: 0 is the one under way, 1 the one before. Without it From is the
	// first day of the period, and To the last of a free one.
	Back *int       `json:"back,omitempty"`
	From terms.Date `json:"from,omitempty"`
	To   terms.Date `json:"to,omitempty"`
	Side string     `json:"side"`
	By   string     `json:"by"`
	// Compare is "previous", "year" or nothing.
	Compare string `json:"compare,omitempty"`
	// Accounts is absent for all that are read. Empty, none of those chosen is read any longer.
	Accounts *[]uuid.UUID `json:"account_ids,omitempty"`
}

// SavedReport is one of the caller's.
type SavedReport struct {
	ID uuid.UUID `json:"id"`
	ReportSettings
}

// Check verifies the settings of a report.
func (r *ReportSettings) Check() (err error) {
	if r.Name, err = base.CleanName(r.Name, "name"); err != nil {
		return err
	}
	free := r.Period == "free"
	switch {
	case !free && base.StepMonths[r.Period] == 0:
		return base.Invalid("period")
	case r.Back != nil && (free || r.From != "" || *r.Back < 0 || *r.Back > 1):
		return base.Invalid("back")
	case (r.Back == nil) != (r.From != ""):
		return base.Invalid("from")
	case free != (r.To != "") || free && r.To < r.From:
		return base.Invalid("to")
	case r.Side != "spent" && r.Side != "received":
		return base.Invalid("side")
	case r.By != "category" && r.By != "payee" && r.By != "account":
		return base.Invalid("by")
	case r.Compare != "" && r.Compare != "previous" && r.Compare != "year":
		return base.Invalid("compare")
	case r.Accounts != nil && len(*r.Accounts) > maxReportAccounts:
		return base.Invalid("account_ids")
	}
	for _, d := range []struct {
		day   terms.Date
		field string
	}{{r.From, "from"}, {r.To, "to"}} {
		if d.day != "" {
			if err := accounts.CheckDate(string(d.day), d.field); err != nil {
				return err
			}
		}
	}
	return nil
}

// SaveReport keeps the settings under a name, the caller's.
// Every account chosen must be one the caller reads: ErrNotFound or ErrForbidden, and nothing is saved.
func (s *Service) SaveReport(ctx context.Context, who store.Who, in ReportSettings) (id uuid.UUID, err error) {
	if err := in.Check(); err != nil {
		return id, err
	}
	// Nothing chosen at all is no choice to keep.
	if in.Accounts != nil && len(*in.Accounts) == 0 {
		return id, base.Invalid("account_ids")
	}
	id = uuid.NewV7()
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if _, err := tx.Exec(ctx, `INSERT INTO saved_report (space_id, id, owner_id, name, period, back, from_on, to_on, side,
			grouping, compare, chosen) VALUES (`+base.CurSpace+`, $1, `+base.CurUser+`, $2, $3, $4, nullif($5, '')::date,
			nullif($6, '')::date, $7, $8, $9, $10)`, id, in.Name, in.Period, in.Back, string(in.From), string(in.To),
			in.Side, in.By, in.Compare, in.Accounts != nil); err != nil {
			return err
		}
		if in.Accounts != nil {
			accounts := slices.Clone(*in.Accounts)
			slices.SortFunc(accounts, uuid.UUID.Compare)
			for _, account := range slices.Compact(accounts) {
				if err := s.db.Require(ctx, tx, account, terms.LevelRead); err != nil {
					return err
				}
				// An account out of sight is not found, whatever the Go check says.
				if _, err := base.AccountCurrency(ctx, tx, account); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, "INSERT INTO saved_report_account (space_id, report_id, account_id) VALUES ("+
					base.CurSpace+", $1, $2)", id, account); err != nil {
					return err
				}
			}
		}
		// The name alone: the history is not filtered, and accounts may be lost later.
		return budgets.RecordOwnTx(ctx, tx, seq, who, "report", id, "create", map[string]any{"name": in.Name})
	})
	return id, err
}

// SavedReports gives the reports of the caller by name.
func (s *Service) SavedReports(ctx context.Context, who store.Who) (list []SavedReport, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		list, err = s.SavedReportsTx(ctx, tx)
		return err
	})
	return list, err
}

// SavedReportsTx reads the saved reports of the caller; it filters by owner and by what the caller reads
// itself.
func (s *Service) SavedReportsTx(ctx context.Context, tx pgx.Tx) ([]SavedReport, error) {
	mine := ""
	if !s.db.SkipAccessChecks() {
		mine = " AND r.owner_id = " + base.CurUser
	}
	rows, err := tx.Query(ctx, `SELECT r.id, r.name, r.period, r.back, coalesce(r.from_on::text, ''), coalesce(r.to_on::text, ''),
		r.side, r.grouping, r.compare, r.chosen,
		ARRAY(SELECT a.account_id FROM saved_report_account a WHERE a.space_id = r.space_id AND a.report_id = r.id`+
		s.db.Readable("a")+` ORDER BY a.account_id)
		FROM saved_report r WHERE r.space_id = `+base.CurSpace+mine+` ORDER BY lower(r.name), r.id`)
	if err != nil {
		return nil, err
	}
	list := []SavedReport{}
	var x SavedReport
	var chosen bool
	var accounts []uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&x.ID, &x.Name, &x.Period, &x.Back, &x.From, &x.To, &x.Side, &x.By, &x.Compare,
		&chosen, &accounts}, func() error {
		row := x
		row.Accounts = nil
		if chosen {
			of := append([]uuid.UUID{}, accounts...)
			row.Accounts = &of
		}
		list = append(list, row)
		x, accounts = SavedReport{}, nil
		return nil
	})
	return list, err
}

// changeReport runs one statement on a report of the caller, $1 being its id.
func (s *Service) changeReport(ctx context.Context, who store.Who, id uuid.UUID, action string, after any, sql string, args ...any) error {
	mine := ""
	if !s.db.SkipAccessChecks() {
		mine = " AND owner_id = " + base.CurUser
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := base.One(ctx, tx, sql+" WHERE space_id = "+base.CurSpace+" AND id = $1"+mine, append([]any{id}, args...)...); err != nil {
			return err
		}
		return budgets.RecordOwnTx(ctx, tx, seq, who, "report", id, action, after)
	})
}

// RenameReport renames a saved report of the caller.
func (s *Service) RenameReport(ctx context.Context, who store.Who, id uuid.UUID, name string) error {
	name, err := base.CleanName(name, "name")
	if err != nil {
		return err
	}
	return s.changeReport(ctx, who, id, "update", map[string]any{"name": name}, "UPDATE saved_report SET name = $2", name)
}

// DeleteReport removes a saved report of the caller.
func (s *Service) DeleteReport(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.changeReport(ctx, who, id, "delete", nil, "DELETE FROM saved_report")
}
