// What the month has cost and brought so far. Read from the copy without network.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ArrowDownLeft, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Balance } from '../accounts/Balance'
import { api } from '../api/client'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText, monthOf } from '../lib/dateInput'
import { CompleteFrom } from '../offline/Offline'
import { Pending } from '../ui/Pending'
import { useToday } from './LastOperations'
import { monthFigures } from './month'

export function MonthCard({ accounts }: { accounts: Account[] }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const month = monthOf(useToday())
  const summary = useQuery({
    queryKey: ['summary', space.id, month.from],
    // A new day does not blank the figures while it is asked for.
    placeholderData: keepPreviousData,
    queryFn: async () => (await api.GET('/spaces/{space}/summary', { params: { path: { space: space.id }, query: month } })).data!,
  })
  if (!summary.data) return <Pending queries={[summary]} />
  const { spent, received } = monthFigures(summary.data, accounts)
  return (
    <Link to="/reports" className="card figures-link home-month">
      <p className="hint">{t('spentIn', { month: dateText(month.from, i18n.language, { month: 'long' }) })}</p>
      {spent.map((figure, i) => (
        <p key={figure.currency} className="spent">
          {i > 0 && `${t('and')} `}
          <Balance {...figure} emphasis />
        </p>
      ))}
      <p className="recv">
        <ArrowDownLeft aria-hidden="true" />
        {t('receivedLabel')}
        {received.map((figure) => (
          <Balance key={figure.currency} {...figure} />
        ))}
      </p>
      {/* With the figures of the month it speaks of. */}
      <CompleteFrom from={month.from} />
      <p className="more">
        {t('seeReports')}
        <ChevronRight aria-hidden="true" />
      </p>
    </Link>
  )
}
