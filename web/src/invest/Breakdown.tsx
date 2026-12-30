// What the securities of one currency are made of, and what each position gained. The bars only draw what
// the words say.
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { written } from '../money/money'
import { amountsHidden } from '../theme'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import type { Position } from './queries'
import { gains, shares, type Market } from './sums'

const Name = ({ of: p }: { of: Position }) => (
  <Link to={`/holdings/${p.id}`} className="name" title={p.name}>
    {p.name}
  </Link>
)

export function Breakdown({ market }: { market: Market }) {
  const { t, i18n } = useTranslation()
  const parts = shares(market)
  const gained = gains(market)
  const percent = new Intl.NumberFormat(i18n.language, { style: 'percent', maximumFractionDigits: 1 })
  // Their lengths would tell the hidden amounts.
  const drawn = !amountsHidden()
  return (
    <div className="columns breakdown">
      {parts.length >= 2 && (
        <Card>
          <h3>{t('marketShares')}</h3>
          <ul>
            {parts.map((part) => (
              <li key={part.position?.id ?? ''}>
                {part.position ? <Name of={part.position} /> : <span className="name">{t('marketOthers', { n: part.others })}</span>}
                <span>{written(percent.formatToParts(part.share))}</span>
                <svg className="bar" aria-hidden="true">
                  <rect width={`${part.share * 100}%`} height="100%" />
                </svg>
              </li>
            ))}
          </ul>
        </Card>
      )}
      {gained.length >= 2 && (
        <Card>
          <h3>{t('marketGains')}</h3>
          <ul>
            {gained.map(({ position, ratio }) => (
              <li key={position.id}>
                <Name of={position} />
                <Money value={position.unrealised!.amount} currency={position.unrealised!.currency} signed />
                {drawn && (
                  <svg className={ratio < 0 ? 'bar loss' : 'bar gain'} aria-hidden="true">
                    <rect x={`${50 + Math.min(ratio, 0) * 50}%`} width={`${Math.abs(ratio) * 50}%`} height="100%" />
                    <line x1="50%" x2="50%" y1="0" y2="100%" />
                  </svg>
                )}
              </li>
            ))}
          </ul>
        </Card>
      )}
    </div>
  )
}
