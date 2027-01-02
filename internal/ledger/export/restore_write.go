package export

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// restoring is one writing of an export: what is read, and the statements that wait to be sent.
type restoring struct {
	tx    pgx.Tx
	batch *pgx.Batch
	d     *Document
	a     *Archive
	who   store.Who
	// numbers are those of the actions of the history.
	numbers map[uuid.UUID]int64
	// elsewhere is the import that stands for those of others.
	elsewhere uuid.UUID
}

// exec queues a statement for the next send.
func (r *restoring) exec(sql string, args ...any) {
	r.batch.Queue(sql, args...)
}

// send runs what is queued.
func (r *restoring) send(ctx context.Context) error {
	if r.batch.Len() == 0 {
		return nil
	}
	err := r.tx.SendBatch(ctx, r.batch).Close()
	r.batch = &pgx.Batch{}
	return err
}

// amountText gives an amount that may be missing as the two columns that hold it.
func amountText(m *money.Money) (amount, currency *string) {
	if m == nil {
		return nil, nil
	}
	a := m.String()
	return &a, &m.Currency
}

// categories writes the categories, parents first, the projects, and the labels that are known to lead to them.
func (r *restoring) categories() error {
	d, exec := r.d, r.exec
	parents := map[bool][]ExportCategory{}
	for _, c := range d.Categories {
		parents[c.Parent != nil] = append(parents[c.Parent != nil], c)
	}
	for _, c := range append(parents[false], parents[true]...) {
		name, err := base.CleanName(c.Name, "name")
		if err != nil {
			return err
		}
		if !slices.Contains(names.TaxChoices, c.Tax) {
			return base.Invalid("tax")
		}
		exec("INSERT INTO category (space_id, id, name, sense, parent_id, icon, color, tax, fixed, shops, people) VALUES ("+base.CurSpace+
			", $1, $2, $3, $4, $5, $6, nullif($7, ''), $8, $9, $10)", c.ID, name, c.Sense, c.Parent, c.Icon, c.Color, c.Tax, c.Fixed, c.Shops, c.People)
	}
	for _, p := range d.Projects {
		name, err := base.CleanName(p.Name, "name")
		if err != nil {
			return err
		}
		exec("INSERT INTO project (space_id, id, name, amount, currency, closed_at) VALUES ("+base.CurSpace+", $1, $2, $3::text::numeric, $4, $5)",
			p.ID, name, p.Amount.String(), p.Amount.Currency, p.ClosedAt)
	}
	for _, k := range d.Known {
		exec("INSERT INTO known_label (space_id, kind, sense, label, written, category_id, position) VALUES ("+base.CurSpace+
			", $1, $2, $3, $4, $5, $6)", k.Kind, k.Sense, payee.Key(k.Label), k.Label, k.Category, k.Position)
	}
	for _, o := range d.Once {
		exec("INSERT INTO label_once (space_id, sense, label, category_id) VALUES ("+base.CurSpace+", $1, $2, $3)",
			o.Sense, payee.Key(o.Label), o.Category)
	}
	taken := names.AliasIndex{}
	for _, a := range d.Aliases {
		in := names.AliasInput{Name: a.Name, Starts: a.Starts, Category: a.Category}
		if err := in.Check(); err != nil {
			return err
		}
		for _, start := range in.Starts {
			if taken[start] != nil {
				return base.Invalid("starts")
			}
			taken[start] = &a
		}
		exec("INSERT INTO payee_alias (space_id, id, name, starts, category_id) VALUES ("+base.CurSpace+", $1, $2, $3, $4)", a.ID, in.Name, in.Starts, in.Category)
	}
	return nil
}

// sites writes the sites known for a label, with their pictures.
func (r *restoring) sites() {
	d, a, exec := r.d, r.a, r.exec
	for _, k := range d.Sites {
		exec("INSERT INTO known_site (space_id, label, site, image) VALUES ("+base.CurSpace+", $1, nullif($2, ''), $3)",
			k.Label, k.Site, a.Images[k.File])
	}
}

