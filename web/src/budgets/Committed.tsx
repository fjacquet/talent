import { useTranslation } from 'react-i18next'
import type { Category } from '../api/queries'
import { shareText } from '../lib/share'
import { round } from '../money/money'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { useWide } from '../ui/useWide'
import { committed } from './spoken'
import type { Budget } from './queries'

/** Fixed, adjustable, left: a bar with its shares, and on a computer the amounts a month. */
export function Committed({ budget, name, categories }: { budget: Budget; name?: string; categories: Map<string, Category> }) {
  const { t, i18n } = useTranslation()
  const wide = useWide()
  const parts = committed(budget, categories)
  if (!parts) return null
  const { shares } = parts
  const short = parts.left?.isNegative()
  const rows = [
    ['fixed', shares.fixed, parts.fixed],
    ['adjustable', shares.adjustable, parts.adjustable],
    ...(parts.left && !short ? [['left', shares.left!, parts.left] as const] : []),
  ] as const
  return (
    <Card className="committed">
      <h2>{name ? `${t('committed')} : ${name}` : t('committed')}</h2>
      <svg className="gauge" aria-hidden="true">
        <rect className="track" width="100%" height="100%" />
        <rect className="adjustable" width={`${(shares.fixed + shares.adjustable) * 100}%`} height="100%" />
        <rect className="fixed" width={`${shares.fixed * 100}%`} height="100%" />
      </svg>
      <dl>
        {rows.map(([part, share, amount]) => (
          <div key={part} className={part}>
            <dt>{t(`committed_${part}`)}</dt>
            <dd>
              <strong>{share ? shareText(share, i18n.language) : '0 %'}</strong>
              {wide && (
                <>
                  {' '}
                  <Money value={round(amount, budget.currency).amount} currency={budget.currency} />
                </>
              )}
            </dd>
          </div>
        ))}
      </dl>
      {short && (
        <p className="over">
          {t('committedShort')} <Money value={round(parts.left!.abs(), budget.currency).amount} currency={budget.currency} />
        </p>
      )}
      <p className="hint">{t('committedHint')}</p>
    </Card>
  )
}
