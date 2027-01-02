# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

Talent is a multi-currency budget app for families, installed from the browser. One Go binary serves the JSON API and the embedded web build, backed by PostgreSQL 18.

## Commands

Requires Go 1.27.5, Node 26 and a running Docker (the Go tests start PostgreSQL in a container).

```bash
make hooks                 # once per clone: lint and Semgrep before each push of code
make check                 # everything CI runs on the code before a release: go, lint, vuln, security, web, e2e. Do not use -j: web and e2e both rebuild web/dist
make go                    # go test -race; vet is in lint
make lint                  # golangci-lint (.golangci.yml)
make security              # Semgrep, needs uv; a false alarm gets a `nosemgrep: <rule>` with its reason
make web                   # npm ci (app and web/tools/api-types), typecheck, unit tests, build
deploy/test-image.sh       # builds the image and runs it against a throwaway PostgreSQL
deploy/test-backup.sh      # backup and restore against a throwaway PostgreSQL; needs restic on PATH

go test -race -run TestMigrateTwice ./internal/store/      # one Go test
cd web && npx vitest run src/i18n/i18n.test.ts             # one unit test file
cd web && npm ci --prefix tools/api-types                  # once, before `npm test`: schema.test.ts needs the generator (`make web` does it)
cd web && npm run build && npx playwright test -g 'offline' # one e2e test
cd web && npx playwright install chromium                  # once, before the first e2e run
cd web && TALENT_E2E_PORT=4200 npx playwright test         # on another port, for a second worktree
cd web && npm run api                                      # after a change of api/openapi.yaml: rewrites schema.d.ts, which a test compares
# e2e/auth.spec.ts needs Docker too: it runs the binary against a throwaway PostgreSQL (e2e/fixtures.ts)
```

Browser tests reach a screen with `toScreen(page, '/path')`, never by the menus: only `menu.spec.ts` clicks there, so that a moved entry breaks one test and not thirty.

