// One movement of a position, as a row that opens it for who may change it.
import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { writtenDate } from '../operations/fields'
import { Money } from '../ui/Money'
import { decimalText, ownText } from './format'
import type { Holding, Trade } from './queries'

export const some = (m?: { amount: string }) => !!m && /[1-9]/.test(m.amount)

export function TradeRow({ holding: h, trade, editable }: { holding: Holding; trade: Trade; editable: boolean }) {
  const { t, i18n } = useTranslation()
  const sign = ['sell', 'out', 'fee'].includes(trade.kind) ? '−' : '+'
  const quantity =
    trade.kind === 'split'
      ? `${decimalText(trade.quantity, i18n.language)} : ${decimalText(trade.per ?? '1', i18n.language)}`
      : trade.kind !== 'dividend' && `${sign}${ownText(trade.quantity, i18n.language)} ${h.symbol}`
  const row = (
    <>
      <span className="name">{t(`trade_${trade.swap_id ? 'swap' : trade.kind}`)}</span>
      <span className="value">
        {['buy', 'sell', 'dividend', 'in'].includes(trade.kind) && trade.amount && <Money value={trade.amount.amount} currency={trade.amount.currency} />}
      </span>
      <span className="sub">
        {[
          writtenDate(trade.day),
          quantity,
          some(trade.fee) && `${t(trade.kind === 'dividend' ? 'withheld' : 'fees')} ${ownText(trade.fee.amount, i18n.language, 2)}`,
          trade.cancelled && t('cancelled'),
        ]
          .filter(Boolean)
          .join(' · ')}
      </span>
      {editable && <ChevronRight aria-hidden="true" className="chevron" />}
    </>
  )
  return (
    <li className={trade.cancelled ? 'cancelled' : undefined}>
      {editable ? (
        <Link to={`/accounts/${h.account_id}/trade/${trade.id}?holding=${h.id}`} className="position">
          {row}
        </Link>
      ) : (
        <span className="position">{row}</span>
      )}
    </li>
  )
}