// accounts writes the accounts with their rights, the arrangement of the person and their pictures. They
// stay open until all is written.
func (r *restoring) accounts() error {
	d, a, who, exec := r.d, r.a, r.who, r.exec
	for _, x := range d.Accounts {
		// One who sees the balance alone brings the balance, and nothing of how it was made.
		opening, date := x.OpeningBalance, x.OpeningDate
		if opening == nil {
			opening, date = x.Balance, d.ExportedAt.Format("2006-01-02")
		}
		if opening == nil {
			return unreadable("account %s has no balance", x.ID)
		}
		// Nor the positions of which the balance level knows the worth alone: what is in the currency
		// of the account comes back as money. The rest stays in the export: nothing is converted.
		if x.Level == terms.LevelNames[terms.LevelBalance] {
			for _, v := range x.Values {
				if v.Currency != x.Currency {
					continue
				}
				sum, err := opening.Add(v)
				if err != nil {
					return unreadable("account %s: %w", x.ID, err)
				}
				opening = &sum
			}
		}
		in := accounts.AccountInput{Name: x.Name, Type: x.Type, Currency: x.Currency, IBAN: x.IBAN, Note: x.Note,
			OpeningBalance: *opening, OpeningDate: date, Pension: x.Pension}
		if err := in.Check(); err != nil {
			return fmt.Errorf("account %s: %w", x.ID, err)
		}
		exec("SELECT create_account($1, $2, $3, $4, nullif($5, ''), nullif($6, ''), $7::text::numeric, $8::text::date)",
			x.ID, in.Name, in.Type, in.Currency, in.IBAN, in.Note, in.OpeningBalance.String(), in.OpeningDate)
		if in.Pension != "" {
			exec("UPDATE account SET pension = $2 WHERE space_id = "+base.CurSpace+" AND id = $1", x.ID, in.Pension)
		}
		for _, r := range x.Rights {
			level, ok := terms.ParseLevel(r.Level)
			if !ok || level == terms.LevelNone {
				return unreadable("level %q", r.Level)
			}
			if r.User != who.User {
				exec("INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ("+base.CurSpace+", $1, $2, $3)",
					x.ID, r.User, level)
			}
		}
		var group *string
		if x.Group != "" {
			group = &x.Group
		}
		// As in SetView: what the mark says anyway is not a choice.
		var counted *bool
		if x.InTotal != (x.Pension == "") {
			counted = &x.InTotal
		}
		if group != nil || x.Position != 0 || x.Hidden || counted != nil {
			exec(`INSERT INTO account_view (space_id, user_id, account_id, group_name, position, hidden, in_total)
				VALUES (`+base.CurSpace+`, `+base.CurUser+`, $1, $2, $3, $4, $5)`, x.ID, group, x.Position, x.Hidden, counted)
		}
		if x.Minimum != nil {
			amount, currency := amountText(x.Minimum)
			exec(`INSERT INTO account_view (space_id, user_id, account_id, minimum, minimum_currency)
				VALUES (`+base.CurSpace+`, `+base.CurUser+`, $1, $2::text::numeric, $3)
				ON CONFLICT (space_id, user_id, account_id) DO UPDATE SET minimum = excluded.minimum,
				  minimum_currency = excluded.minimum_currency`, x.ID, amount, currency)
		}
		if l := x.Logo; l != nil {
			exec("INSERT INTO logo (space_id, id, account_id, site, image) VALUES ("+base.CurSpace+", $1, $2, nullif($3, ''), $4)",
				l.ID, x.ID, l.Site, a.Images[l.File])
		}
	}
	return nil
}

