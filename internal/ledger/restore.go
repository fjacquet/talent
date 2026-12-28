package ledger

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/logo"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Reading an export back into a new family. The space must be marked as being restored.

const (
	// maxDocument bounds talent.json, which is read whole.
	maxDocument = 1 << 30
	// maxImportRows is far above what one file gives: its rows, at most 10,000 for a history, and on
	// top of them the lines above the titles and the balances that could not be read.
	maxImportRows = 50_000
)

// Archive is an export that was opened and read.
type Archive struct {
	Document Document
	// Images are by their file in the ZIP.
	Images map[string][]byte
	// hash tells this export from any other.
	hash string
}

func unreadable(format string, args ...any) error {
	return fmt.Errorf("not a readable Talent export: "+format, args...)
}

// ReadExport reads a ZIP that Export wrote. A ZIP that was cut has no directory and is refused.
func ReadExport(r io.ReaderAt, size int64) (*Archive, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, unreadable("%w", err)
	}
	read := func(name string, max int64) ([]byte, error) {
		f, err := z.Open(name)
		if err != nil {
			return nil, unreadable("%w", err)
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, max+1))
		if err == nil && int64(len(b)) > max {
			err = errors.New(name + " is too large")
		}
		if err != nil {
			return nil, unreadable("%w", err)
		}
		return b, nil
	}
	data, err := read("talent.json", maxDocument)
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	// The file as it came, not decompressed.
	// nosemgrep: go.lang.security.decompression_bomb.potential-dos-via-decompression-bomb
	if _, err := io.Copy(sum, io.NewSectionReader(r, 0, size)); err != nil {
		return nil, err
	}
	a := &Archive{Images: map[string][]byte{}, hash: hex.EncodeToString(sum.Sum(nil))}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a.Document); err != nil {
		return nil, unreadable("%w", err)
	}
	d := &a.Document
	if d.Format != exportFormat || d.Version != exportVersion {
		return nil, unreadable("format %q version %d", d.Format, d.Version)
	}
	for _, x := range d.Imports {
		total := 0
		for _, n := range x.Rows {
			if n < 0 || n > maxImportRows-total {
				return nil, unreadable("import %s has too many rows", x.ID)
			}
			total += n
		}
	}
	for _, x := range d.Loans {
		in := LoanInput{Kind: x.Kind, Every: x.Every, FirstOn: x.FirstOn, Count: x.Count, Insurance: x.Insurance, Rates: x.Rates}
		if err := in.check(x.Insurance.Currency); err != nil {
			return nil, unreadable("loan %s: %w", x.Account, err)
		}
	}
	var logos []*ExportLogo
	for _, x := range d.Accounts {
		logos = append(logos, x.Logo)
	}
	for _, x := range d.Payees {
		logos = append(logos, x.Logo)
	}
	var files []string
	for _, l := range logos {
		if l != nil {
			files = append(files, l.File)
		}
	}
	for _, k := range d.Sites {
		if k.File != "" {
			files = append(files, k.File)
		}
	}
	// Once each, however many name it.
	for _, file := range files {
		if a.Images[file] != nil {
			continue
		}
		picture, err := read(file, 1<<18)
		if err != nil {
			return nil, err
		}
		config, err := png.DecodeConfig(bytes.NewReader(picture))
		if err != nil {
			return nil, unreadable("%s: %w", file, err)
		}
		if max(config.Width, config.Height) > logo.MaxSide {
			return nil, unreadable("%s is too large a picture", file)
		}
		a.Images[file] = picture
	}
	return a, nil
}

// gone are the people that the export names and who are no longer members.
func (d *Document) gone() (list []uuid.UUID) {
	known := map[uuid.UUID]bool{uuid.Nil(): true}
	for _, m := range d.Members {
		known[m.ID] = true
	}
	add := func(id uuid.UUID) {
		if !known[id] {
			known[id] = true
			list = append(list, id)
		}
	}
	for _, c := range d.History {
		add(c.Author)
	}
	for _, o := range d.Operations {
		add(o.CreatedBy)
		if o.ClearedBy != nil {
			add(*o.ClearedBy)
		}
	}
	for _, l := range d.Links {
		add(l.Author)
	}
	for _, x := range d.Statements {
		add(x.Author)
		if x.AuthorDone != nil {
			add(*x.AuthorDone)
		}
	}
	for _, c := range d.History {
		if c.Object == "membership" {
			add(c.ID)
		}
	}
	for _, p := range d.Former {
		add(p.ID)
	}
	return list
}

