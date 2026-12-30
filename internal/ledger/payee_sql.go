package ledger

import "github.com/fjacquet/talent/internal/ledger/internal/base"

// SeenPayee says again in SQL which payees row-level security shows.
const SeenPayee = "SELECT id FROM payee WHERE space_id = " + base.CurSpace + " AND (shared OR owner_id = " + base.CurUser + ")"

// OwnName leaves out the payees that were merged into another: they are only names of it now.
const OwnName = " AND merged_into IS NULL"
