// What the positions of a currency are worth. Nothing priced is not worth nothing: it is said.
import { useTranslation } from 'react-i18next'
import { Money } from '../ui/Money'
import type { Market } from './sums'

export function MarketValue({ market: m }: { market: Market }) {
  const { t } = useTranslation()
  return m.positions.some((p) => p.value) ? (
    <Money value={m.value} currency={m.currency} emphasis />
  ) : (
    <span className="out-of-range">
      {m.currency} : {t('noPrice')}
    </span>
  )
}
