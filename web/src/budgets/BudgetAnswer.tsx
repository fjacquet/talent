// The answer of a budget for its month: within it or not, what is spent, what is left.
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { Category } from '../api/queries'
import { D } from '../money/money'
import { Money } from '../ui/Money'
import { lineName } from './lineName'
import { some } from './model'
import type { Budget } from './queries'
import { verdict } from './verdict'

/** As many lines are named; the others are counted. */
export const named = 3

type Props = { budget: Budget; name?: string; categories: Map<string, Category>; more?: ReactNode }

export function BudgetAnswer({ budget, name, categories, more }: Props) {
  const { t } = useTranslation()
  const { month } = budget
  const said = verdict(budget)
  const over = said.kind === 'within' ? [] : said.over
  const andOthers = over.length > named ? ` ${t('andOthers2', { count: over.length - named })}` : ''
  const lines = over.slice(0, named).map((o) => lineName(o.line, categories, t)).join(', ') + andOthers
  const planned = some(month?.planned)
  return (
    <>
      <span className="budget-head">
        {name && <span className="name">{name}</span>}
        <strong className={said.kind === 'above' ? 'verdict over' : 'verdict'}>
          {said.kind === 'within' && t('withinBudget')}
          {said.kind === 'except' && t('withinExcept', { lines })}
          {said.kind === 'above' &&
            (said.by ? (
              <>
                {t('aboveBy')} <Money value={said.by.amount} currency={said.by.currency} />
              </>
            ) : (
              t('aboveFor', { lines })
            ))}
        </strong>
        {more}
      </span>
      {month && (
        <span className="budget-lead">
          <Money value={month.spent.amount} currency={month.spent.currency} /> {t('spentOf')}{' '}
          <Money value={month.amount.amount} currency={month.amount.currency} />
        </span>
      )}
      {month && (planned || !new D(month.left.amount).lt(0)) && (
        <span className="budget-pair">
          {planned && (
            <span>
              {t('stillPlannedLine')} <Money value={planned.amount} currency={planned.currency} />
            </span>
          )}
          {!new D(month.left.amount).lt(0) && (
            <span>
              {t('remaining')} <Money value={month.left.amount} currency={month.left.currency} />
            </span>
          )}
        </span>
      )}
    </>
  )
}