// Restore writes the books of a into the empty space of who, the person of the export, who holds every
// account. All or nothing, under the same checks of the database as any write. It answers the number of
// the last action of the history.
func (s *Service) Restore(ctx context.Context, who store.Who, a *Archive) (last int64, err error) {
	d := &a.Document
	err = translate(s.db.Write(ctx, who, func(tx pgx.Tx) error {
		// An operator waits for a whole family.
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0; SET LOCAL idle_in_transaction_session_timeout = 0"); err != nil {
			return err
		}
		// An earlier try may have written the books and stopped before the end: what stands for the
		// lines of others' imports bears the mark of the export that did.
		var written string
		err := tx.QueryRow(ctx, "SELECT file_hash FROM import WHERE space_id = "+curSpace+" AND author = "+curUser+
			" AND format = 'restored' LIMIT 1").Scan(&written)
		switch {
		case err == nil && written == a.hash:
			return tx.QueryRow(ctx, "SELECT coalesce(max(seq), 0) FROM change_log WHERE space_id = "+curSpace).Scan(&last)
		case err == nil:
			return errOtherExport
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		// Books without that mark are those of an export of someone else.
		var books bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+curSpace+")").Scan(&books); err != nil {
			return err
		}
		if books {
			return errOtherExport
		}
		batch := &pgx.Batch{}
		send := func() error {
			if batch.Len() == 0 {
				return nil
			}
			err := tx.SendBatch(ctx, batch).Close()
			batch = &pgx.Batch{}
			return err
		}
		exec := func(sql string, args ...any) {
			batch.Queue(sql, args...)
		}
		text := func(m *money.Money) (amount, currency *string) {
			if m == nil {
				return nil, nil
			}
			a := m.String()
			return &a, &m.Currency
		}

		parents := map[bool][]ExportCategory{}
		for _, c := range d.Categories {
			parents[c.Parent != nil] = append(parents[c.Parent != nil], c)
		}
		for _, c := range append(parents[false], parents[true]...) {
			name, err := cleanName(c.Name, "name")
			if err != nil {
				return err
			}
			if !slices.Contains(taxChoices, c.Tax) {
				return invalid("tax")
			}
			exec("INSERT INTO category (space_id, id, name, sense, parent_id, icon, color, tax, shops, people) VALUES ("+curSpace+
				", $1, $2, $3, $4, $5, $6, nullif($7, ''), $8, $9)", c.ID, name, c.Sense, c.Parent, c.Icon, c.Color, c.Tax, c.Shops, c.People)
		}
		for _, k := range d.Known {
			exec("INSERT INTO known_label (space_id, kind, sense, label, written, category_id, position) VALUES ("+curSpace+
				", $1, $2, $3, $4, $5, $6)", k.Kind, k.Sense, labelKey(k.Label), k.Label, k.Category, k.Position)
		}

		// The number of each action of the history, in the order of the file.
		numbers := map[uuid.UUID]int64{}
		for _, c := range d.History {
			if numbers[c.Ref] == 0 {
				last++
				numbers[c.Ref] = last
			}
		}

		for _, k := range d.Sites {
			exec("INSERT INTO known_site (space_id, label, site, image) VALUES ("+curSpace+", $1, nullif($2, ''), $3)",
				k.Label, k.Site, a.Images[k.File])
		}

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
			if x.Level == levelNames[LevelBalance] {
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
			in := AccountInput{Name: x.Name, Type: x.Type, Currency: x.Currency, IBAN: x.IBAN, Note: x.Note,
				OpeningBalance: *opening, OpeningDate: date, Pension: x.Pension}
			if err := in.check(); err != nil {
				return fmt.Errorf("account %s: %w", x.ID, err)
			}
			exec("SELECT create_account($1, $2, $3, $4, nullif($5, ''), nullif($6, ''), $7::text::numeric, $8::text::date)",
				x.ID, in.Name, in.Type, in.Currency, in.IBAN, in.Note, in.OpeningBalance.String(), in.OpeningDate)
			if in.Pension != "" {
				exec("UPDATE account SET pension = $2 WHERE space_id = "+curSpace+" AND id = $1", x.ID, in.Pension)
			}
			for _, r := range x.Rights {
				level, ok := ParseLevel(r.Level)
				if !ok || level == LevelNone {
					return unreadable("level %q", r.Level)
				}
				if r.User != who.User {
					exec("INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ("+curSpace+", $1, $2, $3)",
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
					VALUES (`+curSpace+`, `+curUser+`, $1, $2, $3, $4, $5)`, x.ID, group, x.Position, x.Hidden, counted)
			}
			if x.Minimum != nil {
				amount, currency := text(x.Minimum)
				exec(`INSERT INTO account_view (space_id, user_id, account_id, minimum, minimum_currency)
					VALUES (`+curSpace+`, `+curUser+`, $1, $2::text::numeric, $3)
					ON CONFLICT (space_id, user_id, account_id) DO UPDATE SET minimum = excluded.minimum,
					  minimum_currency = excluded.minimum_currency`, x.ID, amount, currency)
			}
			if l := x.Logo; l != nil {
				exec("INSERT INTO logo (space_id, id, account_id, site, image) VALUES ("+curSpace+", $1, $2, nullif($3, ''), $4)",
					l.ID, x.ID, l.Site, a.Images[l.File])
			}
		}

		chosen := 0
		for _, h := range d.Holdings {
			name, err := cleanName(h.Name, "name")
			if err != nil {
				return err
			}
			quote, err := cleanQuoteSymbol(h.QuoteSymbol)
			if err != nil {
				return err
			}
			// The listings beyond the limit are left to choose again.
			if quote != "" && quote != "-" {
				if chosen++; chosen > QuoteChoices {
					quote = ""
				}
			}
			exec("INSERT INTO holding (space_id, id, account_id, name, symbol, isin, nature, currency, quote_symbol) VALUES ("+curSpace+
				", $1, $2, $3, $4, nullif($5, ''), $6, $7, nullif($8, ''))", h.ID, h.Account, name, h.Symbol, h.ISIN, h.Nature, h.Currency, quote)
		}

		// Merged names after those they lead to.
		merged := func(p ExportPayee) int {
			if p.MergedInto == nil {
				return 0
			}
			return 1
		}
		for _, p := range slices.SortedStableFunc(slices.Values(d.Payees), func(a, b ExportPayee) int { return merged(a) - merged(b) }) {
			name, err := cleanPayee(p.Name)
			if err != nil {
				return err
			}
			exec("INSERT INTO payee (space_id, id, name, owner_id, shared, merged_into) VALUES ("+curSpace+", $1, $2, "+curUser+", $3, $4)",
				p.ID, name, p.Shared, p.MergedInto)
			if p.SiteRefused {
				exec("UPDATE payee SET site_refused = true WHERE space_id = "+curSpace+" AND id = $1", p.ID)
			}
			if l := p.Logo; l != nil {
				exec("INSERT INTO logo (space_id, id, payee_id, site, image) VALUES ("+curSpace+", $1, $2, nullif($3, ''), $4)",
					l.ID, p.ID, l.Site, a.Images[l.File])
			}
		}
		if err := send(); err != nil {
			return err
		}

		analysed := false
		for _, o := range d.Operations {
			if err := checkDates(o.OperatedOn, o.BookedOn, o.ValueOn); err != nil {
				return fmt.Errorf("operation %s: %w", o.ID, err)
			}
			original, originalCurrency := text(o.Original)
			exec(`INSERT INTO operation (space_id, id, account_id, currency, amount, operated_on, booked_on, value_on,
				original_amount, original_currency, printed_rate, state, cleared_by, cleared_at, payee_id, note, version, created_by)
				VALUES (`+curSpace+`, $1, $2, $3, $4::text::numeric, nullif($5, '')::date, nullif($6, '')::date,
				nullif($7, '')::date, $8::text::numeric, $9, nullif($10, '')::numeric, $11, $12, $13, $14, nullif($15, ''), $16, $17)`,
				o.ID, o.Account, o.Amount.Currency, o.Amount.String(), o.OperatedOn.text(), o.BookedOn.text(), o.ValueOn.text(),
				original, originalCurrency, o.PrintedRate, o.State, o.ClearedBy, o.ClearedAt, o.PayeeID, o.Note, o.Version, o.CreatedBy)
			for i, l := range o.Splits {
				exec(`INSERT INTO split (space_id, id, operation_id, account_id, currency, amount, kind, category_id, transfer_id,
					refund, position, note, excluded, budget_shift) VALUES (`+curSpace+`, $1, $2, $3, $4, $5::text::numeric, $6, $7, $8, $9, $10,
					nullif($11, ''), $12, $13)`, l.ID, o.ID, o.Account, l.Amount.Currency, l.Amount.String(), l.Kind, l.Category, l.Transfer,
					l.Refund, i, l.Note, l.Excluded, l.BudgetShift)
			}
			// An operation and its lines go together: they balance at the end of the transaction.
			if batch.Len() >= exportBatch {
				// Once there is something to count.
				if !analysed {
					exec("SELECT restore_analyze()")
					analysed = true
				}
				if err := send(); err != nil {
					return err
				}
			}
		}
		exec("SELECT restore_analyze()")

		for _, t := range d.Trades {
			if err := checkDate(string(t.Day), "day"); err != nil {
				return fmt.Errorf("trade %s: %w", t.ID, err)
			}
			exec(`INSERT INTO trade (space_id, id, holding_id, account_id, currency, day, kind, quantity, per, amount, fee,
				operation_id, swap_id, cancelled, version, entered) VALUES (`+curSpace+`, $1, $2, $3, $4, $5::text::date, $6,
				$7::text::numeric, $8::text::numeric, $9::text::numeric, $10::text::numeric, $11, $12, $13, $14, $15)`,
				t.ID, t.Holding, t.Account, t.Amount.Currency, string(t.Day), t.Kind, t.Quantity, cmp.Or(t.Per, "1"), t.Amount.String(),
				t.Fee.String(), t.Operation, t.Swap, t.Cancelled, t.Version, t.Entered)
		}
		for _, p := range d.Prices {
			exec("INSERT INTO price (space_id, holding_id, account_id, currency, day, price, source) SELECT space_id, id, account_id,"+
				" currency, $3::text::date, $4::text::numeric, $5 FROM holding WHERE space_id = "+curSpace+" AND id = $1 AND account_id = $2",
				p.Holding, p.Account, string(p.Day), p.Price, p.Source)
		}
		for _, x := range d.Splits {
			exec("INSERT INTO quote_split (space_id, holding_id, account_id, day, numerator, denominator, dismissed) VALUES ("+curSpace+
				", $1, $2, $3::text::date, $4::text::numeric, $5::text::numeric, $6)", x.Holding, x.Account, string(x.Day), x.Numerator,
				x.Denominator, x.Dismissed)
		}
		for _, q := range d.Quotes {
			exec("INSERT INTO quote (space_id, holding_id, account_id, currency, day, price) VALUES ("+curSpace+
				", $1, $2, $3, $4::text::date, $5::text::numeric)", q.Holding, q.Account, q.Currency, string(q.Day), q.Price)
		}

		// Lines of others' imports hang on one that stands for them, which no list shows.
		elsewhere := uuid.NewV7()
		addImport := func(id uuid.UUID, state, file, format, hash string, seq int64, at any) {
			exec(`INSERT INTO import (space_id, id, author, state, format, file_name, file_hash, seq, created_at, done_at)
				VALUES (`+curSpace+`, $1, `+curUser+`, $2, $3, $4, $5, $6, $7, $7)`, id, state, format, file, hash, seq, at)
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
					exec("INSERT INTO import_row (space_id, import_id, position, data, decision, reason) VALUES ("+curSpace+
						", $1, $2, '{}', $3, '')", x.ID, position, decision)
				}
			}
			// An account that no one can name: this import is never taken back, its trace being elsewhere.
			exec("INSERT INTO import_account (space_id, import_id, key, currency) VALUES ("+curSpace+
				", $1, '"+writtenPrefix+"restored', 'CHF')", x.ID)
		}
		for _, l := range d.BankLines {
			from := elsewhere
			if l.Import != nil {
				from = *l.Import
			}
			original, originalCurrency := text(l.Original)
			balance, _ := text(l.Balance)
			exec(`INSERT INTO bank_line (space_id, id, account_id, import_id, currency, amount, operated_on, booked_on, value_on,
				at, text, payee, original_amount, original_currency, printed_rate, balance, fingerprint, source)
				VALUES (`+curSpace+`, $1, $2, $3, $4, $5::text::numeric, nullif($6, '')::date, nullif($7, '')::date,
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
				VALUES (`+curSpace+`, $1, $2, $3, $4)`, e.Operation, e.Account, from, e.Fingerprint)
		}
		for _, l := range d.Links {
			exec(`INSERT INTO allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author)
				VALUES (`+curSpace+`, $1, $2, $3, $4, $5::text::numeric, $6, $7)`,
				l.Line, l.Operation, l.Account, l.Amount.Currency, l.Amount.String(), l.Method, l.Author)
		}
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
				VALUES (`+curSpace+`, $1, $2, $3, 'draft', $4::text::date, $5::text::date, $6::text::numeric, $7::text::numeric, $8)`,
				x.ID, x.Account, x.Opening.Currency, x.From, x.To, x.Opening.String(), x.Closing.String(), x.Author)
			for _, tick := range x.Ticks {
				exec("INSERT INTO statement_tick (space_id, statement_id, account_id, operation_id, ticked) VALUES ("+curSpace+
					", $1, $2, $3, $4)", x.ID, x.Account, tick.Operation, tick.Ticked)
			}
			if x.State != "done" {
				continue
			}
			if ids := locked[x.ID]; len(ids) > 0 {
				exec("UPDATE operation SET statement_id = $1 WHERE space_id = "+curSpace+" AND account_id = $2 AND id = ANY($3)",
					x.ID, x.Account, ids)
			}
			exec("UPDATE statement SET state = 'done', done_at = $2, author_done = $3 WHERE space_id = "+curSpace+" AND id = $1",
				x.ID, x.DoneAt, x.AuthorDone)
		}
		// Every series is written under who restores, who alone has a key yet: one of somebody else waits
		// to be taken up.
		for _, x := range d.Schedules {
			se := x.series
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
				VALUES (`+curSpace+`, $1, $2, $3, `+curUser+`, $4, $5, $6, $7::text::date, $8::text::date, nullif($9::integer, 0),
				$10::text::numeric, $11, $12, $13::text::date, $14::text::date, $15, $16, nullif($17, '')::date)`,
				se.ID, se.Account, se.To, se.Template, se.Rule.Every, se.Rule.Unit, string(se.Rule.Start), until, se.Rule.Count,
				se.Tolerance, se.Auto, se.Remind, string(se.WriteFrom), string(se.AutoFrom), se.Stopped, se.Version, se.StepFrom.text())
			for _, m := range x.Occurrences {
				exec("INSERT INTO schedule_occurrence (space_id, schedule_id, day, account_id, operation_id) VALUES ("+curSpace+
					", $1, $2::text::date, $3, $4)", se.ID, string(m.Day), m.Account, m.Operation)
			}
		}
		// Closed once all is written.
		for _, x := range d.Accounts {
			if x.Closed {
				// Who had the balance alone was not told when.
				at := cmp.Or(x.ClosedAt, &d.ExportedAt)
				exec("UPDATE account SET closed_at = $2 WHERE space_id = "+curSpace+" AND id = $1", x.ID, at)
			}
		}

		// A budget of someone else that the person saw was shared with them.
		members := map[uuid.UUID]bool{}
		for _, m := range d.Members {
			members[m.ID] = true
		}
		for _, x := range d.Budgets {
			name, err := cleanName(x.Name, "name")
			if err != nil {
				return err
			}
			if !members[x.Owner] {
				continue
			}
			exec("INSERT INTO budget (space_id, id, owner_id, name, currency) VALUES ("+curSpace+", $1, $2, $3, $4)",
				x.ID, x.Owner, name, x.Currency)
			for _, account := range x.Accounts {
				exec("INSERT INTO budget_account (space_id, budget_id, account_id) VALUES ("+curSpace+", $1, $2)", x.ID, account)
			}
			shared := x.SharedWith
			if x.Owner != who.User {
				shared = []uuid.UUID{who.User}
			}
			for _, user := range shared {
				if members[user] {
					exec("INSERT INTO budget_share (space_id, budget_id, user_id) VALUES ("+curSpace+", $1, $2)", x.ID, user)
				}
			}
			for _, l := range x.Lines {
				if err := checkDates(&l.Starts, l.Ends, nil); err != nil {
					return fmt.Errorf("budget %s: %w", x.ID, err)
				}
				exec(`INSERT INTO budget_line (space_id, id, budget_id, category_id, side, every, unit, starts, ends, carry)
					VALUES (`+curSpace+`, $1, $2, $3, $4, $5, $6, $7::text::date, nullif($8, '')::date, $9)`,
					l.ID, x.ID, l.Category, l.Side, l.Every, l.Unit, string(l.Starts), l.Ends.text(), l.Carry)
				for _, a := range l.Amounts {
					if err := checkDates(&a.From); err != nil {
						return fmt.Errorf("budget %s: %w", x.ID, err)
					}
					exec("INSERT INTO budget_amount (space_id, line_id, from_on, amount) VALUES ("+curSpace+
						", $1, $2::text::date, $3::text::numeric)", l.ID, string(a.From), a.Amount.String())
				}
			}
		}
		for _, g := range d.Goals {
			name, err := cleanName(g.Name, "name")
			if err != nil {
				return err
			}
			var aside *string
			if g.SetAside != nil {
				if err := checkAmount(*g.SetAside, g.Target.Currency); err != nil {
					return fmt.Errorf("goal %s: %w", g.ID, err)
				}
				aside = new(g.SetAside.String())
			}
			if err := checkDates(g.Anchor, g.SetOn); err != nil {
				return fmt.Errorf("goal %s: %w", g.ID, err)
			}
			exec(`INSERT INTO goal (space_id, id, owner_id, account_id, currency, name, target, due, set_aside, every_months, due_anchor, set_on)
				VALUES (`+curSpace+`, $1, `+curUser+`, $2, $3, $4, $5::text::numeric, nullif($6, '')::date, $7::text::numeric,
				nullif($8::int, 0), nullif($9, '')::date, nullif($10, '')::date)`,
				g.ID, g.Account, g.Target.Currency, name, g.Target.String(), g.Due.text(), aside, g.Every, g.Anchor.text(), g.SetOn.text())
		}

		for _, x := range d.Loans {
			exec(`INSERT INTO loan (space_id, account_id, kind, every_months, first_on, instalments, insurance,
				interest_category_id, insurance_category_id) VALUES (`+curSpace+`, $1, $2, $3, $4::text::date, nullif($5, 0),
				$6::text::numeric, $7, $8)`, x.Account, x.Kind, x.Every, string(x.FirstOn), x.Count, x.Insurance.String(),
				x.InterestCategory, x.InsuranceCategory)
			for _, r := range x.Rates {
				repayment := "0"
				if r.Repayment != nil {
					repayment = r.Repayment.String()
				}
				exec("INSERT INTO loan_rate (space_id, account_id, from_on, rate, repayment) VALUES ("+curSpace+
					", $1, $2::text::date, $3::text::numeric, $4::text::numeric)", x.Account, string(r.From), r.Rate, repayment)
			}
			if x.Paying != nil {
				exec("INSERT INTO loan_payer (space_id, account_id, payer_id) VALUES ("+curSpace+", $1, $2)", x.Account, *x.Paying)
			}
			for _, r := range x.Records {
				exec("INSERT INTO loan_record (space_id, account_id, day, arrival_id, expense_id) VALUES ("+curSpace+
					", $1, $2::text::date, $3, $4)", x.Account, string(r.Day), r.Arrival, r.Expense)
			}
		}

		for _, x := range d.Claims {
			exec("INSERT INTO claim (space_id, operation_id, account_id, amount, from_payee_id, closed_at) VALUES ("+curSpace+
				", $1, $2, $3::text::numeric, $4, $5)", x.Operation, x.Account, x.Amount.String(), x.From, x.ClosedAt)
			for _, p := range x.Parts {
				exec(`INSERT INTO claim_part (space_id, operation_id, account_id, refund_id, refund_account_id, amount)
					VALUES (`+curSpace+`, $1, $2, $3, $4, $5::text::numeric)`, x.Operation, x.Account, p.Refund, p.Account, p.Amount.String())
			}
		}

		for _, x := range d.Ignored {
			exec("INSERT INTO regular_ignored (space_id, user_id, account_id, payee_id) VALUES ("+curSpace+", "+curUser+
				", $1, $2)", x.Account, x.Payee)
		}

		for _, x := range d.Reports {
			if err := x.check(); err != nil {
				return fmt.Errorf("report %s: %w", x.ID, err)
			}
			exec(`INSERT INTO saved_report (space_id, id, owner_id, name, period, back, from_on, to_on, side, grouping, compare, chosen)
				VALUES (`+curSpace+`, $1, `+curUser+`, $2, $3, $4, nullif($5, '')::date, nullif($6, '')::date, $7, $8, $9, $10)`,
				x.ID, x.Name, x.Period, x.Back, string(x.From), string(x.To), x.Side, x.By, x.Compare, x.Accounts != nil)
			if x.Accounts != nil {
				for _, account := range *x.Accounts {
					exec("INSERT INTO saved_report_account (space_id, report_id, account_id) VALUES ("+curSpace+", $1, $2)", x.ID, account)
				}
			}
		}

		// The first wins: the others are written before it, so that it stays the newest. Nothing of what was
		// filed by hand is known again: since 0 leaves every change by hand as it is.
		for _, x := range slices.Backward(d.Rules) {
			if err := x.check(); err != nil {
				return fmt.Errorf("rule %s: %w", x.ID, err)
			}
			low, high, currency := x.bounds()
			exec(`INSERT INTO import_rule (space_id, id, owner_id, text, sense, min_amount, max_amount, currency, account_id,
				payee, category_id, excluded, since) VALUES (`+curSpace+`, $1, `+curUser+`, $2, $3, $4::text::numeric,
				$5::text::numeric, $6, $7, $8, $9, $10, 0)`, x.ID, x.Text, x.Sense, low, high, currency, x.Account, x.Payee, x.Category, x.Excluded)
		}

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
				after, version, undoes, action_ref) VALUES (`+curSpace+`, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
				numbers[c.Ref], c.Object, c.ID, c.Account, owner, c.Action, c.Author, c.At, jsonText(c.Before), jsonText(c.After),
				c.Version, undoes, c.Ref)
			if batch.Len() >= exportBatch {
				if err := send(); err != nil {
					return err
				}
			}
		}
		return send()
	}))
	return last, err
}

func jsonText(raw json.RawMessage) *string {
	if raw == nil {
		return nil
	}
	s := string(raw)
	return &s
}

var errOtherExport = errors.New("the books of another export of this family are already written here: " +
	"finish with that file")

// DropRestore removes the family that a failed try of the export in r left, while nothing is in its books.
func DropRestore(ctx context.Context, signer *auth.Service, r io.ReaderAt, size int64) error {
	a, err := ReadExport(r, size)
	if err != nil {
		return err
	}
	people := a.Document.gone()
	for _, m := range a.Document.Members {
		people = append(people, m.ID)
	}
	return signer.DropRestore(ctx, a.Document.Family.ID, people)
}

// ImportExport makes a new family from the export in r, and returns the link by which the person of
// the export, its administrator, gets their keys. The other members have a name and no key.
func ImportExport(ctx context.Context, signer *auth.Service, book *Service, r io.ReaderAt, size int64) (link string, err error) {
	a, err := ReadExport(r, size)
	if err != nil {
		return "", err
	}
	d := &a.Document
	who := store.Who{User: d.ExportedBy, Space: d.Family.ID}
	members, found := make([]auth.Person, len(d.Members)), false
	for i, m := range d.Members {
		members[i] = auth.Person{ID: m.ID, Name: m.Name, Role: m.Role}
		if m.ID == who.User {
			members[i].Role, found = "admin", true
		}
	}
	if !found {
		return "", unreadable("the person of the export is not a member")
	}
	names := map[uuid.UUID]string{}
	for _, p := range d.Former {
		names[p.ID] = p.Name
	}
	var former []auth.Person
	for _, id := range d.gone() {
		former = append(former, auth.Person{ID: id, Name: cmp.Or(names[id], "—")})
	}
	if err := signer.BeginRestore(ctx, who.Space, d.Family.Name, d.Family.Timezone, members, former); err != nil {
		return "", err
	}
	last, err := book.Restore(ctx, who, a)
	switch {
	case errors.Is(err, errOtherExport):
		return "", err
	case err != nil:
		return "", fmt.Errorf("the books were not written; nobody can sign in to what was made, and the command can be run again: %w", err)
	}
	return signer.EndRestore(ctx, who.Space, who.User, last)
}
