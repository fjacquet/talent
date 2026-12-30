package ledger

import (
	"slices"
	"testing"
	"uuid"
)

func TestKnownLabelsOfFiles(t *testing.T) {
	food, car := uuid.NewV7(), uuid.NewV7()
	ids := categoryNames{}
	ids.know("Food", food)
	ids.know("Car", car)
	ids.know("food", car) // the first of a name keeps it
	listed := []StartingCategory{{Name: "Food", Keywords: []string{"Bakery", "bakery", "?"}}}
	rows, words, named, unknown := knownLabels(listed, map[string]map[string]string{
		"expense": {"B Shop": "Car", "A Shop": "food", "a-shop": "Car", "C": "Boat", "D": uncategorized},
		"income":  {"A Shop": "Food"},
	}, ids)
	if words != 1 || named != 3 || !slices.Equal(unknown, []UnknownLabel{{"C", "Boat"}}) {
		t.Errorf("%d words, %d names, %v", words, named, unknown)
	}
	// Words first, then the names of each sense in order.
	if want := []string{"bakery", "a shop", "b shop", "a shop"}; !slices.Equal(rows.labels, want) {
		t.Errorf("labels %q", rows.labels)
	}
	if !slices.Equal(rows.categories, []uuid.UUID{food, food, car, food}) || !slices.Equal(rows.senses, []string{"both", "expense", "expense", "income"}) {
		t.Errorf("%v %v", rows.categories, rows.senses)
	}
	if none, _, _, _ := knownLabels(nil, nil, ids); none.labels != nil {
		t.Errorf("nothing: %v", none.labels)
	}
}
