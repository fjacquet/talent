// The price of a position day by day, with its purchases and sales on the line, and the way to its page at
// the source.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { dateText, today } from '../lib/dateInput'
import { Segments } from '../reports/Segments'
import { Card } from '../ui/Card'
import { Curve } from '../ui/Curve'
import { Block, useDays } from '../ui/ThatDay'
import { carried, during, knownDays, pointOn, thinned, type Period } from '../ui/points'
import { decimalText } from './format'
import type { Holding } from './queries'
import { SeeOnYahoo } from './Quotes'
import { TradeRow } from './TradeRow'

const into = ['buy', 'in']
const out = ['sell', 'out']

export function PriceCurve({ holding: h }: { holding: Holding }) {
  const { t, i18n } = useTranslation()
  const [period, setPeriod] = useState<Period>('year')
  const symbol = h.quote_symbol !== '-' && h.quote_symbol
  // A server older than this interface sends none.
  const curve = h.curve ?? []
  // One price is no line.
  if (curve.length < 2 && !symbol) return null
  // Every day has the last price known on it. The server's day may be a day ahead of the device's.
  const last = curve.at(-1)?.day ?? ''
  const to = last > today() ? last : today()
  const prices = curve.map((p) => ({ day: p.day, value: p.price }))
  const daily = during(carried(prices, prices[0]?.day ?? to, to), period, today())
  const points = thinned(daily)
  const currency = h.price_currency ?? h.currency
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  const price = (value: string) => `${decimalText(value, i18n.language, 2)} ${currency}`
  // Highest and lowest of every day of the period, also of those that the line leaves out.
  const values = daily.map((p) => Number(p.value))
  const high = daily[values.indexOf(Math.max(...values))]?.value ?? ''
  const low = daily[values.indexOf(Math.min(...values))]?.value ?? ''
  // A price carried into the period is said with its own day.
  const [start, end] = [daily[0], daily[daily.length - 1]]
  const opening = start?.known && start.known !== start.day ? ` (${t('quotesDay', { day: day(start.known) })})` : ''
  const marks = h.trades
    .filter((trade) => !trade.cancelled && [...into, ...out].includes(trade.kind) && pointOn(points, trade.day))
    .map((trade) => ({ day: trade.day, hollow: out.includes(trade.kind) }))
  return (
    <Card className="history-card price-curve">
      <h2>{t('curve')}</h2>
      {curve.length > 1 && (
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
      {knownDays(daily) < 2 ? (
        <p className="hint">{t('curveShort')}</p>
      ) : (
        <>
          <Curve
            key={period}
            label={t('curveLabel', {
              currency,
              from: day(start.day),
              to: day(end.day),
              first: price(start.value!) + opening,
              last: price(end.value!),
              high: price(high),
              low: price(low),
            })}
            points={points}
            say={price}
            text={price}
            percent
            marks={marks}
          >
            {(from, to) => <Moved holding={h} from={from} to={to} />}
          </Curve>
          <p className="hint">
            {t('highest')} {price(high)}
          </p>
          <p className="hint">
            {t('lowest')} {price(low)}
          </p>
          {marks.length > 0 && (
            <p className="hint curve-key">
              {[false, true].filter((sold) => marks.some((m) => m.hollow === sold)).map((sold) => (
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

/** The movements of the position on the days that the chosen point covers: all are already here. */
function Moved({ holding: h, from, to }: { holding: Holding; from: string; to: string }) {
  const { t } = useTranslation()
  const words = useDays(from, to)
  const moved = h.trades.filter((trade) => !trade.cancelled && trade.day >= from && trade.day <= to)
  if (!moved.length) return <Block title={words('nothingThatDay', 'nothingSpan')} />
  const rows = (list: Holding['trades']) => list.map((trade) => <TradeRow key={trade.id} holding={h} trade={trade} editable={false} />)
  return (
    <Block title={words('thatDay', 'thatSpan')}>
      <ul className="list">{rows(moved.slice(0, 3))}</ul>
      {moved.length > 3 && (
        // Closed again when the choice moves.
        <details key={`${from} ${to}`}>
          <summary className="button plain">{t('seeNTrades', { count: moved.length })}</summary>
          <ul className="list">{rows(moved.slice(3))}</ul>
        </details>
      )}
    </Block>
  )
}
