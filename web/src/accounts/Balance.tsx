import { useTranslation } from 'react-i18next'
import { Money } from '../ui/Money'

/** A figure of the books. One that is too large to be an amount is said, never shown as zero. */
export function Balance({ currency, amount, emphasis }: { currency: string; amount?: string; emphasis?: boolean }) {
  const { t } = useTranslation()
  if (amount === undefined) return <span className="out-of-range">{t('outOfRange', { currency })}</span>
  return <Money value={amount} currency={currency} emphasis={emphasis} />
}

/** One line per currency, never added together. */
export function Totals({ totals, outOfRange = [] }: { totals: { amount: string; currency: string }[]; outOfRange?: string[] }) {
  const { t } = useTranslation()
  if (!totals.length && !outOfRange.length) return null
  return (
    <div className="totals">
      <span>{t('totalAccounts')}</span>
      <span className="values">
        {totals.map((total) => (
          <Balance key={total.currency} currency={total.currency} amount={total.amount} />
        ))}
        {outOfRange.map((currency) => (
          <Balance key={currency} currency={currency} />
        ))}
      </span>
    </div>
  )
}