// holdings writes what the accounts hold, and keeps no more chosen listings than allowed.
func (r *restoring) holdings() error {
	d, exec := r.d, r.exec
	chosen := 0
	for _, h := range d.Holdings {
		name, err := base.CleanName(h.Name, "name")
		if err != nil {
			return err
		}
		quote, err := securities.CleanQuoteSymbol(h.QuoteSymbol)
		if err != nil {
			return err
		}
		// The listings beyond the limit are left to choose again.
		if quote != "" && quote != "-" {
			if chosen++; chosen > securities.QuoteChoices {
				quote = ""
			}
		}
		exec("INSERT INTO holding (space_id, id, account_id, name, symbol, isin, nature, currency, quote_symbol) VALUES ("+base.CurSpace+
			", $1, $2, $3, $4, nullif($5, ''), $6, $7, nullif($8, ''))", h.ID, h.Account, name, h.Symbol, h.ISIN, h.Nature, h.Currency, quote)
	}
	return nil
}

// payees writes the payees and their pictures.
func (r *restoring) payees() error {
	d, a, exec := r.d, r.a, r.exec
	// Merged names after those they lead to.
	merged := func(p ExportPayee) int {
		if p.MergedInto == nil {
			return 0
		}
		return 1
	}
	for _, p := range slices.SortedStableFunc(slices.Values(d.Payees), func(a, b ExportPayee) int { return merged(a) - merged(b) }) {
		name, err := names.CleanPayee(p.Name)
		if err != nil {
			return err
		}
		exec("INSERT INTO payee (space_id, id, name, owner_id, shared, merged_into) VALUES ("+base.CurSpace+", $1, $2, "+base.CurUser+", $3, $4)",
			p.ID, name, p.Shared, p.MergedInto)
		if p.SiteRefused {
			exec("UPDATE payee SET site_refused = true WHERE space_id = "+base.CurSpace+" AND id = $1", p.ID)
		}
		if l := p.Logo; l != nil {
			exec("INSERT INTO logo (space_id, id, payee_id, site, image) VALUES ("+base.CurSpace+", $1, $2, nullif($3, ''), $4)",
				l.ID, p.ID, l.Site, a.Images[l.File])
		}
	}
	return nil
}

// operations writes the operations with their lines, and sends them as the batch fills.
func (r *restoring) operations(ctx context.Context) error {
	d, exec := r.d, r.exec
	analysed := false
	for _, o := range d.Operations {
		if err := entries.CheckDates(o.OperatedOn, o.BookedOn, o.ValueOn); err != nil {
			return fmt.Errorf("operation %s: %w", o.ID, err)
		}
		original, originalCurrency := amountText(o.Original)
		exec(`INSERT INTO operation (space_id, id, account_id, currency, amount, operated_on, booked_on, value_on,
			original_amount, original_currency, printed_rate, state, cleared_by, cleared_at, payee_id, note, version, created_by, project_id)
			VALUES (`+base.CurSpace+`, $1, $2, $3, $4::text::numeric, nullif($5, '')::date, nullif($6, '')::date,
			nullif($7, '')::date, $8::text::numeric, $9, nullif($10, '')::numeric, $11, $12, $13, $14, nullif($15, ''), $16, $17, $18)`,
			o.ID, o.Account, o.Amount.Currency, o.Amount.String(), o.OperatedOn.Text(), o.BookedOn.Text(), o.ValueOn.Text(),
			original, originalCurrency, o.PrintedRate, o.State, o.ClearedBy, o.ClearedAt, o.PayeeID, o.Note, o.Version, o.CreatedBy, o.Project)
		for i, l := range o.Splits {
			exec(`INSERT INTO split (space_id, id, operation_id, account_id, currency, amount, kind, category_id, transfer_id,
				refund, position, note, excluded, budget_shift) VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5::text::numeric, $6, $7, $8, $9, $10,
				nullif($11, ''), $12, $13)`, l.ID, o.ID, o.Account, l.Amount.Currency, l.Amount.String(), l.Kind, l.Category, l.Transfer,
				l.Refund, i, l.Note, l.Excluded, l.BudgetShift)
		}
		// An operation and its lines go together: they balance at the end of the transaction.
		if r.batch.Len() >= exportBatch {
			// Once there is something to count.
			if !analysed {
				exec("SELECT restore_analyze()")
				analysed = true
			}
			if err := r.send(ctx); err != nil {
				return err
			}
		}
	}
	exec("SELECT restore_analyze()")
	return nil
}