Locally, unit tests only: vitest and the Go tests that need no Docker, with typecheck, vet, lint and build. Playwright and the Go tests with a database run in the CI (user's decision of 30 December 2026). Who does run a heavy suite runs one at a time, also across worktrees and agents: side by side they time out.

Try it by hand: `docker compose up --build --wait` runs the working tree and a PostgreSQL of its own on http://localhost:8080 (`compose.yaml` at the root; `deploy/compose.yaml` is the one for servers).

Run the server: `TALENT_ORIGIN=http://localhost:8080 TALENT_DATABASE_URL=... TALENT_AUTH_DATABASE_URL=... go run ./cmd/talent serve`. The other subcommands are `migrate` (needs `TALENT_MIGRATE_URL`), `healthcheck`, `invite-space` (needs `TALENT_OPERATOR`), `invite-recovery <user id>`, `restore-space [<space id>]` (lists without one), `import-export <file>`, `drop-restoring <file>` and `purge` (deleted families: erased 30 days after `space.deleted_at`; the server does it daily). Every URL also has a `_FILE` variant for secrets. `TALENT_DEMO=1` adds a fictitious family (`internal/demo`, ADR-036) that anybody enters without a key. Elsewhere than on `http://localhost[:port]` it is made again at each start and every night, and its visitors (`auth.Visitor`) get 403 `demo_refused` from `requireRecent` and `notVisitor`: wrap in `notVisitor` a new route that reaches another site or costs money. `TALENT_CATEGORIES_FILE` replaces the starting categories (`internal/ledger/names/categories.yaml`, same format and French names as in camt-csv).

The binary embeds `web/dist`: rebuild the web part before running Go if the interface changed. `e2e/shell.spec.ts` drives the real binary with an unreachable database, on purpose.

## Where decisions live

The design documents are in French, in `private/docs/`. That folder is ignored by this public repository and has its own local Git repository: commit document changes there. Without it, rely on the code, `README.md` and `deploy/README.md`. `docs/` is the public user guide, published on GitHub Pages (`make docs`): change it with what the user sees. In case of conflict, the first one wins:

1. `private/docs/design/`: ledger, state transitions, bank allocations, access rules. Start with its `README.md`, which also holds the milestones.
2. `private/docs/spec/decisions-conception.md` (D01 to D40), then `specification-fonctionnelle-v2.md` and `architecture-technique.md`. The numbered acceptance tests come from the functional spec (1 to 25) and `revue-conception.md` (26 to 35).
3. `private/docs/superpowers/plans/`: execution plan per milestone, with interfaces and test names. Check it to know what is built and what is only designed.

`docs/conception/` holds the public version of the ledger, state, allocation and access rules, checked against the code: it wins over the private page of the same name. Change it in the same pull request as a rule it states.

`docs/adr/` holds the public decision records (ADR-001 onwards, in French): add one for a choice that a later reader would question.

`private/docs/init/` is the superseded first specification: do not read or cite it.

## Architecture

**Privacy is enforced twice**, in Go and in PostgreSQL row-level security. A member must never learn that another member's private account exists, so forbidden and missing objects give the same 404.

- `store.Read` and `store.Write` are the only way to query. They open a transaction and set `app.user_id` and `app.space_id` for that transaction only. The policies read these settings; a zero `store.Who` sees no private row.
- Five database roles, created by `deploy/sql/roles.sql` (run once by a superuser), split the powers. `talent_owner` migrates. `talent_app` serves requests. `talent_auth` alone reads sessions, keys and invitations. `talent_policy` owns the `SECURITY DEFINER` functions. `talent_backup` dumps. The server therefore holds two pools, app and auth.
- `internal/store/guard_test.go` fails the build when a table in schema `talent` lacks forced row-level security, when a view there lacks `security_invoker = true`, when a function is executable by `PUBLIC`, or when a `SECURITY DEFINER` function does not pin `search_path = talent, pg_temp`.
- Ledger writes go through `base.DB.Write` (`internal/ledger/internal/base`), which takes the sequence number of the space first and is the only way to change the ledger with a history; `WriteUnnumbered` is for the restore of an export, logos, sites and quotes, and nothing new takes it. `internal/httpapi/matrix_test.go` sends every route as every kind of person, with and without the Go checks (`Service.SetSkipAccessChecks`, tests only). To add a route: list it in `routes()`, describe it in `api/openapi.yaml` (all test responses are validated against it), and add one row to `matrix` with the status each person gets; what the row needs goes in `newStage` (`matrix_stage_test.go`).
- The ledger is layered packages, one per domain (`internal/ledger/README.md`, ADR-031): `terms` is what everybody names, `ledger.Service` has one public field per domain (`Accounts`, `Plan`…), and `layers_test.go` refuses an import that goes up.
- The PostgreSQL instance is shared with unrelated applications. Nothing may reach outside the `talent` database and the `talent_*` roles, so cluster-wide grants such as `pg_read_all_data` are ruled out.

**Money model** (`private/docs/design/grand-livre.md`): an operation belongs to one account, and the sum of its split lines equals its amount, which is what makes it double-entry. A transfer is two operations, each balanced on its own and linked by a shared id, so nothing common can leak private data. Amounts are exact decimals, sent as strings with their currency. Balances are never stored. Nothing is ever converted: totals are given per currency. One exception, for who chooses it: the situation of the home page (`internal/ledger/reports/converted.go`, ADR-034), at the reference rate of each day (`internal/rates`).

**Migrations** (`migrations/`, goose, embedded): business objects go in schema `talent`, goose's own table in `public`. `search_path` is set per role, because the test databases are template copies and those drop per-database settings. Never edit a migration that is on `main`: servers have run it, add a new one. A table with family data must also be erased: copy the latest full `purge_space` into the new migration and extend it, unless a cascade does it.

**Bank files**: read by the library [go-bankfiles](https://github.com/fjacquet/go-bankfiles), shared with camt-csv (ADR-037); its package `statement` reads CAMT.053, Viseca, Revolut (accounts, Invest, Crypto), Selma, the XLSX of Crédit Agricole and Lendosphere (ADR-039), PDF statements (Viseca, Reka, and a guess for the others; ADR-040), the standard CSV of camt-csv and mapped CSV. It never guesses a value: what it cannot read is a `Rejection`. Its package `payee` also files by families of names and by words (ADR-038). A fault of reading, of cleaning a name or of that filing is fixed there, with a test, whichever program showed it; what only Talent wants stays here. A PDF preview says where it stands (`imports/proof.go`) and an unproven one is written only once compared; a line of another kind of file takes one operation at most (`imports.claim`). The files of Revolut are tied by their moment (ADR-032): a trade of crypto without its bank line waits (`imports.paidByBank`). Set `STATEMENT_REAL` to a folder to count real files, which are never printed or committed.

**Transfers tied later** (`internal/ledger/reconcile`, ADR-033): proposes, on reading, the two sides that are in the books and not tied, and writes only what a person accepts. `entries.FitOf` holds its rules; the import has its own search (`imports/decide.go`) and shares the days and the moment: change both. `Move` makes transfers with one account of operations already there, and writes the other side.

**Schedules** (`internal/ledger/plan/schedule.go`): a near occurrence is an ordinary planned operation; `schedule_occurrence` remembers each day written, even once deleted, so that it is never written twice. After a change of step, `StepFrom` says which of them still count.

**Loans** (`internal/loan` pure, `internal/ledger/loans`): an account of type `loan`, whose balance is minus what is due. Only the terms are stored; the table is computed on reading.

**Computed on reading, never stored**, from what the caller reads, so two people may see two figures: what is left to spend until the next income (`internal/ledger/plan/leeway.go`, ADR-026), payments that come back (`plan/regular.go`, ADR-025; only what a person no longer wants proposed is kept), expected refunds (`claims/claim.go`, ADR-023), the 3a payments of a year (`tax/pension.go`, ADR-022), the tax file (`tax/tax.go`, codes in `tax/tax_codes.csv`, ADR-024) and the summary of a year (`reports/yearly.go`). "What if" amounts stay in the browser (`web/src/reports/whatIf.ts`). A figure that is not known is absent, never zero.

**Sums and small helpers** (`internal/ledger/internal/base/sums.go`): one accumulator for amounts and its two decimal contexts; make no other.

**AI assistants** (`internal/httpapi/mcp.go`): `/mcp`, off without `TALENT_MCP=on`, answers a few read-only questions with the rights of the person whose personal token it gets. A new tool goes through the functions of the ledger, never SQL of its own.

**Curves** (`web/src/ui/Curve.tsx`): one component draws every curve and says its values; its pure parts are in `points.ts` and `scale.ts` (ticks, months), the days under it in `ThatDay.tsx`. One unit of the drawing is one pixel (`useWidth`), so lines and words keep their size. It writes a scale, the months, the highest and lowest; net worth stacks securities on accounts from zero, or draws one line without securities or with accounts below zero. The server chooses the step (`NetWorth`, 400 points at most) and computes running totals (`internal/ledger/budgets/running.go`).

**Phone and computer**: one app, same addresses and figures. A phone checks and enters (simple bar of five, or an advanced one that reaches everything), a computer works from 900 px. Screens are grouped in areas by trade in `src/shell/areas.ts`: a new route goes in one of them, or in `unplaced`, and a test says so. Each screen gives the answer first, then what can be done now, then the detail; rare actions go in the page menu. `internal/ledger/reports/situation.go` says what changed since a month, `internal/ledger/todo.go` what is left to do; the browser words them in pure functions (`budgets/verdict.ts`, `invest/sums.ts`).

**Styles** (`web/src/styles/looks.css`): a style changes values and edges only, never what a screen shows or where. In the other sheets write a corner as `calc(Npx * var(--round))` or `var(--pill)`, a shadow under a card as `var(--lift)`, a main button with `--primary`.

**QR-bills** (`web/src/bills`): `readFile.ts`, loaded on use and kept by the service worker, reads every code of a picture or a PDF on the device; `bill.ts`, pure, keeps the Swiss bills. Real bills never enter Git: the tests draw their codes.

**Projects** (`internal/ledger/entries/project.go`, ADR-029): the family's, as a category is; `operation.project_id` keeps an operation out of the budgets, the habits and `plan/rhythm.go` (the average month), never out of reports or balances. A new average leaves projects out too. `FileOperations` changes many operations as one action.

**Names of payees** (`payee.Clean`, `payee.Alike`, in go-bankfiles): the first gives the name shown and keeps the shop and its town; the second, shorter, only compares names, and is never shown nor stored. `internal/ledger/names/known_guess.go` says the category of a text, for the import and the entry alike: it keeps the order of the steps (exact name, alias, family, word), the last two being those of `payee`, which also gives the key that the database stores (`payee.Key`). A category that a person chooses teaches the family its name (`names/learn.go`, ADR-035), private accounts included; a name known otherwise is never changed by it, but waits to be settled (`internal/ledger/learnt`). An alias (`internal/ledger/names/alias.go`, ADR-030) groups payees by the beginning of their name, on reading, among those the caller sees: nothing is written on a payee.

**Hidden amounts**: `amountsHidden()` in `web/src/theme.ts` is read by `Money`, `formatMoney` and `ownText` (quantities, average costs). Print an amount through them, never by hand.

**What leaves the server**: `internal/rates` downloads the public file of rates of the European Central Bank, whole, for who sees their situation in one currency (`TALENT_QUOTES=off` stops it). `internal/quotes` sends Yahoo Finance the text of a search (symbol or ISIN), the confirmed symbols of what is held and the Swiss listing guessed from one (`.SW`), the ISIN of a held position without a listing, or the symbol of a security that has no ISIN, without a press of a button (`ledger/securities/quotes_choose.go`), the market indices of `internal/ledger/securities/markets.csv` (for every family, once a day) and a day, never a quantity or an amount; an ISIN that Yahoo's search does not know goes, alone, to the public directory OpenFIGI (`Client.lookUp`), which gives its symbols (`TALENT_QUOTES=off` stops both). `internal/ai`, off without `TALENT_AI_KEY_FILE`, gets names of merchants from card purchases and names of starting categories, never a person, a transfer or an amount. `internal/logo` visits merchant sites. `/mcp` (`internal/httpapi/mcp.go`, off unless `TALENT_MCP=on`) answers a person's own AI assistant with what that person reads, amounts and labels included, through the reads of the ledger only, under a personal token (`auth/token.go`). Send nothing more without asking.

**Tests against the database** use `testdb.New(t)`: one container per test binary, one database per test, copied from a migrated template. `roles.sql` is applied there with the real `psql`. It also makes the test parallel, so such a test cannot use `t.Setenv` or `t.Chdir`.

**HTTP** (`internal/httpapi`): standard `net/http` routing. Errors go through `WriteProblem` (RFC 9457) with a stable `code` that the interface translates. The CSP is `default-src 'self'`, plus `'wasm-unsafe-eval'` for the reader of bills (ADR-018), so no inline script and no third-party asset. The server starts and keeps running with the database down; only `/healthz` reports it.

**Security libraries** (ADR-017): `code.dny.dev/ssrf` judges the addresses that logos and quotes may reach, `go-chi/httprate` counts attempts, `alexedwards/scs` runs the sessions on our table (`internal/auth/store.go`). The attack tests stay whatever the library.

**Offline** (`web/src/offline`): the device keeps a whole copy of one person's books (`GET /spaces/{space}/copy`, replaced, never merged) and a queue of expenses and incomes, sent with `Talent-User` so that another session writes nothing. A reading that gets no answer is computed from the copy (`read.ts`).

**Web** (`web/`): the service worker offers updates and never forces them. Server-only paths must be added to `navigateFallbackDenylist` in `vite.config.ts`, otherwise the offline shell answers for them. Shared parts are in `src/ui` (dialogs use the native `<dialog>`, because React Aria's modals inject a style element on iOS that the policy blocks), the frame in `src/shell`, the session in `src/auth`.

## Conventions

- A release takes the number of `web/package.json`, which the settings show: raise it in the pull request (`npm version 0.21.0 --no-git-tag-version` in `web`). The check before a release refuses a number that is taken.
- Code, comments and commit messages in English. Interface text always in the four languages (`fr`, `en`, `de`, `it`), with the words of `web/src/i18n/glossary.md`; a test compares their keys. Swiss spelling: never « ß ». What the server writes follows the same rule (`terms.Languages`).
- Versions are exact in `package.json`, and CI actions and base images are pinned by digest. TypeScript stays on 5.x in `web/tools/api-types` only: `openapi-typescript`, which writes `schema.d.ts` there, accepts no newer one and is no longer developed.
- This repository is public. No personal name, account, label, domain or server detail in code, documents, tests or commit messages: the address comes from `TALENT_ORIGIN`.
- Logs never contain an amount, a label or a token. Real bank statements never enter Git; `/private/` is ignored for them.
- Deployment (`deploy/README.md`) goes to a shared server behind an existing Traefik. Ask before any action there.
