import { useTranslation } from 'react-i18next'
import type { Account } from '../api/queries'
import { Money } from '../ui/Money'
import { accountTotals } from './total'

/** A figure of the books. One that is too large to be an amount is said, never shown as zero. */
export function Balance({ currency, amount, emphasis }: { currency: string; amount?: string; emphasis?: boolean }) {
  const { t } = useTranslation()
  if (amount === undefined) return <span className="out-of-range">{t('outOfRange', { currency })}</span>
  return <Money value={amount} currency={currency} emphasis={emphasis} />
}

type Unpriced = NonNullable<Account['unpriced']>

/** What a figure lacks for want of a price. */
export function Missing({ unpriced }: { unpriced?: Unpriced }) {
  const { t } = useTranslation()
  if (!unpriced?.length) return null
  return <span className="hint unpriced">{t('unpriced', { what: unpriced.map((u) => u.name ?? u.currency).join(', ') })}</span>
}

/** The value of the positions of an account of securities, beside its money. */
export function Positions({ account }: { account: Account }) {
  const { t } = useTranslation()
  if (!account.values?.length && !account.unpriced?.length) return null
  return (
    <span className="positions-value">
      {account.values?.map((v) => (
        <span key={v.currency}>
          {t('positionsValue')} <Money value={v.amount} currency={v.currency} />
        </span>
      ))}
      <Missing unpriced={account.unpriced} />
    </span>
  )
}

/** On the head of an account of securities: money and positions together, per currency. */
export function AccountTotal({ account }: { account: Account }) {
  const { t } = useTranslation()
  if (!account.values?.length && !account.unpriced?.length) return null
  return (
    <span className="account-total">
      {accountTotals(account).map(({ currency, amount }) => (
        <span key={currency}>
          {t('accountTotal')} <Balance currency={currency} amount={amount} />
        </span>
      ))}
    </span>
  )
}

/** One line per currency, never added together. */
export function Totals({ totals, outOfRange = [], unpriced }: { totals: { amount: string; currency: string }[]; outOfRange?: string[]; unpriced?: Unpriced }) {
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
        <Missing unpriced={unpriced} />
      </span>
    </div>
  )
}
