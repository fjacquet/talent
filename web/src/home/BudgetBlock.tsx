// Whether one is within budget: what is spent and still planned against what the lines allow.
import { useQuery } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Category } from '../api/queries'
import { useSession } from '../auth/session'
import { BudgetAnswer, named } from '../budgets/BudgetAnswer'
import { Carried } from '../budgets/Carried'
import { lineName } from '../budgets/lineName'
import { otherDays, some } from '../budgets/model'
import { budgetsQuery, type Budget, type BudgetLine } from '../budgets/queries'
import { verdict, type Over } from '../budgets/verdict'
import { inSentence } from '../i18n'
import { dateText, monthOf } from '../lib/dateInput'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useWide } from '../ui/useWide'

export function BudgetBlock({ today, categories }: { today: string; categories: Category[] }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const budgets = useQuery(budgetsQuery(space.id, today))
  const byId = new Map(categories.map((c) => [c.id, c]))
  if (budgets.data?.length === 0) {
    return (
      <section className="home-budget">
        <Link to="/budgets/new" className="button plain">
          {t('firstBudget')}
        </Link>
      </section>
    )
  }
  return (
    <section className="home-budget" aria-labelledby="home-budget">
      <div className="section-head">
        <h2 id="home-budget">{t('myBudget')}</h2>
        <Link to="/budgets" aria-label={`${t('seeAll')} : ${t('budgets')}`}>
          {t('seeAll')}
        </Link>
      </div>
      {!budgets.data ? (
        <Pending queries={[budgets]} />
      ) : (
        budgets.data.map((budget) => <Summary key={budget.id} budget={budget} several={budgets.data.length > 1} today={today} categories={byId} />)
      )}
    </section>
  )
}

function Summary({ budget, several, today, categories }: { budget: Budget; several: boolean; today: string; categories: Map<string, Category> }) {
  const { t, i18n } = useTranslation()
  const wide = useWide()
  const { month } = budget
  const said = verdict(budget)
  const over = said.kind === 'within' ? [] : said.over
  const name = (line: BudgetLine) => lineName(line, categories, t)
  const andOthers = over.length > named ? ` ${t('andOthers2', { count: over.length - named })}` : ''
  const days = otherDays(month, monthOf(today))
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'long' })
  const [outside, outsideComing] = [some(budget.outside), some(budget.outside_planned)]

  const head = (
    <BudgetAnswer
      budget={budget}
      name={several ? budget.name : undefined}
      categories={categories}
      more={!wide && <ChevronRight aria-hidden="true" />}
    />
  )
  // The days of the figures when they are not the month, then what no line takes over them.
  const notes = (days || outside || outsideComing) && (
    <span className="hint">
      {days && t('periodDays', { from: day(days.from), to: day(days.to) })}
      {days && (outside || outsideComing) && ' · '}
      {(outside || outsideComing) && (
        <>
          <Money value={budget.outside!.amount} currency={budget.currency} /> {inSentence(t('outsideBudget'), i18n.language)}
          {outsideComing && (
            <>
              , {t('stillPlannedLine')} <Money value={outsideComing.amount} currency={outsideComing.currency} />
            </>
          )}
        </>
      )}
    </span>
  )

  if (wide) {
    return (
      <div className="card budget-summary">
        {head}
        <Lines budget={budget} over={over} today={today} name={name} />
        {notes}
      </div>
    )
  }
  return (
    <Link to="/budgets" className="card budget-summary">
      {head}
      {over.slice(0, named).map((o) => (
        <span key={o.line.id} className="over">
          {t('lineAbove', { name: name(o.line) })} <Money value={o.by.amount} currency={o.by.currency} />
        </span>
      ))}
      {andOthers && <span className="over">{andOthers.trim()}</span>}
      {notes}
    </Link>
  )
}

/** On a computer, every line of spending with its figures. */
function Lines({ budget, over, today, name }: { budget: Budget; over: Over[]; today: string; name: (line: BudgetLine) => string }) {
  const { t, i18n } = useTranslation()
  const lines = budget.lines.filter((l) => l.side === 'spent' && l.active && l.spent)
  if (!lines.length) return null
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short' })
  const cell = (value: string) => <Money value={value} currency={budget.currency} bare />
  return (
    <table aria-label={budget.name}>
      <thead>
        <tr>
          <th scope="col">{budget.currency}</th>
          <th scope="col">{t('columnSpent')}</th>
          <th scope="col">{t('columnPlanned')}</th>
          <th scope="col">{t('columnAmount')}</th>
        </tr>
      </thead>
      <tbody>
        {lines.map((line) => {
          const above = over.find((o) => o.line.id === line.id)
          return (
            <tr key={line.id} className={above && 'over'}>
              <th scope="row">
                <Link to={`/operations?${new URLSearchParams({ budget: budget.id, line: line.id, date: today })}`}>{name(line)}</Link>
                {above && (
                  <span className="sub">
                    {t('aboveBy')} {cell(above.by.amount)}
                  </span>
                )}
                {/* A line of another period than the month of the figures says its days. */}
                {!budget.month?.lines.includes(line.id) && (
                  <span className="hint">{`${day(line.from)} – ${day(line.to)}`}</span>
                )}
              </th>
              <td>{cell(line.spent!.amount)}</td>
              <td>{some(line.planned) ? cell(line.planned!.amount) : '—'}</td>
              <td>
                {cell(line.amount.amount)}
                {some(line.carried) && <Carried amount={line.carried!.amount} currency={budget.currency} />}
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}
