// « 240.00 CHF attendus », only when something is.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useSession } from '../auth/session'
import { claimsQuery } from '../claims/queries'
import { Money } from '../ui/Money'

export function Expected() {
  const { t } = useTranslation()
  const { space } = useSession()
  const totals = useQuery(claimsQuery(space.id)).data?.totals
  if (!totals?.length) return null
  return (
    <p className="home-links">
      <Link to="/claims">
        {totals.map((m, i) => (
          <span key={m.currency}>
            {i > 0 && `${t('and')} `}
            <Money value={m.amount} currency={m.currency} />{' '}
          </span>
        ))}
        {t('claimAwaited')}
      </Link>
    </p>
  )
}
