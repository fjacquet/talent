package ledger

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// What is left to do in a session of accounts, for what the caller may settle only. Nothing is stored.

// An account whose files brought something in usualMonths of the last twelve whole months, and nothing for longer than
// staleDays, is to be imported. One that moves now and then is silent without anything missing.
const (
	staleDays   = 31
	usualMonths = 9
)

// Todo is that reading. The budget lines over are not part of it: the budgets say them.
type Todo struct {
	Imports       []ImportDue    `json:"imports"`
	Uncategorised Uncategorised  `json:"uncategorised"`
	Statements    []StatementDue `json:"statements"`
	Lines         []LinesDue     `json:"lines"`
	// Late are the planned operations whose day is past, oldest first; a transfer once.
	Late []entries.Operation `json:"late"`
	// Loans have an instalment past and not recorded.
	Loans []loans.LoanDue `json:"loans"`
	// Claims are open and old, oldest first.
	Claims []claims.Claim `json:"claims"`
	// Transfers counts those whose two sides are there and may be tied.
	Transfers int `json:"transfers"`
	// Names counts the known names that a later choice contradicts.
	Names int `json:"names"`
}

// ImportDue is an account that moves most months and whose latest bank line or imported movement, of the day Last, is old.
type ImportDue struct {
	Account uuid.UUID  `json:"account_id"`
	Last    terms.Date `json:"last"`
}

// Uncategorised is what the list of operations counts, posted since From, in Accounts.
type Uncategorised struct {
	Count    int         `json:"count"`
	From     terms.Date  `json:"from"`
	Accounts []uuid.UUID `json:"account_ids"`
}

// StatementDue is an account with operations in its last whole month, "2026-02", that no statement validates.
type StatementDue struct {
	Account uuid.UUID `json:"account_id"`
	Month   string    `json:"month"`
}

// LinesDue counts the bank lines of an account that are still to link.
type LinesDue struct {
	Account uuid.UUID `json:"account_id"`
	Count   int       `json:"count"`
}

// todoAccount is what the rules read of one account; a day is "" when there is none.
type todoAccount struct {
	id uuid.UUID
	// lastLine is the day of the latest thing that a file brought, moved that of the last operation done before
	// this month.
	lastLine, validated, moved terms.Date
	// months counts those, of the last twelve whole ones, in which a file brought something.
	months, open int
	// securities: its bank shows a value, not a balance to check.
	securities bool
}

// accountTasks says, on today, which accounts to import, to check with the bank and to link.
func accountTasks(today terms.Date, accounts []todoAccount) (imports []ImportDue, statements []StatementDue, lines []LinesDue) {
	imports, statements, lines = []ImportDue{}, []StatementDue{}, []LinesDue{}
	// The last day of the last whole month.
	end := base.AddDays(today[:8]+"01", -1)
	for _, a := range accounts {
		if a.months >= usualMonths && a.lastLine < base.AddDays(today, -staleDays) {
			imports = append(imports, ImportDue{a.id, a.lastLine})
		}
		// Nobody has to check: only what was checked before, or is fed by files, and moved since.
		if !a.securities && (a.lastLine != "" || a.validated != "") && a.moved > a.validated && a.moved[:7] == end[:7] {
			statements = append(statements, StatementDue{a.id, string(end[:7])})
		}
		if a.open > 0 {
			lines = append(lines, LinesDue{a.id, a.open})
		}
	}
	return imports, statements, lines
}

// oneByTransfer leaves of a transfer late on both sides the one that leaves: confirming it confirms both.
func oneByTransfer(late []entries.Operation) []entries.Operation {
	leaving := map[uuid.UUID]bool{}
	for _, o := range late {
		if o.Transfer != nil && o.Amount.Amount.Sign() < 0 {
			leaving[o.Transfer.ID] = true
		}
	}
	return slices.DeleteFunc(late, func(o entries.Operation) bool {
		return o.Transfer != nil && o.Amount.Amount.Sign() > 0 && leaving[o.Transfer.ID]
	})
}

