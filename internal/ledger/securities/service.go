// Package securities holds what the accounts keep besides money: holdings, their movements and prices, the
// quotes asked for them and the market indices.
package securities

import (
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/quotes"
)

// Service writes and reads the securities of the books. It is only ever held by pointer: it carries the state
// of what runs in the background.
type Service struct {
	db       *base.DB
	accounts *accounts.Service
	names    *names.Service
	entries  *entries.Service

	// Quotes is where the closes of what is held come from; nil asks nothing outside. Log gets what fails
	// in the background, never a symbol.
	Quotes quotes.Source
	Log    *slog.Logger

	quoting atomic.Bool
	asking  sync.WaitGroup
	// choosing holds who has a run of ChooseQuotes; tried, the day a holding was last searched.
	choosing, tried sync.Map

	markets MarketState
	indices []Index
}

// New returns the service; it fails when the file of the market indices does not read.
func New(db *base.DB, a *accounts.Service, n *names.Service, e *entries.Service) (*Service, error) {
	indices, err := ReadIndices(DefaultIndices)
	if err != nil {
		return nil, err
	}
	return &Service{db: db, accounts: a, names: n, entries: e, indices: indices}, nil
}
