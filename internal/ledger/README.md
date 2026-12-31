# Package ledger

The books of a space, in layered packages. The root assembles them: `ledger.New` builds `ledger.Service`,
which has one public field per domain, and keeps what crosses them: undo, merge, what is left to do.

| Package | Content |
|---|---|
| `terms` | What everybody names, outside the ledger too: refusals, levels of a right, days, languages |
| `internal/base` | Access to the books, checks of rights, history, sums, shared SQL; closed to outsiders |
| `accounts` | Accounts, rights, members, opening, closing, IBAN |
| `names` | Categories, payees, their aliases, the names the family knows, sites and logos of merchants |
| `entries` | Operations, transfers, statuses, lists, bank links, statements, projects, what every undo shares |
| `claims` | Expected refunds: what is asked back of expenses, and the money entries that paid it |
| `loans` | Loan accounts: terms, table, instalments recorded; the computation is in `internal/loan` |
| `budgets` | Budgets, periods, goals, provisions, running sums |
| `securities` | Positions, movements, quotes, market indices; the computation itself is `internal/invest` |
| `reports` | Spending and net worth, saved reports, the year, the situation since a month |
| `plan` | Repeating operations and their undo, forecast, payments that come back, what is left to spend, average month |
| `tax` | Tax file of a year under the codes of the canton of Vaud, what was paid into the pillar 3a |
| `imports` | Bank and securities files, history of another application, preview, commit and undo of an import, rules of filing, merchant suggestions |
| `reconcile` | Transfers whose two sides are in the books and not tied: proposed, tied, refused |
| `learnt` | The known names that a person's later choices contradict or lack: read, settled, added |
| `export` | Export of a family as a ZIP, its restore, and the copy a device reads without network |
| `ledgertest` | What the tests with a database share |

**Layers.** A package imports only what `mayImport` in `layers_test.go` puts below it, and nothing under
it imports the root but `ledgertest`. A domain that needs something from above declares a small interface, that its
`New` takes and `ledger.New` fills.

**A function** goes in the lowest domain that has all it reads, as a method of its `Service`. It reads
through `db.Read` and writes through `db.Write`. One that takes a transaction and is called by another
domain ends in `Tx` (`AddValues` and `HoldsPositions`, which `accounts` calls through its interface, do not). What two domains use and belongs to neither goes in `internal/base`.

**A domain** is a folder with a `Service` and a `New(db *base.DB, ...)` that keeps what it depends on in
private fields, never embedded. Add it to `mayImport`, to `ledger.Service` and `New`, to the list of
`TestNewWiresEverything`, and here.
