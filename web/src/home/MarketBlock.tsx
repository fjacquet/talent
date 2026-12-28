// The securities of every account that one reads: what they are worth and gained, per currency.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { MarketFigures } from '../invest/AllPositions'
import { Row } from '../invest/Portfolio'
import { allPositionsQuery } from '../invest/queries'
import { markets } from '../invest/sums'
import { Pending } from '../ui/Pending'
import { useWide } from '../ui/useWide'

/** On a computer, the largest positions of each currency: nothing is converted to compare them. */
const largest = 5

export function MarketBlock({ accounts }: { accounts: Account[] }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const wide = useWide()
  const query = useQuery(allPositionsQuery(space.id))
  // Without an account of securities there is nothing to keep a place for.
  if (query.data ? !query.data.positions.length : !accounts.some((a) => a.type === 'invest' && !a.closed)) return null
  const list = query.data ? markets(query.data.positions) : []
  const names = new Map(accounts.map((a) => [a.id, a.name]))
  const left = query.data?.left_out ?? 0
  const notes = [
    ...[
      ['marketUnpriced', list.reduce((n, m) => n + m.unpriced, 0)] as const,
      ['marketWithoutGain', list.reduce((n, m) => n + m.withoutGain, 0)] as const,
    ].flatMap(([key, count]) => (count ? [t(key, { count })] : [])),
    ...(left ? [t('withoutBalanceOnly', { count: left })] : []),
  ].join(' · ')
  const figures = (
    <>
      {list.map((market) => (
        <MarketFigures key={market.currency} market={market} notes={false} />
      ))}
      {notes && <p className="hint">{notes}</p>}
    </>
  )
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
      ) : wide ? (
        <>
          <div className="card">{figures}</div>
          <ul className="card list">
            {list.flatMap((market) =>
              market.positions
                .filter((p) => p.value)
                .slice(0, largest)
                .map((p) => (
                  <li key={p.id}>
                    <Row position={p} account={names.get(p.account_id)} />
                  </li>
                )),
            )}
          </ul>
        </>
      ) : (
        <Link to="/portfolio" className="card market-link">
          {figures}
        </Link>
      )}
    </section>
  )
}
