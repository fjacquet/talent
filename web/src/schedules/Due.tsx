// On the home screen: what is late, and what comes within its reminder.
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Account, Category } from '../api/queries'
import { OperationDays } from '../operations/OperationRow'
import { due } from './model'
import { usePlanned } from './queries'

type Props = { space: string; today: string; accounts: Map<string, Account>; categories: Map<string, Category> }

export function Due(props: Props) {
  const { t } = useTranslation()
  const planned = usePlanned(props.space)
  // Nothing is said while it is not known.
  const list = due(planned.data?.operations ?? [], props.today)
  return (
    <>
      <div className="section-head">
        <h2>{t('schedules')}</h2>
        <Link to="/schedules" aria-label={t('allSchedules')}>
          {t('seeAll')}
        </Link>
      </div>
      {list.length > 0 ? <OperationDays operations={list} {...props} /> : planned.data && <p className="hint">{t('nothingDue')}</p>}
    </>
  )
}