// trades writes what was bought, sold and received.
func (r *restoring) trades() error {
	d, exec := r.d, r.exec
	for _, t := range d.Trades {
		if err := accounts.CheckDate(string(t.Day), "day"); err != nil {
			return fmt.Errorf("trade %s: %w", t.ID, err)
		}
		exec(`INSERT INTO trade (space_id, id, holding_id, account_id, currency, day, kind, quantity, per, amount, fee,
			operation_id, swap_id, cancelled, version, entered) VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5::text::date, $6,
			$7::text::numeric, $8::text::numeric, $9::text::numeric, $10::text::numeric, $11, $12, $13, $14, $15)`,
			t.ID, t.Holding, t.Account, t.Amount.Currency, string(t.Day), t.Kind, t.Quantity, cmp.Or(t.Per, "1"), t.Amount.String(),
			t.Fee.String(), t.Operation, t.Swap, t.Cancelled, t.Version, t.Entered)
	}
	return nil
}

// marketData writes the prices, the splits and the quotes of the holdings.
func (r *restoring) marketData() {
	d, exec := r.d, r.exec
	for _, p := range d.Prices {
		exec("INSERT INTO price (space_id, holding_id, account_id, currency, day, price, source) SELECT space_id, id, account_id,"+
			" currency, $3::text::date, $4::text::numeric, $5 FROM holding WHERE space_id = "+base.CurSpace+" AND id = $1 AND account_id = $2",
			p.Holding, p.Account, string(p.Day), p.Price, p.Source)
	}
	for _, x := range d.Splits {
		exec("INSERT INTO quote_split (space_id, holding_id, account_id, day, numerator, denominator, dismissed) VALUES ("+base.CurSpace+
			", $1, $2, $3::text::date, $4::text::numeric, $5::text::numeric, $6)", x.Holding, x.Account, string(x.Day), x.Numerator,
			x.Denominator, x.Dismissed)
	}
	for _, q := range d.Quotes {
		exec("INSERT INTO quote (space_id, holding_id, account_id, currency, day, price) VALUES ("+base.CurSpace+
			", $1, $2, $3, $4::text::date, $5::text::numeric)", q.Holding, q.Account, q.Currency, string(q.Day), q.Price)
	}
}

// imports writes the imports of the person, and the one that stands for those of others. It bears the
// mark of this export.
func (r *restoring) imports() {
	d, a, numbers, exec := r.d, r.a, r.numbers, r.exec
	// Lines of others' imports hang on one that stands for them, which no list shows.
	r.elsewhere = uuid.NewV7()
	elsewhere := r.elsewhere
	addImport := func(id uuid.UUID, state, file, format, hash string, seq int64, at any) {
		exec(`INSERT INTO import (space_id, id, author, state, format, file_name, file_hash, seq, created_at, done_at)
			VALUES (`+base.CurSpace+`, $1, `+base.CurUser+`, $2, $3, $4, $5, $6, $7, $7)`, id, state, format, file, hash, seq, at)
	}
	addImport(elsewhere, "undone", "restored", "restored", a.hash, 0, d.ExportedAt)
	for _, x := range d.Imports {
		var seq int64
		if x.Ref != nil {
			seq = numbers[*x.Ref]
		}
		addImport(x.ID, "done", x.FileName, x.Format, x.FileHash, seq, x.DoneAt)
		position := 0
		for decision, n := range x.Rows {
			for range n {
				position++
				exec("INSERT INTO import_row (space_id, import_id, position, data, decision, reason) VALUES ("+base.CurSpace+
					", $1, $2, '{}', $3, '')", x.ID, position, decision)
			}
		}
		// An account that no one can name: this import is never taken back, its trace being elsewhere.
		exec("INSERT INTO import_account (space_id, import_id, key, currency) VALUES ("+base.CurSpace+
			", $1, '"+imports.WrittenPrefix+"restored', 'CHF')", x.ID)
	}
}

