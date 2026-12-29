import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useSession } from '../auth/session'
import { today } from '../lib/dateInput'
import { Page } from '../shell/Page'
import { Money } from '../ui/Money'
import { NetWorth, netWorthQuery, yearBefore } from './NetWorth'

export function NetWorthPage() {
  const { t } = useTranslation()
  const { space } = useSession()
  // The reading of the curve as it opens: one for both.
  const { data } = useQuery(netWorthQuery(space.id, yearBefore(today())))
  const now = data?.currencies.map(({ currency, points }) => ({ currency, ...points[points.length - 1] }))
  return (
    <Page
      title={t('netWorth')}
      head={now?.map(
        ({ currency, balance, unpriced }) =>
          balance && (
            <p key={currency} className="hero-figure">
              <Money value={balance.amount} currency={currency} emphasis />
              {unpriced && <span className="hint"> {t('unpriced', { what: unpriced.join(', ') })}</span>}
            </p>
          ),
      )}
    >
      <NetWorth />
    </Page>
  )
}
