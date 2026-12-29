import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useSession } from '../auth/session'
import { monthOf, shiftDate, shiftMonth, today } from '../lib/dateInput'
import { D } from '../money/money'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { rhythmQuery } from './Runway'

/** The categories that can be adjusted and have cost clearly more these last three months; nothing when none has. */
export function Rising({ names }: { names: Map<string | null | undefined, string> }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const rows = useQuery(rhythmQuery(space.id)).data?.flatMap((r) => r.rising) ?? []
  if (!rows.length) return null
  const first = monthOf(today()).from
  const range = { from: shiftMonth(first, -3), to: shiftDate(first, -1) }
  return (
    <Card className="rising no-print">
      <h2>{t('rising')}</h2>
      <ul className="list lines">
        {rows.map((r) => (
          <li key={`${r.category_id} ${r.now.currency}`}>
            <span>
              <Link to={`/operations?${new URLSearchParams({ category: r.category_id, subcategories: 'true', side: 'spent', currency: r.now.currency, ...range })}`}>
                {names.get(r.category_id) ?? t('category')}
              </Link>
              <small className="hint">
                <Money value={r.before.amount} currency={r.before.currency} /> {t('risingTo')} <Money value={r.now.amount} currency={r.now.currency} />
              </small>
            </span>
            <span>
              <Money value={new D(r.now.amount).minus(r.before.amount).toFixed()} currency={r.now.currency} signed neutral /> {t('risingPerMonth')}
            </span>
          </li>
        ))}
      </ul>
      <p className="hint">{t('risingHint')}</p>
    </Card>
  )
}
