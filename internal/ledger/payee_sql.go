package ledger

import "github.com/fjacquet/talent/internal/ledger/internal/base"

// seenPayee says again in SQL which payees row-level security shows.
const seenPayee = "SELECT id FROM payee WHERE space_id = " + base.CurSpace + " AND (shared OR owner_id = " + base.CurUser + ")"

// ownName leaves out the payees that were merged into another: they are only names of it now.
const ownName = " AND merged_into IS NULL"
