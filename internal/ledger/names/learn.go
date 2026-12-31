package names

import (
	"context"
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// What the family learns from a category that a person chooses.

// Learnt is a payee, a direction and the category chosen for them.
type Learnt struct {
	Payee, Sense string
	Category     uuid.UUID
}

// Lesson is what the choice of category for amount of payee teaches: nothing without a payee, or for money
// that goes the other way than the category, such as a refund.
func Lesson(payee string, amount money.Money, category Category) (Learnt, bool) {
	sense := "expense"
	if amount.Amount.Sign() > 0 {
		sense = "income"
	}
	return Learnt{payee, sense, category.ID}, payee != "" && (category.Sense == sense || category.Sense == "both")
}

// Lacks reports that LearnTx would add l: the list does not give its category, has no such name, and can
// keep this one.
func (k *KnownNames) Lacks(l Learnt) bool {
	_, err := KnownLabel{Kind: "name", Sense: l.Sense, Label: l.Payee}.key()
	got := k.Guess(l.Sense, l.Payee)
	return err == nil && k.Exact(l.Sense, l.Payee) == nil && (got == nil || *got != l.Category)
}

// LearnTx adds the names that the list does not already give their category. A name that is there stays
// as it is, and one that cannot be kept teaches nothing.
func LearnTx(ctx context.Context, tx pgx.Tx, list []Learnt) error {
	if len(list) == 0 {
		return nil
	}
	known, err := LoadKnownTx(ctx, tx)
	if err != nil {
		return err
	}
	for _, l := range list {
		if !known.Lacks(l) {
			continue
		}
		key, err := KnownLabel{Kind: "name", Sense: l.Sense, Label: l.Payee}.key()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, insertKnown+"NOTHING", key.kind, key.sense, key.label, strings.TrimSpace(l.Payee), l.Category); err != nil {
			return err
		}
	}
	return nil
}