// bankLines writes the lines of the bank, the marks of a history and the links to the operations.
func (r *restoring) bankLines() {
	d, exec, elsewhere := r.d, r.exec, r.elsewhere
	for _, l := range d.BankLines {
		from := elsewhere
		if l.Import != nil {
			from = *l.Import
		}
		original, originalCurrency := amountText(l.Original)
		balance, _ := amountText(l.Balance)
		exec(`INSERT INTO bank_line (space_id, id, account_id, import_id, currency, amount, operated_on, booked_on, value_on,
			at, text, payee, original_amount, original_currency, printed_rate, balance, fingerprint, source)
			VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5::text::numeric, nullif($6, '')::date, nullif($7, '')::date,
			nullif($8, '')::date, nullif($9, '')::timestamp, $10, nullif($11, ''), $12::text::numeric, $13,
			nullif($14, '')::numeric, $15::text::numeric, $16, $17)`, l.ID, l.Account, from, l.Amount.Currency, l.Amount.String(),
			l.OperatedOn, l.BookedOn, l.ValueOn, l.At, l.Text, l.Payee, original, originalCurrency, l.PrintedRate, balance, l.Fingerprint, l.Source)
	}
	for _, e := range d.Entries {
		from := elsewhere
		if e.Import != nil {
			from = *e.Import
		}
		exec(`INSERT INTO history_entry (space_id, operation_id, account_id, import_id, fingerprint)
			VALUES (`+base.CurSpace+`, $1, $2, $3, $4)`, e.Operation, e.Account, from, e.Fingerprint)
	}
	for _, l := range d.Links {
		exec(`INSERT INTO allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author)
			VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5::text::numeric, $6, $7)`,
			l.Line, l.Operation, l.Account, l.Amount.Currency, l.Amount.String(), l.Method, l.Author)
	}
}

// statements writes the statements and locks the operations of those that are done.
func (r *restoring) statements() {
	d, exec := r.d, r.exec
	// A statement takes its operations while it is a draft, which each account has one of at a time:
	// they are written and validated one by one, the draft last. Their bank links come before.
	locked := map[uuid.UUID][]uuid.UUID{}
	for _, o := range d.Operations {
		if o.StatementID != nil {
			locked[*o.StatementID] = append(locked[*o.StatementID], o.ID)
		}
	}
	done := func(x ExportStatement) int {
		if x.State == "done" {
			return 0
		}
		return 1
	}
	for _, x := range slices.SortedStableFunc(slices.Values(d.Statements), func(a, b ExportStatement) int { return done(a) - done(b) }) {
		exec(`INSERT INTO statement (space_id, id, account_id, currency, state, from_on, to_on, opening, closing, author)
			VALUES (`+base.CurSpace+`, $1, $2, $3, 'draft', $4::text::date, $5::text::date, $6::text::numeric, $7::text::numeric, $8)`,
			x.ID, x.Account, x.Opening.Currency, x.From, x.To, x.Opening.String(), x.Closing.String(), x.Author)
		for _, tick := range x.Ticks {
			exec("INSERT INTO statement_tick (space_id, statement_id, account_id, operation_id, ticked) VALUES ("+base.CurSpace+
				", $1, $2, $3, $4)", x.ID, x.Account, tick.Operation, tick.Ticked)
		}
		if x.State != "done" {
			continue
		}
		if ids := locked[x.ID]; len(ids) > 0 {
			exec("UPDATE operation SET statement_id = $1 WHERE space_id = "+base.CurSpace+" AND account_id = $2 AND id = ANY($3)",
				x.ID, x.Account, ids)
		}
		exec("UPDATE statement SET state = 'done', done_at = $2, author_done = $3 WHERE space_id = "+base.CurSpace+" AND id = $1",
			x.ID, x.DoneAt, x.AuthorDone)
	}
}

