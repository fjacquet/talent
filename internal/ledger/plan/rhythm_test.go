package plan

import (
	"maps"
	"testing"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/names"
)

func TestRhythm(t *testing.T) {
	rent, food, fun, treats := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	categories := []names.Category{{ID: rent}, {ID: food}, {ID: fun}, {ID: treats, Parent: &food}}
	fixed := map[uuid.UUID]bool{rent: true}
	const end = 100
	var sums []monthSum
	add := func(month int, category *uuid.UUID, loan bool, total int64) {
		sums = append(sums, monthSum{"CHF", month, category, loan, *apd.New(total, 0)})
	}
	for m := end - 6; m < end; m++ {
		add(m, &rent, false, 1000)
		add(m, nil, true, 200)
		add(m, nil, false, 5)
		add(m, &fun, false, 100)
		add(m, &food, false, 400)
	}
	// Under its mother, 90 more a month lately: 400 to 490. Fun rises by less than 20, the rent is fixed.
	for m := end - 3; m < end; m++ {
		add(m, &treats, false, 90)
		add(m, &fun, false, 19)
		add(m, &rent, false, 500)
	}
	// Before the first whole month, and in another currency.
	add(end-7, &food, false, 9999)
	sums = append(sums, monthSum{"EUR", end - 1, &food, false, *apd.New(9999, 0)})

	got, err := rhythm("CHF", 6, end, apd.New(12345, -1), sums, categories, fixed)
	if err != nil {
		t.Fatal(err)
	}
	if got.AtHand.String() != "1234.50" || got.Fixed.String() != "1250.00" || got.Loans.String() != "200.00" || got.Adjustable.String() != "559.50" {
		t.Errorf("at hand %s, fixed %s, loans %s, adjustable %s", got.AtHand.String(), got.Fixed.String(), got.Loans.String(), got.Adjustable.String())
	}
	if len(got.Rising) != 1 || got.Rising[0].Category != food || got.Rising[0].Before.String() != "400.00" || got.Rising[0].Now.String() != "490.00" {
		t.Errorf("rising %+v", got.Rising)
	}
	if few, err := rhythm("CHF", 2, end, apd.New(1, 0), sums, categories, fixed); err != nil || few.Fixed != nil || len(few.Rising) != 0 {
		t.Errorf("two months are no average: %+v %v", few, err)
	}
	if five, err := rhythm("CHF", 5, end, apd.New(1, 0), sums, categories, fixed); err != nil || five.Fixed == nil || len(five.Rising) != 0 {
		t.Errorf("five months compare nothing: %+v %v", five, err)
	}
}

func TestFixed(t *testing.T) {
	s, err := names.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	id := func() uuid.UUID { return uuid.NewV7() }
	housing, heating, refused, garden, food, club := id(), id(), id(), id(), id(), id()
	got := s.Fixed([]names.Category{
		{ID: housing, Name: "Housing"}, {ID: heating, Name: "Heating", Parent: &housing},
		{ID: refused, Name: "Impôts", Fixed: &no}, {ID: garden, Name: "Garden", Parent: &refused},
		{ID: food, Name: "Courses"}, {ID: club, Name: "Club", Parent: &food, Fixed: &yes},
	})
	want := map[uuid.UUID]bool{housing: true, heating: true, refused: false, garden: false, food: false, club: true}
	if !maps.Equal(got, want) {
		t.Errorf("fixed = %v, want %v", got, want)
	}
}
