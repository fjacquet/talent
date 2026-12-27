package ledger

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The starting categories. child puts one under the last top-level entry before it, whose color it takes.
var startingCategories = []struct {
	fr, en, sense string
	child         bool
	icon, color   string
}{
	{"Alimentation", "Food", "expense", false, "shopping-basket", "green"},
	{"Courses", "Groceries", "expense", true, "shopping-basket", ""},
	{"Restaurants", "Eating out", "expense", true, "utensils", ""},
	{"Logement", "Home", "expense", false, "house", "blue"},
	{"Loyer et crédit", "Rent and mortgage", "expense", true, "key-round", ""},
	{"Énergie et eau", "Energy and water", "expense", true, "zap", ""},
	{"Transports", "Transport", "expense", false, "train-front", "indigo"},
	{"Santé", "Health", "expense", false, "heart-pulse", "red"},
	{"Assurances", "Insurance", "expense", false, "shield", "teal"},
	{"Loisirs", "Leisure", "expense", false, "clapperboard", "purple"},
	{"Voyages", "Travel", "expense", true, "plane", ""},
	{"Impôts", "Taxes", "expense", false, "landmark", "amber"},
	{"Frais bancaires", "Bank fees", "expense", false, "receipt", "slate"},
	{"Cadeaux", "Gifts", "both", false, "gift", "pink"},
	{"Salaire", "Salary", "income", false, "briefcase", "green"},
	{"Autres revenus", "Other income", "income", false, "coins", "orange"},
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
		var top Category
		for _, x := range startingCategories {
			c := Category{ID: uuid.NewV7(), Name: x.en, Sense: x.sense, Icon: x.icon, Color: x.color}
			if language == "fr" {
				c.Name = x.fr
			}
			if x.child {
				parent := top.ID
				c.Parent, c.Color = &parent, top.Color
			} else {
				top = c
			}
			if err := addCategory(ctx, tx, seq, c); err != nil {
				return err
			}
		}
		return nil
	})
}
