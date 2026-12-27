package ledger

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrNotFound: missing, or not the caller's to know. Never tell the two apart.
	ErrNotFound = errors.New("not_found")
	// ErrForbidden: the caller sees the account but lacks the level.
	ErrForbidden = errors.New("forbidden")
	// ErrNotAdmin: a member who asks for what an administrator alone does.
	ErrNotAdmin = errors.New("admin_required")
	// ErrGone: an id that was deleted.
	ErrGone = errors.New("gone")
)

// ErrConflict is a refusal that comes from the present state. Current is what a version conflict shows.
type ErrConflict struct {
	Code    string
	Current any
}

func (e *ErrConflict) Error() string { return e.Code }

// ErrRule is a value that a rule of the books refuses; Field names the input at fault, if known.
type ErrRule struct{ Code, Field string }

func (e *ErrRule) Error() string { return e.Code }

func invalid(field string) error { return &ErrRule{"invalid_request", field} }
func conflict(code string) error { return &ErrConflict{Code: code} }

// otherSide is the refusal of a change on one side that the books do not accept of the transfer: the
// reason may be on a side out of sight, so none is given.
func otherSide(err error) error {
	var rule *ErrRule
	if errors.As(err, &rule) && rule.Code == "transfer_invalid" {
		return conflict("transfer_other_side")
	}
	return err
}

// translate is the one place where a refusal of the database gets its code. Anything not listed
// stays as it is: a failure, which the API reveals nothing about.
func translate(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	switch pg.Message {
	case "not_found":
		return ErrNotFound
	case "amount_scale", "amount_range", "before_opening", "category_depth", "category_replacement",
		"operation_unbalanced", "transfer_invalid",
		"allocation_sum", "operation_linked",
		"period_locked", "opening_locked", "merge_private":
		return &ErrRule{Code: pg.Message}
	case "account_closed", "last_admin", "last_holder", "operation_locked", "category_has_children", "id_unavailable",
		"statement_locked", "statement_not_last", "statement_gap":
		return conflict(pg.Message)
	}
	switch pg.ConstraintName {
	case "category_space_id_parent_id_fkey":
		return invalid("parent_id")
	case "split_space_id_category_id_fkey":
		return invalid("category_id")
	// An id that exists, seen or not.
	case "operation_pkey", "schedule_pkey", "trade_pkey", "holding_pkey":
		return conflict("id_reused")
	case "statement_one_draft":
		return conflict("statement_draft")
	case "budget_line_one":
		return conflict("budget_line_taken")
	case "budget_share_space_id_user_id_fkey":
		return invalid("user_ids")
	}
	// A row that row-level security does not let the caller write.
	if pg.Code == "42501" && strings.HasPrefix(pg.Message, "new row violates row-level security") {
		return ErrNotFound
	}
	return err
}

// hasOperations reports the foreign key to an account and its currency from its operations, from
// its bank lines or from its statements.
func hasOperations(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.ConstraintName == "operation_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "bank_line_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "statement_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "trade_space_id_holding_id_account_id_currency_fkey")
}
