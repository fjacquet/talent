package ledger

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The starting categories. child puts one under the last top-level entry before it.
var startingCategories = []struct {
	fr, en, sense string
	child         bool
}{
	{"Alimentation", "Food", "expense", false},
	{"Courses", "Groceries", "expense", true},
	{"Restaurants", "Eating out", "expense", true},
	{"Logement", "Home", "expense", false},
	{"Loyer et crédit", "Rent and mortgage", "expense", true},
	{"Énergie et eau", "Energy and water", "expense", true},
	{"Transports", "Transport", "expense", false},
	{"Santé", "Health", "expense", false},
	{"Assurances", "Insurance", "expense", false},
	{"Loisirs", "Leisure", "expense", false},
	{"Voyages", "Travel", "expense", true},
	{"Impôts", "Taxes", "expense", false},
	{"Frais bancaires", "Bank fees", "expense", false},
	{"Cadeaux", "Gifts", "both", false},
	{"Salaire", "Salary", "income", false},
	{"Autres revenus", "Other income", "income", false},
}

// SeedCategories gives a space without any category the starting ones, in "fr" or "en".
func (s *Service) SeedCategories(ctx context.Context, who store.Who, language string) error {
	if language != "fr" && language != "en" {
		return invalid("language")
	}
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		var some bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+curSpace+")").Scan(&some)
		if err != nil || some {
			return err
		}
		var top uuid.UUID
		for _, x := range startingCategories {
			c := Category{ID: uuid.NewV7(), Name: x.en, Sense: x.sense}
			if language == "fr" {
				c.Name = x.fr
			}
			if x.child {
				parent := top
				c.Parent = &parent
			} else {
				top = c.ID
			}
			if err := addCategory(ctx, tx, seq, c); err != nil {
				return err
			}
		}
		return nil
	})
}
