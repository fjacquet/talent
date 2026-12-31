package names

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/label"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"
)

// CleanPayee accepts an empty name, which means no payee.
func CleanPayee(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", nil
	}
	clean, ok := label.Clean(name)
	if !ok {
		return "", base.Invalid("payee")
	}
	return clean, nil
}

// ResolvePayeeTx reuses a payee that the caller sees, else makes a private one of theirs. Row-level
// security hides the private ones of the others, so nothing tells that they exist. The caller gives the
// transaction of a Write and a name that CleanPayee has accepted.
func ResolvePayeeTx(ctx context.Context, tx pgx.Tx, name string) (*uuid.UUID, string, error) {
	if name == "" {
		return nil, "", nil
	}
	var id uuid.UUID
	var stored string
	err := tx.QueryRow(ctx, PayeeByName("$1"), name).Scan(&id, &stored)
	if errors.Is(err, pgx.ErrNoRows) {
		id, stored = uuid.NewV7(), name
		_, err = tx.Exec(ctx, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ("+base.CurSpace+", $1, $2, "+base.CurUser+")", id, name)
		if err == nil {
			err = TakeKnownLogosTx(ctx, tx, []uuid.UUID{id}, []string{name})
		}
	}
	if err != nil {
		return nil, "", err
	}
	return &id, stored, nil
}

// PayeeByName finds the payee that a name leads to: one of that name, else the target of a merged one.
func PayeeByName(name string) string {
	return `SELECT t.id, t.name FROM ` + payeeTargets + `
		WHERE p.space_id = ` + base.CurSpace + ` AND lower(p.name) = lower(` + name + `)
		ORDER BY ` + payeeChoice + ` LIMIT 1`
}

// PayeesByName is PayeeByName for the names of the array $1 in one join: a lookup a name scans every
// payee each time. It gives the name asked, then the id and name of its payee.
const PayeesByName = `SELECT DISTINCT ON (n.name) n.name, t.id, t.name FROM unnest($1::text[]) n(name)
	JOIN ` + payeeTargets + ` ON p.space_id = ` + base.CurSpace + ` AND lower(p.name) = lower(n.name)
	ORDER BY n.name, ` + payeeChoice

// payeeTargets is each payee p with the payee t that it stands for; payeeChoice says which p wins.
const (
	payeeTargets = `(payee p JOIN payee t ON t.space_id = p.space_id AND t.id = coalesce(p.merged_into, p.id))`
	payeeChoice  = `p.merged_into IS NOT NULL, p.shared DESC, p.owner_id = ` + base.CurUser + ` DESC, p.id`
)

// PayeeSuggestion is a payee and what its last operation had, when that one had a single line.
type PayeeSuggestion struct {
	Name     string     `json:"name"`
	Category *uuid.UUID `json:"category_id,omitempty"`
	Account  *uuid.UUID `json:"account_id,omitempty"`
	Refund   bool       `json:"refund"`
	ID       uuid.UUID  `json:"id"`
	Logo     *uuid.UUID `json:"logo,omitempty"`
	// Usual is the median expense of the payee, one per currency.
	Usual []money.Money `json:"usual,omitempty" db:"-"`
	// Income is the direction of the last operation.
	Income bool `json:"-"`
}

// SuggestPayees gives at most ten payees whose name starts with prefix, the most used first, then the
// most recent. Only the operations the caller reads count.
func (s *Service) SuggestPayees(ctx context.Context, who store.Who, prefix string) (list []PayeeSuggestion, err error) {
	if !base.Searchable(prefix) {
		return nil, base.Invalid("prefix")
	}
	prefix = norm.NFC.String(prefix)
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if list, err = s.SuggestTx(ctx, tx, prefix, 10); err != nil {
			return err
		}
		return s.usual(ctx, tx, list)
	})
	return list, err
}

