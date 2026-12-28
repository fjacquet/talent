// What is left to do in a session of accounts, in the order in which it is done. Only what there is.
import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useBooks } from '../api/queries'
import { useSession } from '../auth/session'
import { lineName } from '../budgets/lineName'
import { dateText, today } from '../lib/dateInput'
import { dayOf, operationTitle } from '../operations/OperationRow'
import { Page } from '../shell/Page'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { fromTodo } from '../ui/BackLink'
import { Pending } from '../ui/Pending'
import { overLines, uncategorisedPath } from './model'
import { useTodo } from './useTodo'

export function TodoPage() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const { todo, budgets, count } = useTodo()
  if (count === undefined || !books || !todo.data || !budgets.data) {
    return (
      <Page title={t('todo')}>
        <Pending queries={[todo, budgets, ...queries]} />
      </Page>
    )
  }
  const { imports, uncategorised, statements, lines, late, loans, claims } = todo.data
  const over = overLines(budgets.data)
  const now = today()
  // The year is said when it is not this one.
  const day = (date: string) =>
    dateText(date, i18n.language, { day: 'numeric', month: 'long', ...(date.slice(0, 4) !== now.slice(0, 4) && { year: 'numeric' }) })
  const daysSince = (date: string) => Math.round((Date.parse(now) - Date.parse(date)) / 86_400_000)
  const name = (id: string) => books.accounts.get(id)?.name ?? '?'
  /** A line about one account: its name leads to it. */
  const row = (account: string, said: ReactNode, button: string, to: string, about = name(account)) => (
    <Row key={`${account} ${to}`} button={button} to={to} about={about}>
      <Link to={`/accounts/${account}`} state={fromTodo} className="name">
        {name(account)}
      </Link>
      <span>{said}</span>
    </Row>
  )

  return (
    <Page title={t('todo')}>
      {count === 0 ? (
        <Card className="empty">
          <h2>{t('todoDone')}</h2>
        </Card>
      ) : (
        <ol className="todo-steps">
          {imports.length > 0 && (
            <Step title={t('import')}>
              {imports.map((x) => row(x.account_id, t('todoStale', { count: daysSince(x.last) }), t('import'), `/import?account=${x.account_id}`))}
            </Step>
          )}
          {uncategorised.count > 0 && (
            <Step title={t('todoClassify')}>
              <Row button={t('todoClassify')} to={uncategorisedPath(uncategorised)}>
                <span>{t('todoUncategorised', { count: uncategorised.count })}</span>
              </Row>
            </Step>
          )}
          {statements.length + lines.length > 0 && (
            <Step title={t('todoCheck')}>
              {statements.map((x) =>
                row(
                  x.account_id,
                  t('todoUnchecked', { month: dateText(`${x.month}-01`, i18n.language, { month: 'long' }) }),
                  t('todoControl'),
                  `/accounts/${x.account_id}/statements`,
                ),
              )}
              {lines.map((x) => row(x.account_id, t('todoLines', { count: x.count }), t('lineLink'), `/accounts/${x.account_id}/lines`))}
            </Step>
          )}
          {late.length > 0 && (
            <Step title={t('todoConfirm')}>
              {late.map((o) => {
                // A transfer between two accounts that one reads is said as such, whatever its payee.
                const other = o.transfer && books.accounts.get(o.transfer.counterpart)?.name
                const [from, to] = o.amount.amount.startsWith('-') ? [name(o.account_id), other] : [other, name(o.account_id)]
                const title = other ? t('todoTransfer', { from, to }) : operationTitle(o, books.accounts, books.categories, t)
                return row(
                  o.account_id,
                  `${title} · ${t('todoLate', { date: day(dayOf(o)) })}`,
                  t('todoSee'),
                  `/operations/${o.id}`,
                  `${title}, ${day(dayOf(o))}, ${name(o.account_id)}`,
                )
              })}
            </Step>
          )}
          {loans.length > 0 && (
            <Step title={t('loanStep')}>
              {loans.map((x) => row(x.account_id, t('loanLate', { date: day(x.day) }), t('loanRecord'), `/accounts/${x.account_id}`))}
            </Step>
          )}
          {claims.length > 0 && (
            <Step title={t('claimStep')}>
              {claims.map((c) => {
                const about = [c.from_name || c.payee || name(c.account_id), day(c.on)].join(', ')
                return (
                  <Row key={c.operation_id} button={t('todoSee')} to={`/operations/${c.operation_id}`} about={about}>
                    <span className="name">{about}</span>
                    <span>
                      <Money value={c.left.amount} currency={c.left.currency} /> · {t('claimAge', { count: daysSince(c.on) })}
                    </span>
                  </Row>
                )
              })}
            </Step>
          )}
          {over.length > 0 && (
            <Step title={t('todoBudget')}>
              {over.map(({ budget, line, by }) => {
                const title = lineName(line, books.categories, t)
                return (
                  <Row key={line.id} button={t('todoAdjust')} to={`/budgets/${budget.id}`} about={`${title}, ${budget.name}`}>
                    <span className="name">{title}</span>
                    <span>
                      {t('todoAbove')} <Money value={by.amount} currency={by.currency} />
                      {budgets.data.length > 1 && ` · ${budget.name}`}
                    </span>
                  </Row>
                )
              })}
            </Step>
          )}
        </ol>
      )}
    </Page>
  )
}

function Step({ title, children }: { title: string; children: ReactNode }) {
  const id = useId()
  return (
    <li>
      <h2 id={id}>{title}</h2>
      <ul className="card list" aria-labelledby={id}>
        {children}
      </ul>
    </li>
  )
}

/** One thing to do; `about` tells its button from the others that say the same. */
function Row({ button, to, about, children }: { button: string; to: string; about?: string; children: ReactNode }) {
  return (
    <li className="todo-row">
      <span className="what">{children}</span>
      <Link to={to} state={fromTodo} className="button plain" aria-label={about && `${button} : ${about}`}>
        {button}
      </Link>
    </li>
  )
}
