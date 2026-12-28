// On the home screen: what is late, and what comes within its reminder, or within days on a computer.
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Operation } from '../api/client'
import type { Account, Category } from '../api/queries'
import { OperationDays } from '../operations/OperationRow'
import { due } from './model'
import { usePlanned } from './queries'

type Props = { list: Operation[]; space: string; today: string; accounts: Map<string, Account>; categories: Map<string, Category> }

/** What is due, empty while it is not known. */
export const useDue = (space: string, today: string) => due(usePlanned(space).data?.operations ?? [], today)

export function Due({ list, title, ...props }: Props & { title?: string }) {
  const { t } = useTranslation()
  return (
    <>
      <div className="section-head">
        <h2>{title ?? t('schedules')}</h2>
        <Link to="/schedules" aria-label={t('allSchedules')}>
          {t('seeAll')}
        </Link>
      </div>
      <OperationDays operations={list} {...props} />
    </>
  )
}
