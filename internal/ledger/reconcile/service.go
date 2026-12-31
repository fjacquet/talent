// Package reconcile finds the transfers whose two sides are in the books and are not tied, and ties those
// that a person accepts. Nothing is found or written without them.
package reconcile

import (
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// Service reads what may be tied, and ties it, always on behalf of someone.
type Service struct {
	db      *base.DB
	entries *entries.Service
}

// New returns the service on db; e writes the operations.
func New(db *base.DB, e *entries.Service) *Service { return &Service{db: db, entries: e} }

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
}

// Proposal is a side that leaves an account, with those that may be its arrival.
type Proposal struct {
	// Kind is "link", or "fee" when what is missing on arrival would be a fee.
	Kind string `json:"kind"`
	// Sure: one pair is possible, and its two sides are transfers already.
	Sure  bool    `json:"sure"`
	Left  Shown   `json:"left"`
	Right []Shown `json:"right"`
	// Fee is what is missing, of the one arrival of a "fee".
	Fee *money.Money `json:"fee,omitempty"`
	// Locked is the account whose validated statement must be unlocked first.
	Locked *uuid.UUID `json:"locked_account_id,omitempty"`
}
