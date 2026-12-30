package entries

import (
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/terms"
)

// ScheduleRef says which occurrence of which series an operation is. It is computed for who asks and
// never kept in the history.
type ScheduleRef struct {
	ID uuid.UUID `json:"id"`
	// Day is the day of the rule, which the operation may have left.
	Day    terms.Date `json:"day"`
	Remind int        `json:"remind_days"`
	// Apart: still planned, and no longer what the series writes.
	Apart bool `json:"apart,omitempty"`
}
