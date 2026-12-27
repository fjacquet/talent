package ledger

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/fjacquet/talent/statement"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// The preview matches the known labels in Go: as GuessCategory does in the database.
func TestPreviewGuessesAsGuessCategory(t *testing.T) {
	db := testdb.New(t)
	s, family, ctx := New(db.App, time.Now), testdb.Seed(t, db), context.Background()
	for _, l := range []KnownLabel{
		{"word", "both", "shop", family.Food}, {"word", "both", "corner shop", family.Fees},
		{"name", "expense", "Corner Shop", family.Fees}, {"name", "income", "Éva Dupont", family.Food},
		{"word", "both", "fee", family.Fees},
	} {
		if err := s.SetKnownLabel(ctx, family.Alice, l); err != nil {
			t.Fatal(err)
		}
	}
	var rules []knownRule
	if err := s.read(ctx, family.Alice, func(tx pgx.Tx) error {
		d := &importDraft{}
		err := d.loadRules(ctx, tx)
		rules = d.rules
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"corner shop", "CORNER  SHOP", "the corner shop 12", "shopping", "a shop", "eva dupont", "Eva Dupont fee", "nothing"} {
		g, err := s.GuessCategory(ctx, family.Alice, text)
		if err != nil {
			t.Fatal(err)
		}
		for sense, want := range map[string]any{"expense": g.Expense, "income": g.Income} {
			got := guessKnown(rules, text, sense)
			if w := want.(*uuid.UUID); (got == nil) != (w == nil) || got != nil && *got != *w {
				t.Errorf("%q %s: %v, the database says %v", text, sense, got, w)
			}
		}
	}
}

// The ends of an export come from its balances, whatever the order of its rows; a broken chain has no
// sure end, and none is compared.
func TestBalancesOfAnExport(t *testing.T) {
	row := func(amount, balance string) statement.Row {
		b := decimal.RequireFromString(balance)
		return statement.Row{BookedOn: "2026-01-02", Amount: decimal.RequireFromString(amount), Balance: &b}
	}
	for name, c := range map[string]struct {
		rows             []statement.Row
		opening, closing string
	}{
		"any order":     {[]statement.Row{row("-5", "85"), row("-10", "90")}, "100.00", "85.00"},
		"back to start": {[]statement.Row{row("-10", "90"), row("10", "100")}, "100.00", "100.00"},
		"broken":        {[]statement.Row{row("-10", "90"), row("-5", "40")}, "100.00", ""},
	} {
		opening, closing := balances(c.rows, "CHF")
		text := func(m *money.Money) string {
			if m == nil {
				return ""
			}
			return m.String()
		}
		if text(opening) != c.opening || text(closing) != c.closing {
			t.Errorf("%s: %q to %q", name, text(opening), text(closing))
		}
	}
}
