// Package reconcile finds the transfers whose two sides are in the books and are not tied, and ties those
// that a person accepts. Nothing is found or written without them.
package reconcile

import (
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// Service reads what may be tied, and ties it, always on behalf of someone.
type Service struct {
	db      *base.DB
	entries *entries.Service
	// securities corrects what a trade cost.
	securities *securities.Service
}

// New returns the service on db; e writes the operations, sec the movements.
func New(db *base.DB, e *entries.Service, sec *securities.Service) *Service {
	return &Service{db: db, entries: e, securities: sec}
}

// Shown is one side as a screen says it.
type Shown struct {
	ID       uuid.UUID   `json:"operation_id"`
	Version  int         `json:"version"`
	Account  uuid.UUID   `json:"account_id"`
	Date     terms.Date  `json:"date"`
	Amount   money.Money `json:"amount"`
	Payee    string      `json:"payee,omitempty"`
	Category *uuid.UUID  `json:"category_id,omitempty"`
	// Awaiting: a transfer already, whose other side is missing.
	Awaiting bool `json:"awaiting,omitempty"`
	// Trade is "buy" or "sell" for the money of a movement; Payee is then the name of its holding.
	Trade string `json:"trade,omitempty"`
}

// Proposal is a side that leaves an account, with those that may be its arrival.
type Proposal struct {
	// Kind is "link", "fee" when what is missing on arrival would be a fee, or "trade" when Left is a trade of
	// crypto and Right what may have paid it.
	Kind string `json:"kind"`
	// Sure: one pair is possible, and its two sides are transfers already.
	Sure  bool    `json:"sure"`
	Left  Shown   `json:"left"`
	Right []Shown `json:"right"`
	// Fee is what is missing, of the one arrival of a "fee"; of a "trade", the fee that the bank had within its
	// amount and that the books count on top.
	Fee *money.Money `json:"fee,omitempty"`
	// Locked is the account whose validated statement must be unlocked first.
	Locked *uuid.UUID `json:"locked_account_id,omitempty"`
	// NotMine: only who imported the trade may correct its fee.
	NotMine bool `json:"not_mine,omitempty"`
}