// schedules writes the series and the days that each has written.
func (r *restoring) schedules() {
	d, who, exec := r.d, r.who, r.exec
	// Every series is written under who restores, who alone has a key yet: one of somebody else waits
	// to be taken up.
	for _, x := range d.Schedules {
		se := x.Series
		if se.Author != who.User && se.Stopped == nil {
			se.Stopped = &d.ExportedAt
		}
		var until *string
		if se.Rule.Until != nil {
			text := string(*se.Rule.Until)
			until = &text
		}
		exec(`INSERT INTO schedule (space_id, id, account_id, to_account_id, author, template, every_n, unit, starts_on,
			ends_on, times, tolerance, auto_confirm, remind_days, write_from, auto_from, stopped_at, version, step_from)
			VALUES (`+base.CurSpace+`, $1, $2, $3, `+base.CurUser+`, $4, $5, $6, $7::text::date, $8::text::date, nullif($9::integer, 0),
			$10::text::numeric, $11, $12, $13::text::date, $14::text::date, $15, $16, nullif($17, '')::date)`,
			se.ID, se.Account, se.To, se.Template, se.Rule.Every, se.Rule.Unit, string(se.Rule.Start), until, se.Rule.Count,
			se.Tolerance, se.Auto, se.Remind, string(se.WriteFrom), string(se.AutoFrom), se.Stopped, se.Version, se.StepFrom.Text())
		for _, m := range x.Occurrences {
			exec("INSERT INTO schedule_occurrence (space_id, schedule_id, day, account_id, operation_id) VALUES ("+base.CurSpace+
				", $1, $2::text::date, $3, $4)", se.ID, string(m.Day), m.Account, m.Operation)
		}
	}
}

// closeAccounts closes the accounts that were closed.
func (r *restoring) closeAccounts() {
	d, exec := r.d, r.exec
	// Closed once all is written.
	for _, x := range d.Accounts {
		if x.Closed {
			// Who had the balance alone was not told when.
			at := cmp.Or(x.ClosedAt, &d.ExportedAt)
			exec("UPDATE account SET closed_at = $2 WHERE space_id = "+base.CurSpace+" AND id = $1", x.ID, at)
		}
	}
}

// budgets writes the budgets whose owner is still a member, with their shares and lines.
func (r *restoring) budgets() error {
	d, who, exec := r.d, r.who, r.exec
	// A budget of someone else that the person saw was shared with them.
	members := map[uuid.UUID]bool{}
	for _, m := range d.Members {
		members[m.ID] = true
	}
	for _, x := range d.Budgets {
		name, err := base.CleanName(x.Name, "name")
		if err != nil {
			return err
		}
		if !members[x.Owner] {
			continue
		}
		exec("INSERT INTO budget (space_id, id, owner_id, name, currency) VALUES ("+base.CurSpace+", $1, $2, $3, $4)",
			x.ID, x.Owner, name, x.Currency)
		for _, account := range x.Accounts {
			exec("INSERT INTO budget_account (space_id, budget_id, account_id) VALUES ("+base.CurSpace+", $1, $2)", x.ID, account)
		}
		shared := x.SharedWith
		if x.Owner != who.User {
			shared = []uuid.UUID{who.User}
		}
		for _, user := range shared {
			if members[user] {
				exec("INSERT INTO budget_share (space_id, budget_id, user_id) VALUES ("+base.CurSpace+", $1, $2)", x.ID, user)
			}
		}
		for _, l := range x.Lines {
			if err := entries.CheckDates(&l.Starts, l.Ends, nil); err != nil {
				return fmt.Errorf("budget %s: %w", x.ID, err)
			}
			exec(`INSERT INTO budget_line (space_id, id, budget_id, category_id, side, every, unit, starts, ends, carry)
				VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5, $6, $7::text::date, nullif($8, '')::date, $9)`,
				l.ID, x.ID, l.Category, l.Side, l.Every, l.Unit, string(l.Starts), l.Ends.Text(), l.Carry)
			for _, a := range l.Amounts {
				if err := entries.CheckDates(&a.From); err != nil {
					return fmt.Errorf("budget %s: %w", x.ID, err)
				}
				exec("INSERT INTO budget_amount (space_id, line_id, from_on, amount) VALUES ("+base.CurSpace+
					", $1, $2::text::date, $3::text::numeric)", l.ID, string(a.From), a.Amount.String())
			}
		}
	}
	return nil
}

