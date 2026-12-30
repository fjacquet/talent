package ledger

import "github.com/fjacquet/talent/internal/ledger/internal/base"

// SpentSide says on which side a category line s is, c being its category (grand-livre.md). A category
// of one sense keeps its lines on its side; for "both" and no category the sign decides, and refund
// reverses it.
const SpentSide = "CASE c.sense WHEN 'expense' THEN true WHEN 'income' THEN false ELSE (s.amount < 0) <> s.refund END"

// Counted are the accounts the caller sees, with their level x and their view v of each.
const Counted = ` FROM account a
	JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = ` + base.CurUser + `
	LEFT JOIN account_view v ON v.space_id = a.space_id AND v.account_id = a.id AND v.user_id = ` + base.CurUser