// SuggestTx gives up to limit payees whose name starts with prefix, the most used first, from the
// operations the caller reads; it checks that itself. prefix is in NFC, "" takes all, and Usual is left out.
func (s *Service) SuggestTx(ctx context.Context, tx pgx.Tx, prefix string, limit int) ([]PayeeSuggestion, error) {
	// Two payees may share a name: they are one suggestion.
	rows, err := tx.Query(ctx, `WITH used AS (
			  SELECT lower(p.name) AS key, count(*) AS n, max(o.op_date) AS day,
			    (array_agg(o.id ORDER BY o.op_date DESC, o.id DESC))[1] AS last,
			    (array_agg(p.name ORDER BY o.op_date DESC, o.id DESC))[1] AS name,
			    (array_agg(p.id ORDER BY o.op_date DESC, o.id DESC))[1] AS payee
			  FROM payee p JOIN operation o ON o.space_id = p.space_id AND o.payee_id = p.id
			  WHERE p.space_id = `+base.CurSpace+` AND strpos(`+base.Fold("p.name")+`, `+base.Fold("$1")+`) = 1
			    AND o.state <> 'cancelled' `+s.db.Readable("o")+`
			  GROUP BY lower(p.name) ORDER BY n DESC, day DESC, key LIMIT `+strconv.Itoa(limit)+`)
			SELECT used.name,
			  CASE WHEN l.n = 1 THEN l.category_id END,
			  CASE WHEN l.n = 1 THEN o.account_id END,
			  l.n = 1 AND l.refund, used.payee, g.id, o.amount > 0
			FROM used
			LEFT JOIN logo g ON g.space_id = `+base.CurSpace+` AND g.payee_id = used.payee
			JOIN operation o ON o.space_id = `+base.CurSpace+` AND o.id = used.last
			CROSS JOIN LATERAL (SELECT count(*) AS n, (array_agg(category_id))[1] AS category_id, bool_or(refund) AS refund
			  FROM split WHERE space_id = o.space_id AND operation_id = o.id) l
			ORDER BY used.n DESC, used.day DESC, used.key`, prefix)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[PayeeSuggestion])
	if err != nil {
		return nil, err
	}
	// A category given for once is not offered again: the known names speak then.
	once, err := OnceTx(ctx, tx)
	for i, p := range list {
		sense := "expense"
		if p.Income {
			sense = "income"
		}
		if p.Category != nil && once.Has(sense, p.Name, *p.Category) {
			list[i].Category, list[i].Refund = nil, false
		}
	}
	return list, err
}

// usual sets on each payee the median of its last 12 posted expenses that the caller reads, per
// currency, from five of them on. Payees of one name are one, as in SuggestTx; a merge moves operations.
func (s *Service) usual(ctx context.Context, tx pgx.Tx, list []PayeeSuggestion) error {
	of := map[string]*PayeeSuggestion{}
	names := []string{}
	for i := range list {
		of[list[i].Name] = &list[i]
		names = append(names, list[i].Name)
	}
	// The two middle amounts, the same one of an odd count: their mean is the median.
	rows, err := tx.Query(ctx, `WITH last AS (
			  SELECT n.name, o.currency, -o.amount AS a,
			    row_number() OVER (PARTITION BY n.name, o.currency ORDER BY o.op_date DESC, o.id DESC) AS r
			  FROM unnest($1::text[]) n(name)
			  JOIN payee p ON p.space_id = `+base.CurSpace+` AND lower(p.name) = lower(n.name)
			  JOIN operation o ON o.space_id = p.space_id AND o.payee_id = p.id
			  WHERE o.state = 'posted' AND o.amount < 0 `+s.db.Readable("o")+`
			    AND NOT EXISTS (SELECT FROM split x WHERE x.space_id = o.space_id AND x.operation_id = o.id AND x.kind <> 'category'))
			SELECT name, currency, ((percentile_disc(0.5) WITHIN GROUP (ORDER BY a)
			  + percentile_disc(0.5) WITHIN GROUP (ORDER BY a DESC)) / 2)::text
			FROM last WHERE r <= 12 GROUP BY name, currency HAVING count(*) >= 5 ORDER BY name, currency`, names)
	if err != nil {
		return err
	}
	var name, currency, median string
	_, err = pgx.ForEachRow(rows, []any{&name, &currency, &median}, func() error {
		var x apd.Decimal
		if _, _, err := base.Exact.SetString(&x, median); err != nil {
			return err
		}
		m, err := money.Round(x, currency)
		of[name].Usual = append(of[name].Usual, m)
		return err
	})
	return err
}
