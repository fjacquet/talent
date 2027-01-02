package names

import (
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
)

// camt-csv ships the same categories, under the same names.
func TestStartingCategoriesAreTheSharedOnes(t *testing.T) {
	list, err := ReadCategories(DefaultCategories)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range list {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	if want := slices.Sorted(slices.Values(payee.Categories())); !slices.Equal(names, want) {
		t.Errorf("categories.yaml names %q, want %q", names, want)
	}
}

func TestFixed(t *testing.T) {
	s, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	id := func() uuid.UUID { return uuid.NewV7() }
	housing, heating, refused, garden, food, club := id(), id(), id(), id(), id(), id()
	got := s.Fixed([]Category{
		{ID: housing, Name: "Housing"}, {ID: heating, Name: "Heating", Parent: &housing},
		{ID: refused, Name: "Impôts", Fixed: &no}, {ID: garden, Name: "Garden", Parent: &refused},
		{ID: food, Name: "Courses"}, {ID: club, Name: "Club", Parent: &food, Fixed: &yes},
	})
	want := map[uuid.UUID]bool{housing: true, heating: true, refused: false, garden: false, food: false, club: true}
	if !maps.Equal(got, want) {
		t.Errorf("fixed = %v, want %v", got, want)
	}
}