// goals writes the goals of the person.
func (r *restoring) goals() error {
	d, exec := r.d, r.exec
	for _, g := range d.Goals {
		name, err := base.CleanName(g.Name, "name")
		if err != nil {
			return err
		}
		var aside *string
		if g.SetAside != nil {
			if err := base.CheckAmount(*g.SetAside, g.Target.Currency); err != nil {
				return fmt.Errorf("goal %s: %w", g.ID, err)
			}
			aside = new(g.SetAside.String())
		}
		var raised *string
		if g.Raised != nil {
			if err := base.CheckAmount(*g.Raised, g.Target.Currency); err != nil {
				return fmt.Errorf("goal %s: %w", g.ID, err)
			}
			raised = new(g.Raised.String())
		}
		if err := entries.CheckDates(g.Anchor, g.SetOn, g.RaisedOn); err != nil {
			return fmt.Errorf("goal %s: %w", g.ID, err)
		}
		exec(`INSERT INTO goal (space_id, id, owner_id, account_id, currency, name, target, due, set_aside, every_months, due_anchor, set_on,
			raised, raised_on)
			VALUES (`+base.CurSpace+`, $1, `+base.CurUser+`, $2, $3, $4, $5::text::numeric, nullif($6, '')::date, $7::text::numeric,
			nullif($8::int, 0), nullif($9, '')::date, nullif($10, '')::date, $11::text::numeric, nullif($12, '')::date)`,
			g.ID, g.Account, g.Target.Currency, name, g.Target.String(), g.Due.Text(), aside, g.Every, g.Anchor.Text(), g.SetOn.Text(), raised, g.RaisedOn.Text())
	}
	return nil
}

// loans writes the terms of the loans and what was recorded of them.
func (r *restoring) loans() {
	d, exec := r.d, r.exec
	for _, x := range d.Loans {
		exec(`INSERT INTO loan (space_id, account_id, kind, every_months, first_on, instalments, insurance,
			interest_category_id, insurance_category_id) VALUES (`+base.CurSpace+`, $1, $2, $3, $4::text::date, nullif($5, 0),
			$6::text::numeric, $7, $8)`, x.Account, x.Kind, x.Every, string(x.FirstOn), x.Count, x.Insurance.String(),
			x.InterestCategory, x.InsuranceCategory)
		for _, r := range x.Rates {
			repayment := "0"
			if r.Repayment != nil {
				repayment = r.Repayment.String()
			}
			exec("INSERT INTO loan_rate (space_id, account_id, from_on, rate, repayment) VALUES ("+base.CurSpace+
				", $1, $2::text::date, $3::text::numeric, $4::text::numeric)", x.Account, string(r.From), r.Rate, repayment)
		}
		if x.Paying != nil {
			exec("INSERT INTO loan_payer (space_id, account_id, payer_id) VALUES ("+base.CurSpace+", $1, $2)", x.Account, *x.Paying)
		}
		for _, r := range x.Records {
			exec("INSERT INTO loan_record (space_id, account_id, day, arrival_id, expense_id) VALUES ("+base.CurSpace+
				", $1, $2::text::date, $3, $4)", x.Account, string(r.Day), r.Arrival, r.Expense)
		}
	}
}

