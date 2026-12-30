// The securities of every account that one reads, per currency: what they are worth, how they moved and
// which moved most.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { today } from '../lib/dateInput'
import { allPositionsQuery, securitiesQuery } from '../invest/queries'
import { markets } from '../invest/sums'
import { yearBefore } from '../reports/NetWorth'
import { Change } from '../ui/Change'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { Spark } from '../ui/Spark'

export function MarketBlock({ accounts }: { accounts: Account[] }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const query = useQuery(allPositionsQuery(space.id))
  const list = query.data ? markets(query.data.positions) : []
  const history = useQuery({ ...securitiesQuery(space.id, yearBefore(today())), enabled: list.length > 0 })
  // Without an account of securities there is nothing to keep a place for.
  if (query.data ? !list.length : !accounts.some((a) => a.type === 'invest' && !a.closed)) return null
  const unpriced = list.reduce((n, m) => n + m.unpriced, 0)
  const left = query.data?.left_out ?? 0
  const notes = [unpriced && t('marketUnpriced', { count: unpriced }), left && t('withoutBalanceOnly', { count: left })]
    .filter(Boolean)
    .join(' · ')
  return (
    <section className="home-market" aria-labelledby="home-market">
      <div className="section-head">
        <h2 id="home-market">{t('marketTitle')}</h2>
        <Link to="/portfolio" aria-label={`${t('seeAll')} : ${t('marketTitle')}`}>
          {t('seeAll')}
        </Link>
      </div>
      {!query.data ? (
        <Pending queries={[query]} />
      ) : (
        <div className="card">
          {list.map((m) => (
            <div key={m.currency} className="market">
              {/* Nothing priced is not worth nothing. */}
              {m.positions.some((p) => p.value) ? (
                <Money value={m.value} currency={m.currency} emphasis />
              ) : (
                <span className="out-of-range">
                  {m.currency} : {t('noPrice')}
                </span>
              )}
              {m.moved !== undefined && (
                <p>
                  <Change ratio={m.moved} /> <span className="hint">{t('marketSincePrice')}</span>
                </p>
              )}
              <Spark
                points={history.data?.currencies.find((l) => l.currency === m.currency)?.points.map((p) => ({ day: p.date, value: p.balance?.amount })) ?? []}
              />
              {m.movers.length > 0 && (
                <ul className="list">
                  {m.movers.map((p) => (
                    <li key={p.id} className="mover">
                      <span>{p.name}</span>
                      <Change ratio={Number(p.move!.ratio)} />
                    </li>
                  ))}
                </ul>
              )}
            </div>
          ))}
          {notes && <p className="hint">{notes}</p>}
        </div>
      )}
    </section>
  )
}
