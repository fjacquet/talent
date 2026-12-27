// On the home screen: the lines of the budgets that are at 80 % or more.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Category } from '../api/queries'
import { useSession } from '../auth/session'
import { useOffline } from '../offline/Offline'
import { Money } from '../ui/Money'
import { lineName } from './lineName'
import { warning } from './model'
import { budgetsQuery } from './queries'

/** The lines to warn of. A comfort of the home screen: without network or an answer, none. */
export function useWarnings(today: string) {
  const { space } = useSession()
  const offline = useOffline()
  const budgets = useQuery({ ...budgetsQuery(space.id, today), enabled: !offline })
  return (budgets.data ?? []).flatMap((budget) =>
    budget.lines.flatMap((line) => {
      const state = warning(line)
      return state ? [{ budget, line, state }] : []
    }),
  )
}

export function BudgetWarnings({ warnings, today, categories }: { warnings: ReturnType<typeof useWarnings>; today: string; categories: Category[] }) {
  const { t } = useTranslation()
  const byId = new Map(categories.map((c) => [c.id, c]))
  return (
    <>
      <div className="section-head">
        <h2>{t('budgets')}</h2>
        <Link to="/budgets" aria-label={`${t('seeAll')} : ${t('budgets')}`}>
          {t('seeAll')}
        </Link>
      </div>
      <ul className="card list warnings">
          {warnings.map(({ budget, line, state }) => (
            <li key={line.id}>
              <Link to={`/operations?${new URLSearchParams({ budget: budget.id, line: line.id, date: today })}`}>
                <span className={state === 'over' ? 'name over' : 'name'}>
                  {t(state === 'over' ? 'budgetOver' : 'budgetNear', { name: lineName(line, byId, t) })}
                </span>
                <span>
                  <Money value={line.spent!.amount} currency={line.spent!.currency} />
                  <span className="hint"> / </span>
                  <Money value={line.amount.amount} currency={line.amount.currency} />
                </span>
              </Link>
            </li>
          ))}
        </ul>
    </>
  )
}
