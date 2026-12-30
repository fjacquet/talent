// A rise or a fall: an arrow, a sign and a word, never the colour alone.
import { ArrowDown, ArrowUp } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { written } from '../money/money'

export function Change({ ratio }: { ratio: number }) {
  const { t, i18n } = useTranslation()
  const parts = new Intl.NumberFormat(i18n.language, { style: 'percent', minimumFractionDigits: 1, maximumFractionDigits: 1, signDisplay: 'exceptZero' }).formatToParts(ratio)
  // From what is written: what is said as 0,0 % has neither arrow nor colour.
  const way = parts.some((p) => p.type === 'plusSign') ? 'up' : parts.some((p) => p.type === 'minusSign') ? 'down' : undefined
  const Arrow = way === 'up' ? ArrowUp : ArrowDown
  return (
    <span className={way ? `change ${way}` : 'change'}>
      {way && (
        <>
          <Arrow aria-hidden="true" />
          <span className="sr-only">{t(way === 'up' ? 'marketRise' : 'marketFall')} </span>
        </>
      )}
      {written(parts)}
    </span>
  )
}
