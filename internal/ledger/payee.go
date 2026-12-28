package ledger

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/label"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"
)

// cleanPayee accepts an empty name, which means no payee.
func cleanPayee(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", nil
	}
	clean, ok := label.Clean(name)
	if !ok {
		return "", invalid("payee")
	}
	return clean, nil
}

// resolvePayee reuses a payee that the caller sees, else makes a private one of theirs. Row-level
// security hides the private ones of the others, so nothing tells that they exist.
func resolvePayee(ctx context.Context, tx pgx.Tx, name string) (*uuid.UUID, string, error) {
	if name == "" {
		return nil, "", nil
	}
	var id uuid.UUID
	var stored string
	err := tx.QueryRow(ctx, payeeByName("$1"), name).Scan(&id, &stored)
	if errors.Is(err, pgx.ErrNoRows) {
		id, stored = uuid.NewV7(), name
		_, err = tx.Exec(ctx, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ("+curSpace+", $1, $2, "+curUser+")", id, name)
		if err == nil {
			err = takeKnownLogos(ctx, tx, []uuid.UUID{id}, []string{name})
		}
	}
	if err != nil {
		return nil, "", err
	}
	return &id, stored, nil
}

// payeeByName finds the payee that a name leads to: one of that name, else the target of a merged one.
func payeeByName(name string) string {
	return `SELECT t.id, t.name FROM ` + payeeTargets + `
		WHERE p.space_id = ` + curSpace + ` AND lower(p.name) = lower(` + name + `)
		ORDER BY ` + payeeChoice + ` LIMIT 1`
}

// payeesByName is payeeByName for the names of the array $1 in one join: a lookup a name scans every
// payee each time. It gives the name asked, then the id and name of its payee.
const payeesByName = `SELECT DISTINCT ON (n.name) n.name, t.id, t.name FROM unnest($1::text[]) n(name)
	JOIN ` + payeeTargets + ` ON p.space_id = ` + curSpace + ` AND lower(p.name) = lower(n.name)
	ORDER BY n.name, ` + payeeChoice

// payeeTargets is each payee p with the payee t that it stands for; payeeChoice says which p wins.
const (
	payeeTargets = `(payee p JOIN payee t ON t.space_id = p.space_id AND t.id = coalesce(p.merged_into, p.id))`
	payeeChoice  = `p.merged_into IS NOT NULL, p.shared DESC, p.owner_id = ` + curUser + ` DESC, p.id`
)

// PayeeSuggestion is a payee and what its last operation had, when that one had a single line.
type PayeeSuggestion struct {
	Name     string     `json:"name"`
	Category *uuid.UUID `json:"category_id,omitempty"`
	Account  *uuid.UUID `json:"account_id,omitempty"`
	Refund   bool       `json:"refund"`
	ID       uuid.UUID  `json:"id"`
	Logo     *uuid.UUID `json:"logo,omitempty"`
}

// SuggestPayees gives at most ten payees whose name starts with prefix, the most used first, then the
// most recent. Only the operations the caller reads count.
func (s *Service) SuggestPayees(ctx context.Context, who store.Who, prefix string) (list []PayeeSuggestion, err error) {
	if !searchable(prefix) {
		return nil, invalid("prefix")
	}
	prefix = norm.NFC.String(prefix)
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		list, err = s.suggest(ctx, tx, prefix, 10)
		return err
	})
	return list, err
}

func (s *Service) suggest(ctx context.Context, tx pgx.Tx, prefix string, limit int) ([]PayeeSuggestion, error) {
	// Two payees may share a name: they are one suggestion.
	rows, err := tx.Query(ctx, `WITH used AS (
			  SELECT lower(p.name) AS key, count(*) AS n, max(o.op_date) AS day,
			    (array_agg(o.id ORDER BY o.op_date DESC, o.id DESC))[1] AS last,
			    (array_agg(p.name ORDER BY o.op_date DESC, o.id DESC))[1] AS name,
			    (array_agg(p.id ORDER BY o.op_date DESC, o.id DESC))[1] AS payee
			  FROM payee p JOIN operation o ON o.space_id = p.space_id AND o.payee_id = p.id
			  WHERE p.space_id = `+curSpace+` AND strpos(`+fold("p.name")+`, `+fold("$1")+`) = 1
			    AND o.state <> 'cancelled' `+s.readable("o")+`
			  GROUP BY lower(p.name) ORDER BY n DESC, day DESC, key LIMIT `+strconv.Itoa(limit)+`)
			SELECT used.name,
			  CASE WHEN l.n = 1 THEN l.category_id END,
			  CASE WHEN l.n = 1 THEN o.account_id END,
			  l.n = 1 AND l.refund, used.payee, g.id
			FROM used
			LEFT JOIN logo g ON g.space_id = `+curSpace+` AND g.payee_id = used.payee
			JOIN operation o ON o.space_id = `+curSpace+` AND o.id = used.last
			CROSS JOIN LATERAL (SELECT count(*) AS n, (array_agg(category_id))[1] AS category_id, bool_or(refund) AS refund
			  FROM split WHERE space_id = o.space_id AND operation_id = o.id) l
			ORDER BY used.n DESC, used.day DESC, used.key`, prefix)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[PayeeSuggestion])
}
