package export

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// asking gives a query that reads into what it is given, and asks nothing more once err is set.
func asking(ctx context.Context, tx pgx.Tx, err *error) func(into func(pgx.Rows) error, sql string) {
	return func(into func(pgx.Rows) error, sql string) {
		if *err != nil {
			return
		}
		var rows pgx.Rows
		if rows, *err = tx.Query(ctx, sql); *err == nil {
			*err = into(rows)
		}
	}
}

// namingIn gives the picture of a logo, if there is one, and adds it to those of the ZIP.
func namingIn(logos *[]*ExportLogo) func(id *uuid.UUID, site string) *ExportLogo {
	return func(id *uuid.UUID, site string) *ExportLogo {
		if id == nil {
			return nil
		}
		l := &ExportLogo{ID: *id, File: "logos/" + id.String() + ".png", Site: site}
		*logos = append(*logos, l)
		return l
	}
}

// exportPeople reads the members, and those who left and are still named by the history.
func (s *Service) exportPeople(ctx context.Context, tx pgx.Tx, doc *Document) (err error) {
	query := asking(ctx, tx, &err)
	query(func(rows pgx.Rows) (err error) {
		doc.Members, err = pgx.CollectRows(rows, pgx.RowToStructByPos[accounts.Member])
		return err
		// No moment of recovery: the history says each of them.
	}, `SELECT u.id, u.name, m.role, NULL::timestamptz FROM membership m JOIN app_user u ON u.id = m.user_id
		WHERE m.space_id = `+base.CurSpace+` ORDER BY u.name, u.id`)
	query(func(rows pgx.Rows) (err error) {
		doc.Former, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportPerson])
		return err
	}, `SELECT u.id, u.name FROM app_user u
		WHERE u.id IN (SELECT c.object_id FROM change_log c WHERE c.space_id = `+base.CurSpace+` AND c.object = 'membership'`+s.visibleHistory()+`)
		AND NOT EXISTS (SELECT FROM membership m WHERE m.space_id = `+base.CurSpace+` AND m.user_id = u.id) ORDER BY u.name, u.id`)
	return err
}

// exportNames reads the categories, and what is known of the labels.
func (s *Service) exportNames(ctx context.Context, tx pgx.Tx, doc *Document) (err error) {
	query := asking(ctx, tx, &err)
	query(func(rows pgx.Rows) (err error) {
		doc.Categories, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportCategory])
		return err
	}, "SELECT id, name, sense, parent_id, icon, color, coalesce(tax, ''), fixed, shops, people FROM category WHERE space_id = "+base.CurSpace+" ORDER BY name, id")
	query(func(rows pgx.Rows) error {
		var p ExportProject
		var amount, currency string
		_, err := pgx.ForEachRow(rows, []any{&p.ID, &p.Name, &amount, &currency, &p.ClosedAt}, func() (err error) {
			if p.Amount, err = money.Parse(amount, currency); err != nil {
				return err
			}
			doc.Projects = append(doc.Projects, p)
			p = ExportProject{}
			return nil
		})
		return err
	}, "SELECT id, name, amount::text, currency, closed_at FROM project WHERE space_id = "+base.CurSpace+" ORDER BY name, id")
	if err == nil {
		doc.Aliases, err = names.LoadAliasesTx(ctx, tx)
	}
	query(func(rows pgx.Rows) (err error) {
		doc.Sites, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportSite])
		return err
	}, `SELECT label, coalesce(site, ''), coalesce('sites/' || md5(image) || '.png', '') FROM known_site
		WHERE space_id = `+base.CurSpace+` ORDER BY label`)
	query(func(rows pgx.Rows) (err error) {
		doc.Known, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportKnownRow])
		return err
	}, "SELECT kind, sense, written, category_id, position FROM known_label WHERE space_id = "+base.CurSpace+" ORDER BY position, kind, sense, label")
	query(func(rows pgx.Rows) (err error) {
		doc.Once, err = pgx.CollectRows(rows, pgx.RowToStructByPos[names.OncePair])
		return err
	}, "SELECT sense, label, category_id FROM label_once WHERE space_id = "+base.CurSpace+" ORDER BY sense, label, category_id")
	return err
}