// claims writes the refunds awaited and what has come of each.
func (r *restoring) claims() {
	d, exec := r.d, r.exec
	for _, x := range d.Claims {
		exec("INSERT INTO claim (space_id, operation_id, account_id, amount, from_payee_id, closed_at) VALUES ("+base.CurSpace+
			", $1, $2, $3::text::numeric, $4, $5)", x.Operation, x.Account, x.Amount.String(), x.From, x.ClosedAt)
		for _, p := range x.Parts {
			exec(`INSERT INTO claim_part (space_id, operation_id, account_id, refund_id, refund_account_id, amount)
				VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5::text::numeric)`, x.Operation, x.Account, p.Refund, p.Account, p.Amount.String())
		}
	}
}

// ignored writes the regular payments that the person set aside.
func (r *restoring) ignored() {
	d, exec := r.d, r.exec
	for _, x := range d.Ignored {
		exec("INSERT INTO regular_ignored (space_id, user_id, account_id, payee_id) VALUES ("+base.CurSpace+", "+base.CurUser+
			", $1, $2)", x.Account, x.Payee)
	}
}

// reports writes the saved reports of the person.
func (r *restoring) reports() error {
	d, exec := r.d, r.exec
	for _, x := range d.Reports {
		if err := x.Check(); err != nil {
			return fmt.Errorf("report %s: %w", x.ID, err)
		}
		exec(`INSERT INTO saved_report (space_id, id, owner_id, name, period, back, from_on, to_on, side, grouping, compare, chosen)
			VALUES (`+base.CurSpace+`, $1, `+base.CurUser+`, $2, $3, $4, nullif($5, '')::date, nullif($6, '')::date, $7, $8, $9, $10)`,
			x.ID, x.Name, x.Period, x.Back, string(x.From), string(x.To), x.Side, x.By, x.Compare, x.Accounts != nil)
		if x.Accounts != nil {
			for _, account := range *x.Accounts {
				exec("INSERT INTO saved_report_account (space_id, report_id, account_id) VALUES ("+base.CurSpace+", $1, $2)", x.ID, account)
			}
		}
	}
	return nil
}

// rules writes the import rules of the person.
func (r *restoring) rules() error {
	d, exec := r.d, r.exec
	// The first wins: the others are written before it, so that it stays the newest. Nothing of what was
	// filed by hand is known again: since 0 leaves every change by hand as it is.
	for _, x := range slices.Backward(d.Rules) {
		if err := x.Check(); err != nil {
			return fmt.Errorf("rule %s: %w", x.ID, err)
		}
		low, high, currency := x.Bounds()
		exec(`INSERT INTO import_rule (space_id, id, owner_id, text, sense, min_amount, max_amount, currency, account_id,
			payee, category_id, excluded, since) VALUES (`+base.CurSpace+`, $1, `+base.CurUser+`, $2, $3, $4::text::numeric,
			$5::text::numeric, $6, $7, $8, $9, $10, 0)`, x.ID, x.Text, x.Sense, low, high, currency, x.Account, x.Payee, x.Category, x.Excluded)
	}
	return nil
}

// history writes the history, under the numbers given before, and sends what is left.
func (r *restoring) history(ctx context.Context) error {
	d, who, numbers, exec := r.d, r.who, r.numbers, r.exec
	for _, c := range d.History {
		var undoes *int64
		if c.UndoOf != nil {
			// An undone action of which nothing is seen keeps a number that no line has.
			n := numbers[*c.UndoOf]
			undoes = &n
		}
		var owner *uuid.UUID
		if c.Personal {
			owner = &who.User
		}
		exec(`INSERT INTO change_log (space_id, seq, object, object_id, account_id, owner_id, action, author, at, before,
			after, version, undoes, action_ref) VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			numbers[c.Ref], c.Object, c.ID, c.Account, owner, c.Action, c.Author, c.At, jsonText(c.Before), jsonText(c.After),
			c.Version, undoes, c.Ref)
		if r.batch.Len() >= exportBatch {
			if err := r.send(ctx); err != nil {
				return err
			}
		}
	}
	return r.send(ctx)
}
