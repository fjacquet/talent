import { useTranslation } from 'react-i18next'
import { parseMoney, scaleOf } from '../money/money'
import { amountsHidden, mask } from '../theme'

/** An amount with its currency: the decimals and the code stand back, digits keep one width. */
export function Money({
  value,
  currency,
  emphasis,
  signed,
  neutral,
  round,
  bare,
}: {
  value: string
  currency: string
  emphasis?: boolean
  signed?: boolean
  /** Signed, but a plus is no income: it keeps the colour of the text. */
  neutral?: boolean
  /** An estimate already rounded: no decimals. */
  round?: boolean
  /** Without its currency, which a column or a title says. */
  bare?: boolean
}) {
  const { i18n } = useTranslation()
  const { amount } = parseMoney(value, currency)
  const digits = round ? 0 : scaleOf(currency)
  const format = new Intl.NumberFormat(i18n.language, {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
    signDisplay: signed ? 'exceptZero' : 'auto',
  })
  // A string keeps every digit: a number would be a float.
  const parts = format.formatToParts(amount as `${number}`)
  const join = (list: Intl.NumberFormatPart[]) => list.map((p) => (p.type === 'minusSign' ? '−' : p.value)).join('')
  const point = parts.findIndex((p) => p.type === 'decimal')
  const whole = point < 0 ? parts : parts.slice(0, point)
  const hidden = amountsHidden()
  const income = !hidden && signed && !neutral && parts.some((p) => p.type === 'plusSign')
  return (
    <span className={['money', income && 'in', emphasis && 'big'].filter(Boolean).join(' ')}>
      {hidden ? mask : join(whole)}
      {!hidden && point >= 0 && <span className="dec">{join(parts.slice(point))}</span>}
      {!bare && (
        <>
          {'\u00a0'}
          <span className="cur">{currency}</span>
        </>
      )}
    </span>
  )
}
