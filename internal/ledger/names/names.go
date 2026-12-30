// Package names holds what the family calls things: categories, payees, their aliases, the names it knows
// and the sites of merchants.
package names

import "github.com/fjacquet/talent/internal/ledger/internal/base"

// Service reads and writes the names, on behalf of someone.
type Service struct {
	db        *base.DB
	starting  []StartingCategory
	merchants []merchant
}

// New returns the service with the categories and the brands that come with the program.
func New(db *base.DB) (*Service, error) {
	s := &Service{db: db}
	if err := s.UseCategories(DefaultCategories); err != nil {
		return nil, err
	}
	if err := s.UseMerchants(defaultMerchants); err != nil {
		return nil, err
	}
	return s, nil
}
