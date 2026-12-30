package base

import (
	"errors"
	"strings"

	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5/pgconn"
)

// Invalid is the refusal of a value of the request, naming its field.
func Invalid(field string) error { return &terms.ErrRule{Code: "invalid_request", Field: field} }

// Conflict is a refusal that comes from the present state, by its code.
func Conflict(code string) error { return &terms.ErrConflict{Code: code} }

// OtherSide is the refusal of a change on one side that the books do not accept of the transfer: the
// reason may be on a side out of sight, so none is given.
func OtherSide(err error) error {
	var rule *terms.ErrRule
	if errors.As(err, &rule) && rule.Code == "transfer_invalid" {
		return Conflict("transfer_other_side")
	}
	return err
}

// Translate is the one place where a refusal of the database gets its code. Anything not listed
// stays as it is: a failure, which the API reveals nothing about.
func Translate(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	switch pg.Message {
	case "not_found":
		return terms.ErrNotFound
	case "amount_scale", "amount_range", "before_opening", "category_depth", "category_replacement",
		"operation_unbalanced", "transfer_invalid",
		"allocation_sum", "operation_linked",
		"period_locked", "opening_locked", "merge_private":
		return &terms.ErrRule{Code: pg.Message}
	case "account_closed", "last_admin", "last_holder", "operation_locked", "category_has_children", "id_unavailable",
		"statement_locked", "statement_not_last", "statement_gap":
		return Conflict(pg.Message)
	}
	switch pg.ConstraintName {
	case "category_space_id_parent_id_fkey":
		return Invalid("parent_id")
	case "split_space_id_category_id_fkey":
		return Invalid("category_id")
	// An id that exists, seen or not.
	case "operation_pkey", "schedule_pkey", "trade_pkey", "holding_pkey":
		return Conflict("id_reused")
	case "statement_one_draft":
		return Conflict("statement_draft")
	case "budget_line_one":
		return Conflict("budget_line_taken")
	case "budget_share_space_id_user_id_fkey":
		return Invalid("user_ids")
	}
	// A row that row-level security does not let the caller write.
	if pg.Code == "42501" && strings.HasPrefix(pg.Message, "new row violates row-level security") {
		return terms.ErrNotFound
	}
	return err
}

// HasOperations reports the foreign key to an account and its currency from its operations, from
// its bank lines or from its statements.
func HasOperations(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.ConstraintName == "operation_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "bank_line_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "statement_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "trade_space_id_holding_id_account_id_currency_fkey")
}
