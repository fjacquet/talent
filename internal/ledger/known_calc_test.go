package ledger

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"go.yaml.in/yaml/v3"
)

func TestReadKnownNamesWhatIsWrong(t *testing.T) {
	for field, files := range map[string]KnownFiles{
		"categories": {Categories: "[", Creditors: "["},
		"creditors":  {Creditors: "[", Debtors: "["},
		"debtors":    {Debtors: "[", Sites: "["},
		"sites":      {Sites: "["},
		"":           {Creditors: "{}"},
	} {
		var rule *ErrRule
		if _, err := readKnown(files); !errors.As(err, &rule) || rule.Field != field {
			t.Errorf("%q: %v", field, err)
		}
	}
}

func TestKnownLabelsOfFiles(t *testing.T) {
	food, car := uuid.NewV7(), uuid.NewV7()
	ids := categoryNames{}
	ids.know("Food", food)
	ids.know("Car", car)
	ids.know("food", car) // the first of a name keeps it
	listed := []startingCategory{{Name: "Food", Keywords: []string{"Bakery", "bakery", "?"}}}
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

func TestExportedKnownFiles(t *testing.T) {
	food, car, fun := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	categories := []Category{{ID: car, Name: "Car"}, {ID: food, Name: "Food"}, {ID: fun, Name: "Fun"}}
	labels := []KnownLabel{{Label: "bread", Category: food}, {Label: "parking", Category: car}, {Label: "cake", Category: food}}
	if got := namesFile(categories, labels); len(got) != 3 || got["cake"] != "Food" {
		t.Errorf("%v", got)
	}
	list := wordsFile(categories, labels).Categories
	var order []string
	for _, c := range list {
		order = append(order, c.Name+":"+strings.Join(c.Keywords, ","))
	}
	// By their first word; one without a word comes after.
	if want := []string{"Food:bread,cake", "Car:parking", "Fun:"}; !slices.Equal(order, want) {
		t.Errorf("%q", order)
	}
	if text, err := yaml.Marshal(wordsFile(nil, nil)); err != nil || string(text) != "categories: []\n" {
		t.Errorf("%q %v", text, err)
	}
}
