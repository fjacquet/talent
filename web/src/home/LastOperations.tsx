// The last operations up to today: what is planned for later has not happened.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import type { Account, Category } from '../api/queries'
import { useSession } from '../auth/session'
import { today } from '../lib/dateInput'
import { OperationDays } from '../operations/OperationRow'
import { Card } from '../ui/Card'
import { Pending } from '../ui/Pending'

export function LastOperations({ limit, accounts, categories }: { limit: number; accounts: Account[]; categories: Category[] }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const now = useToday()
  const query = useQuery({
    queryKey: ['operations', space.id, 'last', now, limit],
    // A new day does not blank the list while it is asked for.
    placeholderData: keepPreviousData,
    queryFn: async () => (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query: { to: now, limit } } })).data!,
  })
  return (
    <>
      <div className="section-head">
        <h2>{t('lastOperations')}</h2>
        <Link to="/operations" aria-label={t('allOperations')}>
          {t('seeAll')}
        </Link>
      </div>
      {!query.data ? (
        <Pending queries={[query]} />
      ) : query.data.operations.length === 0 ? (
        <Card className="empty">
          <h3>{t('noOperation')}</h3>
          <p>{t('noOperationText')}</p>
        </Card>
      ) : (
        <OperationDays
          operations={query.data.operations}
          today={now}
          space={space.id}
          accounts={new Map(accounts.map((a) => [a.id, a]))}
          categories={new Map(categories.map((c) => [c.id, c]))}
        />
      )}
    </>
  )
}

/** Today, followed past midnight and when the app comes back. */
export function useToday() {
  const [day, setDay] = useState(today)
  useEffect(() => {
    const update = () => setDay(today())
    const now = new Date()
    const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1).getTime()
    // A second late rather than early. The timer of a sleeping phone is caught up by the event.
    const timer = setTimeout(update, midnight - now.getTime() + 1000)
    document.addEventListener('visibilitychange', update)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [day])
  return day
}