// Todo reads what is left to do on the open accounts that who may write.
func (s *Service) Todo(ctx context.Context, who store.Who) (out Todo, err error) {
	var today terms.Date
	var accounts []todoAccount
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if today, err = s.db.Day(ctx, tx); err != nil {
			return err
		}
		// The level is what is asked for, not a check: it stands without the Go checks too.
		// A movement of securities without money has no bank line. Its action tells that a file wrote
		// it: an import of one's own, or one that also wrote an operation linked by the import.
		// shortcut: a file of such movements alone, imported by another member, is not told apart from
		// an entry by hand; a column on trade would tell, when a migration is at hand.
		rows, err := tx.Query(ctx, `WITH fed AS (
				SELECT account_id, coalesce(booked_on, operated_on, value_on) AS day FROM bank_line WHERE space_id = `+base.CurSpace+`
				UNION SELECT t.account_id, t.day FROM trade t
				JOIN change_log c ON c.space_id = t.space_id AND c.object_id = t.id AND c.object = 'trade' AND c.action = 'create'
				WHERE t.space_id = `+base.CurSpace+` AND NOT t.cancelled AND c.seq IN (
					SELECT seq FROM import WHERE space_id = `+base.CurSpace+` AND state = 'done'
					UNION SELECT o.seq FROM change_log o JOIN allocation x ON x.space_id = o.space_id
						AND x.operation_id = o.object_id AND x.method = 'import'
					WHERE o.space_id = `+base.CurSpace+` AND o.object = 'operation' AND o.action = 'create'))
			SELECT a.id, coalesce(f.last::text, ''), coalesce(f.months, 0), coalesce(st.to_on::text, ''),
			coalesce((SELECT max(o.op_date)::text FROM operation o WHERE o.space_id = a.space_id AND o.account_id = a.id
				AND o.state = 'posted' AND o.op_date < $2), ''), coalesce(l.open, 0), a.type = 'invest'
			FROM account a
			JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = `+base.CurUser+` AND x.level >= $1
			LEFT JOIN account_view v ON v.space_id = a.space_id AND v.account_id = a.id AND v.user_id = `+base.CurUser+`
			LEFT JOIN (SELECT b.account_id, count(*) FILTER (WHERE true`+entries.OpenOnly+`) AS open
				FROM bank_line b WHERE b.space_id = `+base.CurSpace+` GROUP BY b.account_id) l ON l.account_id = a.id
			LEFT JOIN (SELECT account_id, max(day) AS last, count(DISTINCT date_trunc('month', day)) FILTER (
				WHERE day < $2 AND day >= $2::date - interval '12 months') AS months FROM fed GROUP BY account_id) f ON f.account_id = a.id
			LEFT JOIN (SELECT account_id, max(to_on) AS to_on FROM statement WHERE space_id = `+base.CurSpace+`
				AND state = 'done' GROUP BY account_id) st ON st.account_id = a.id
			WHERE a.space_id = `+base.CurSpace+` AND a.closed_at IS NULL
			ORDER BY coalesce(v.position, 0), a.name, a.id`, terms.LevelEdit, today[:8]+"01")
		if err != nil {
			return err
		}
		accounts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (a todoAccount, err error) {
			err = row.Scan(&a.id, &a.lastLine, &a.months, &a.validated, &a.moved, &a.open, &a.securities)
			return a, err
		})
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(accounts))
		for i, a := range accounts {
			ids[i] = a.id
		}
		if out.Loans, err = s.Loans.LoansDueTx(ctx, tx, ids, today); err != nil {
			return err
		}
		if out.Claims, err = s.Claims.LateTx(ctx, tx, ids, today); err != nil {
			return err
		}
		proposals, err := s.Reconcile.ProposalsTx(ctx, tx)
		if err != nil {
			return err
		}
		out.Transfers = len(proposals)
		doubts, _, err := s.Learnt.PendingTx(ctx, tx)
		out.Names = len(doubts)
		return err
	})
	if err != nil {
		return out, err
	}
	out.Imports, out.Statements, out.Lines = accountTasks(today, accounts)
	t, err := time.Parse(time.DateOnly, string(today))
	if err != nil {
		return out, err
	}
	out.Uncategorised = Uncategorised{From: terms.Date(t.AddDate(-1, 0, 0).Format(time.DateOnly)), Accounts: []uuid.UUID{}}
	out.Late = []entries.Operation{}
	for _, a := range accounts {
		out.Uncategorised.Accounts = append(out.Uncategorised.Accounts, a.id)
	}
	// No account chosen would select every one that is read.
	if len(accounts) == 0 {
		return out, nil
	}
	// Both are the very lists that the page opens.
	among := out.Uncategorised.Accounts
	page, err := s.Entries.ListOperations(ctx, who, entries.ListFilter{Among: among, State: "posted", Only: "uncategorised",
		From: out.Uncategorised.From, Limit: 1})
	if err != nil {
		return out, err
	}
	out.Uncategorised.Count = page.Count
	// shortcut: the 500 latest; page them if a family ever leaves more unconfirmed.
	late, err := s.Entries.ListOperations(ctx, who, entries.ListFilter{Among: among, State: "planned", To: base.AddDays(today, -1), Limit: entries.MaxLimit})
	if err != nil {
		return out, err
	}
	out.Late = oneByTransfer(late.Operations)
	slices.Reverse(out.Late)
	return out, nil
}
