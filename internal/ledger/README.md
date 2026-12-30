# Package ledger

The books of a space. It is being split into layered packages, held to their layers by
`layers_test.go`.

| Package | Content |
|---|---|
| `terms` | What everybody names: refusals, levels of a right, days, languages |
| `internal/base` | Access to the books, checks of rights, history, sums, shared SQL |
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

What has not moved yet is in one Go package, where the file prefix says the domain.

| Prefix | Domain |
|---|---|
| `import_` | Bank and securities files, history of another application, merchant suggestions |
| `tax_` | Tax file of a year, pension |
| `export_` | Export as a ZIP, and reading it back |

Without a prefix: undo, merge, what is left to do.
