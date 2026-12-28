// The price of a position day by day, with its purchases and sales on the line, and the way to its page at the source.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { dateText, today } from '../lib/dateInput'
import { Segments } from '../reports/Segments'
import { Card } from '../ui/Card'
import { during, pointOn, type Period } from './curve'
import { decimalText } from './format'
import type { Holding } from './queries'
import { SeeOnYahoo } from './Quotes'

const width = 320
const height = 140
const margin = 6
const into = ['buy', 'in']
const out = ['sell', 'out']

export function PriceCurve({ holding: h }: { holding: Holding }) {
  const { t, i18n } = useTranslation()
  const [period, setPeriod] = useState<Period>('year')
  const symbol = h.quote_symbol !== '-' && h.quote_symbol
  // One price is no line.
  if (h.curve.length < 2 && !symbol) return null
  const points = during(h.curve, period, today())
  const currency = h.price_currency ?? h.currency
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  const price = (value: string) => `${decimalText(value, i18n.language, 2)} ${currency}`
  // Floats place the line; the prices shown are those that came.
  const values = points.map((p) => Number(p.price))
  const [low, high] = [Math.min(...values), Math.max(...values)]
  const [first, last] = [points[0], points[points.length - 1]]
  const time = (date: string) => Date.parse(date)
  const x = (date: string) => margin + ((time(date) - time(first.day)) * (width - 2 * margin)) / (time(last.day) - time(first.day))
  const y = (value: string) => (high === low ? height / 2 : margin + ((high - Number(value)) * (height - 2 * margin)) / (high - low))
  const moves = points.length < 2 ? [] : h.trades.flatMap((trade) => {
    const on = trade.cancelled || ![...into, ...out].includes(trade.kind) ? undefined : pointOn(points, trade.day)
    return on ? [{ id: trade.id, on, sold: out.includes(trade.kind) }] : []
  })
  return (
    <Card className="history-card price-curve">
      <h2>{t('curve')}</h2>
      {h.curve.length > 1 && (
        <Segments
          label={t('curvePeriod')}
          value={period}
          options={[
            ['month', t('curveMonth')],
            ['year', t('curveYear')],
            ['all', t('curveAll')],
          ]}
          onChange={setPeriod}
        />
      )}
      {points.length < 2 ? (
        <p className="hint">{t('curveShort')}</p>
      ) : (
        <>
          <p className="hint">
            {t('highest')} {price(points[values.indexOf(high)].price)}
          </p>
          <svg
            className="line-chart"
            viewBox={`0 0 ${width} ${height}`}
            role="img"
            aria-label={t('curveLabel', {
              currency,
              from: day(first.day),
              to: day(last.day),
              first: price(first.price),
              last: price(last.price),
              high: price(points[values.indexOf(high)].price),
              low: price(points[values.indexOf(low)].price),
            })}
          >
            <polyline points={points.map((p) => `${x(p.day)},${y(p.price)}`).join(' ')} />
            {moves.map((m) => (
              <circle key={m.id} className={m.sold ? 'sold' : undefined} cx={x(m.on.day)} cy={y(m.on.price)} r={4} />
            ))}
          </svg>
          <p className="hint">
            {t('lowest')} {price(points[values.indexOf(low)].price)}
          </p>
          <p className="hint span">
            <span>{day(first.day)}</span>
            <span>{day(last.day)}</span>
          </p>
          {moves.length > 0 && (
            <p className="hint curve-key">
              {[false, true].filter((sold) => moves.some((m) => m.sold === sold)).map((sold) => (
                <span key={String(sold)}>
                  <svg className="line-chart" viewBox="0 0 10 10" aria-hidden="true">
                    <circle className={sold ? 'sold' : undefined} cx={5} cy={5} r={4} />
                  </svg>
                  {t(sold ? 'curveOut' : 'curveIn')}
                </span>
              ))}
            </p>
          )}
        </>
      )}
      {symbol && <SeeOnYahoo symbol={symbol} />}
    </Card>
  )
}