// exportPayees reads the payees that the file may name, and names their pictures.
func (s *Service) exportPayees(ctx context.Context, tx pgx.Tx, doc *Document, logos *[]*ExportLogo) (err error) {
	query := asking(ctx, tx, &err)
	logo := namingIn(logos)
	// The payees of the operations the person reads, now or in their history, and their own. A merged name
	// comes only to who made it, merged it or reads it in the history: a merge into a common payee makes
	// the name common in the database, and the app still shows it to nobody else.
	seen := ""
	if !s.db.SkipAccessChecks() {
		seen = " AND (p.shared OR p.owner_id = " + base.CurUser + ")"
	}
	query(func(rows pgx.Rows) error {
		var p ExportPayee
		var id *uuid.UUID
		var site string
		doc.Payees = []ExportPayee{}
		_, err := pgx.ForEachRow(rows, []any{&p.ID, &p.Name, &p.Shared, &p.SiteRefused, &p.MergedInto, &id, &site}, func() error {
			p.Logo = nil
			if p.MergedInto == nil {
				p.Logo = logo(id, site)
			}
			doc.Payees = append(doc.Payees, p)
			return nil
		})
		return err
	}, `WITH used AS (
		  SELECT o.payee_id AS id FROM operation o WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+`
		  UNION
		  SELECT (side.data ->> 'payee_id')::uuid FROM change_log c CROSS JOIN LATERAL (VALUES (c.before), (c.after)) side (data)
		  WHERE c.space_id = `+base.CurSpace+` AND c.object = 'operation'`+s.visibleHistory()+`
		  UNION
		  SELECT (s.template ->> 'payee_id')::uuid FROM schedule s WHERE s.space_id = `+base.CurSpace+s.plan.ReadableSeries("s")+`
		  UNION
		  SELECT coalesce(f.merged_into, f.id) FROM claim c JOIN payee f ON f.space_id = c.space_id AND f.id = c.from_payee_id
		  WHERE c.space_id = `+base.CurSpace+s.db.Readable("c")+`
		  UNION
		  SELECT coalesce(f.merged_into, f.id) FROM regular_ignored r JOIN payee f ON f.space_id = r.space_id AND f.id = r.payee_id
		  WHERE r.space_id = `+base.CurSpace+` AND r.user_id = `+base.CurUser+s.db.Readable("r")+`
		  UNION
		  SELECT c.object_id FROM change_log c
		  WHERE c.space_id = `+base.CurSpace+` AND c.object = 'payee' AND c.action = 'merge' AND c.owner_id = `+base.CurUser+`),
		chosen AS (
		  SELECT p.id, p.merged_into FROM payee p WHERE p.space_id = `+base.CurSpace+seen+`
		    AND (p.id IN (SELECT id FROM used) OR p.owner_id = `+base.CurUser+` AND (NOT p.shared OR p.merged_into IS NOT NULL)))
		SELECT p.id, p.name, p.shared, p.site_refused, p.merged_into, l.id, coalesce(l.site, '') FROM payee p
		LEFT JOIN logo l ON l.space_id = p.space_id AND l.payee_id = p.id
		WHERE p.space_id = `+base.CurSpace+seen+`
		  AND p.id IN (SELECT id FROM chosen UNION SELECT merged_into FROM chosen)
		ORDER BY p.name, p.id`)
	return err
}

// exportAccounts reads the accounts as the person sees each, and names their pictures.
func (s *Service) exportAccounts(ctx context.Context, tx pgx.Tx, doc *Document, logos *[]*ExportLogo) (err error) {
	logo := namingIn(logos)
	held, err := s.accounts.AccountsTx(ctx, tx, uuid.Nil())
	if err != nil {
		return err
	}
	query := asking(ctx, tx, &err)
	// What the API never shows in full, for who reads the account.
	iban, closed := map[uuid.UUID]string{}, map[uuid.UUID]*time.Time{}
	rights := map[uuid.UUID][]accounts.Right{}
	var account uuid.UUID
	var text string
	var at *time.Time
	query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&account, &text}, func() error { iban[account] = text; return nil })
		return err
	}, "SELECT p.account_id, coalesce(p.iban, '') FROM account_private p WHERE p.space_id = "+base.CurSpace+s.db.Readable("p"))
	query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&account, &at}, func() error {
			if at != nil {
				utc := at.UTC()
				closed[account] = &utc
			}
			return nil
		})
		return err
	}, "SELECT id, closed_at FROM account WHERE space_id = "+base.CurSpace)
	// One's own right, and all of them on the accounts one holds.
	mine := ""
	if !s.db.SkipAccessChecks() {
		mine = " AND (user_id = " + base.CurUser + " OR account_id IN (SELECT account_id FROM account_access WHERE space_id = " + base.CurSpace +
			" AND user_id = " + base.CurUser + " AND level = 4))"
	}
	var user uuid.UUID
	var level int
	query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&account, &user, &level}, func() error {
			rights[account] = append(rights[account], accounts.Right{User: user, Level: terms.LevelNames[level]})
			return nil
		})
		return err
	}, "SELECT account_id, user_id, level FROM account_access WHERE space_id = "+base.CurSpace+mine+" ORDER BY account_id, level DESC, user_id")
	doc.Accounts = []ExportAccount{}
	for _, a := range held {
		out := ExportAccount{ID: a.ID, Name: a.Name, Type: a.Type, Currency: a.Currency, Closed: a.Closed, Level: a.Level, Pension: a.Pension,
			Balance: a.Balance, Note: a.Note, OpeningBalance: a.OpeningBalance, OpeningDate: a.OpeningDate, Group: a.Group,
			Position: a.Position, Hidden: a.Hidden, InTotal: a.InTotal, Logo: logo(a.Logo, a.LogoSite), Rights: rights[a.ID], Minimum: a.Minimum,
			Values: a.Values, Unpriced: a.Unpriced}
		if a.Level != terms.LevelNames[terms.LevelBalance] {
			out.IBAN, out.ClosedAt = iban[a.ID], closed[a.ID]
		}
		doc.Accounts = append(doc.Accounts, out)
	}
	return err
}

// exportSchedules reads the series with the days that each has written.
func (s *Service) exportSchedules(ctx context.Context, tx pgx.Tx, doc *Document) error {
	doc.Schedules = []ExportSchedule{}
	all, err := s.plan.LoadSeriesTx(ctx, tx, uuid.Nil())
	if err != nil {
		return err
	}
	for _, se := range all {
		x := ExportSchedule{Series: se}
		if x.Template, err = plan.CurrentTx(ctx, tx, se.Template); err != nil {
			return err
		}
		if x.Occurrences, err = plan.MarksOfTx(ctx, tx, se.ID); err != nil {
			return err
		}
		if x.Stopped != nil {
			utc := x.Stopped.UTC()
			x.Stopped = &utc
		}
		doc.Schedules = append(doc.Schedules, x)
	}
	return nil
}

// exportInvestments reads the holdings, their trades and what is known of their prices.
func (s *Service) exportInvestments(ctx context.Context, tx pgx.Tx, doc *Document) (err error) {
	query := asking(ctx, tx, &err)
	doc.Holdings, err = s.securities.HoldingsTx(ctx, tx, "true")
	if err == nil {
		doc.Trades, err = s.securities.TradesTx(ctx, tx, "true")
		// The operation says what the account paid.
		for i := range doc.Trades {
			doc.Trades[i].Money = nil
		}
	}
	query(func(rows pgx.Rows) (err error) {
		doc.Prices, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportPrice])
		return err
	}, "SELECT p.holding_id, p.account_id, p.day::text, trim_scale(p.price)::text, p.source FROM price p WHERE p.space_id = "+
		base.CurSpace+s.db.Readable("p")+" ORDER BY p.holding_id, p.day")
	query(func(rows pgx.Rows) (err error) {
		doc.Splits, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportSplit])
		return err
	}, "SELECT p.holding_id, p.account_id, p.day::text, trim_scale(p.numerator)::text, trim_scale(p.denominator)::text, p.dismissed"+
		" FROM quote_split p WHERE p.space_id = "+base.CurSpace+s.db.Readable("p")+" ORDER BY p.holding_id, p.day")
	query(func(rows pgx.Rows) (err error) {
		doc.Quotes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportQuote])
		return err
	}, "SELECT p.holding_id, p.account_id, p.day::text, trim_scale(p.price)::text, p.currency FROM quote p WHERE p.space_id = "+
		base.CurSpace+s.db.Readable("p")+" ORDER BY p.holding_id, p.day")
	return err
}

// exportStatements reads the statements and what is ticked in each.
func (s *Service) exportStatements(ctx context.Context, tx pgx.Tx, doc *Document) (err error) {
	query := asking(ctx, tx, &err)
	statementAt := map[uuid.UUID]int{}
	query(func(rows pgx.Rows) error {
		var x ExportStatement
		var opening, closing, currency string
		doc.Statements = []ExportStatement{}
		_, err := pgx.ForEachRow(rows, []any{&x.ID, &x.Account, &x.State, &x.From, &x.To, &opening, &closing, &currency,
			&x.Author, &x.DoneAt, &x.AuthorDone}, func() (err error) {
			if x.Opening, err = money.Parse(opening, currency); err != nil {
				return err
			}
			if x.Closing, err = money.Parse(closing, currency); err != nil {
				return err
			}
			if x.DoneAt != nil {
				utc := x.DoneAt.UTC()
				x.DoneAt = &utc
			}
			statementAt[x.ID] = len(doc.Statements)
			doc.Statements = append(doc.Statements, x)
			x.DoneAt, x.AuthorDone = nil, nil
			return nil
		})
		return err
	}, `SELECT s.id, s.account_id, s.state, s.from_on::text, s.to_on::text, s.opening::text, s.closing::text, s.currency,
		s.author, s.done_at, s.author_done FROM statement s WHERE s.space_id = `+base.CurSpace+s.db.Readable("s")+`
		ORDER BY s.account_id, s.to_on, s.id`)
	query(func(rows pgx.Rows) error {
		var statement uuid.UUID
		var tick ExportTick
		_, err := pgx.ForEachRow(rows, []any{&statement, &tick.Operation, &tick.Ticked}, func() error {
			if i, ok := statementAt[statement]; ok {
				doc.Statements[i].Ticks = append(doc.Statements[i].Ticks, tick)
			}
			return nil
		})
		return err
		// Only of operations still on the account: one that moved since may be out of sight.
	}, `SELECT t.statement_id, t.operation_id, t.ticked FROM statement_tick t
		JOIN operation o ON o.space_id = t.space_id AND o.id = t.operation_id AND o.account_id = t.account_id
		WHERE t.space_id = `+base.CurSpace+s.db.Readable("t")+` ORDER BY t.statement_id, t.operation_id`)
	return err
}

// exportImports reads the imports of the person, with their rows counted.
func (s *Service) exportImports(ctx context.Context, tx pgx.Tx, doc *Document) (err error) {
	query := asking(ctx, tx, &err)
	query(func(rows pgx.Rows) error {
		var x ExportImport
		var decision *string
		var n int
		doc.Imports = []ExportImport{}
		_, err := pgx.ForEachRow(rows, []any{&x.ID, &x.FileName, &x.Format, &x.FileHash, &x.DoneAt, &x.Ref, &decision, &n}, func() error {
			if last := len(doc.Imports) - 1; last < 0 || doc.Imports[last].ID != x.ID {
				x.DoneAt, x.Rows = x.DoneAt.UTC(), map[string]int{}
				doc.Imports = append(doc.Imports, x)
			}
			if decision != nil {
				doc.Imports[len(doc.Imports)-1].Rows[*decision] = n
			}
			return nil
		})
		return err
	}, `SELECT i.id, i.file_name, i.format, i.file_hash, i.done_at,
		(SELECT c.action_ref FROM change_log c WHERE c.space_id = i.space_id AND c.seq = i.seq LIMIT 1),
		r.decision, count(r.decision)
		FROM import i LEFT JOIN import_row r ON r.space_id = i.space_id AND r.import_id = i.id
		WHERE i.space_id = `+base.CurSpace+` AND i.author = `+base.CurUser+` AND i.state = 'done'
		GROUP BY i.space_id, i.id, r.decision ORDER BY i.done_at, i.id, r.decision`)
	return err
}

// exportPlans reads the budgets, goals, loans and claims.
func (s *Service) exportPlans(ctx context.Context, tx pgx.Tx, doc *Document, who store.Who) (err error) {
	doc.Budgets, err = s.exportBudgets(ctx, tx, who)
	if err == nil {
		var book budgets.GoalBook
		book, err = s.budgets.GoalsTx(ctx, tx)
		doc.Goals = []ExportGoal{}
		for _, g := range book.Goals {
			doc.Goals = append(doc.Goals, ExportGoal{g.ID, g.Name, g.Account, g.Target, g.Due, g.SetAside, g.Every, g.Anchor, g.SetOn, g.Raised, g.RaisedOn})
		}
	}
	if err == nil {
		doc.Loans, err = s.exportLoans(ctx, tx)
	}
	if err == nil {
		doc.Claims, err = s.exportClaims(ctx, tx)
	}
	return err
}

// exportChoices reads what the person set for themselves: ignored payments, reports and rules.
func (s *Service) exportChoices(ctx context.Context, tx pgx.Tx, doc *Document) (err error) {
	query := asking(ctx, tx, &err)
	// A payee that is not the exporter's to see is not in the file: nothing names it.
	named := ""
	if !s.db.SkipAccessChecks() {
		named = " AND (t.shared OR t.owner_id = " + base.CurUser + ")"
	}
	query(func(rows pgx.Rows) (err error) {
		doc.Ignored, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportIgnored])
		return err
	}, `SELECT DISTINCT i.account_id, t.id FROM regular_ignored i
		JOIN payee p ON p.space_id = i.space_id AND p.id = i.payee_id
		JOIN payee t ON t.space_id = p.space_id AND t.id = coalesce(p.merged_into, p.id)`+named+`
		WHERE i.space_id = `+base.CurSpace+` AND i.user_id = `+base.CurUser+s.db.Readable("i")+`
		ORDER BY i.account_id, t.id`)
	if err == nil {
		doc.Reports, err = s.reports.SavedReportsTx(ctx, tx)
	}
	if err == nil {
		doc.Rules, err = imports.RulesTx(ctx, tx)
		// A rule may name an account that its author reads no longer: it is not in the export, and a
		// family could not be made again with it.
		doc.Rules = slices.DeleteFunc(doc.Rules, func(r imports.ImportRule) bool {
			return r.Account != nil && s.db.Require(ctx, tx, *r.Account, terms.LevelRead) != nil
		})
	}
	return err
}
