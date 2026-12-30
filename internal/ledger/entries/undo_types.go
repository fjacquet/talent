package entries

import (
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// What an undo preview says of what it would take back.

// UndoOperation is the operation an undo acts on, in short.
type UndoOperation struct {
	ID      uuid.UUID   `json:"id"`
	Account uuid.UUID   `json:"account_id"`
	Amount  money.Money `json:"amount"`
	Payee   string      `json:"payee,omitempty"`
	Date    terms.Date  `json:"date"`
}

// UndoPreview is the next action the caller can take back. Without ActionRef there is none. Reason says
// in general terms why it is not possible.
type UndoPreview struct {
	ActionRef uuid.UUID      `json:"action_ref,omitzero"`
	Action    string         `json:"action,omitempty"`
	Possible  bool           `json:"possible"`
	Reason    string         `json:"reason,omitempty"`
	Operation *UndoOperation `json:"operation,omitempty"`
	// Import is set when the action is an import: the undo takes back all of it, not only Operation.
	Import *UndoneImport `json:"import,omitempty"`
	// Schedule is set when the action is on a series, which goes back with what it wrote.
	Schedule *UndoneSchedule `json:"schedule,omitempty"`
	// Merge is set when the action is a merge.
	Merge *UndoneMerge `json:"merge,omitempty"`
	// Trade is set when the action is on a movement of securities.
	Trade *UndoneTrade `json:"trade,omitempty"`
	// Restores is what will be there after the undo, one per operation; an operation that will
	// disappear is not in it.
	Restores []Operation `json:"restores,omitempty"`
}

// UndoneImport is the import an undo would take back.
type UndoneImport struct {
	ID         uuid.UUID `json:"id"`
	FileName   string    `json:"file_name"`
	Operations int       `json:"operations"`
}

// UndoneSchedule is the series an undo acts on, in short. Action is "create", "update" or "delete".
type UndoneSchedule struct {
	ID     uuid.UUID   `json:"id"`
	Action string      `json:"action"`
	Payee  string      `json:"payee,omitempty"`
	Amount money.Money `json:"amount"`
}

// UndoneMerge is the merge an undo would take back.
type UndoneMerge struct {
	Kind string `json:"kind"`
	From string `json:"from"`
	Into string `json:"into"`
	// The names of a starting category in each language, as Category has them.
	FromNames map[string]string `json:"from_names,omitempty"`
	IntoNames map[string]string `json:"into_names,omitempty"`
}

// UndoneTrade is the movement an undo acts on, in short.
type UndoneTrade struct {
	Name     string     `json:"name"`
	Kind     string     `json:"kind"`
	Day      terms.Date `json:"day"`
	Quantity string     `json:"quantity"`
}
