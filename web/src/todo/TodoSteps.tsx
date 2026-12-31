// The steps of a session of accounts that have something left, in the order in which they are done.
import { Fragment, useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useBooks } from '../api/queries'
import { useSession } from '../auth/session'
import { lineName } from '../budgets/lineName'
import { dateText, today } from '../lib/dateInput'
import { dayOf, operationTitle } from '../operations/OperationRow'
import type { Step as Kind } from '../shell/areas'
import { Money } from '../ui/Money'
import { useHere } from '../ui/BackLink'
import { overLines, uncategorisedPath } from './model'
import { useTodo } from './useTodo'

/** All of them, or only those of one area, then under a title; nothing while there is nothing, or no network. */
export function TodoSteps({ only, title }: { only?: readonly Kind[]; title?: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { books } = useBooks(space.id)
  const { todo, budgets, count } = useTodo()
  const here = useHere()
  if (!count || !books || !todo.data || !budgets.data) return null
  const { imports, uncategorised, statements, lines, late, loans, claims, transfers, names } = todo.data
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
      <Link to={`/accounts/${account}`} state={here} className="name">
        {name(account)}
      </Link>
      <span>{said}</span>
    </Row>
  )

  const steps: Record<Kind, ReactNode> = {
    import: imports.length > 0 && (
      <Step title={t('import')}>
        {imports.map((x) => row(x.account_id, t('todoStale', { count: daysSince(x.last) }), t('import'), `/import?account=${x.account_id}`))}
      </Step>
    ),
    classify: uncategorised.count > 0 && (
      <Step title={t('todoClassify')}>
        <Row button={t('todoClassify')} to={uncategorisedPath(uncategorised)}>
          <span>{t('todoUncategorised', { count: uncategorised.count })}</span>
        </Row>
      </Step>
    ),
    names: names > 0 && (
      <Step title={t('todoNames')}>
        <Row button={t('todoSee')} to="/settings/known-names" about={t('todoNames')}>
          <span>{t('todoNamesCount', { count: names })}</span>
        </Row>
      </Step>
    ),
    tie: transfers > 0 && (
      <Step title={t('reconcile')}>
        <Row button={t('todoSee')} to="/bank/transfers" about={t('reconcile')}>
          <span>{t('todoTransfers', { count: transfers })}</span>
        </Row>
      </Step>
    ),
    check: statements.length + lines.length > 0 && (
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
    ),
    confirm: late.length > 0 && (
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
    ),
    loan: loans.length > 0 && (
      <Step title={t('loanStep')}>
        {loans.map((x) => row(x.account_id, t('loanLate', { date: day(x.day) }), t('loanRecord'), `/accounts/${x.account_id}`))}
      </Step>
    ),
    claim: claims.length > 0 && (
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
    ),
    budget: over.length > 0 && (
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
    ),
  }
  const shown = (Object.keys(steps) as Kind[]).filter((kind) => steps[kind] && (!only || only.includes(kind)))
  if (!shown.length) return null
  return (
    <>
      {title && <h2>{title}</h2>}
      <ol className="todo-steps">
        {shown.map((kind) => (
          <Fragment key={kind}>{steps[kind]}</Fragment>
        ))}
      </ol>
    </>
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
  const here = useHere()
  return (
    <li className="todo-row">
      <span className="what">{children}</span>
      <Link to={to} state={here} className="button plain" aria-label={about && `${button} : ${about}`}>
        {button}
      </Link>
    </li>
  )
}
