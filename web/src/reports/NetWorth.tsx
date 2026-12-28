// What the accounts were worth at the end of each step: a line and the same figures in a table, per currency.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { accountsQuery } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText, shiftMonth, today } from '../lib/dateInput'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { runs } from './runs'
import { Segments } from './Segments'

type Line = components['schemas']['NetWorthReport']['currencies'][number]
type Period = 'month' | 'year' | 'all'

export function NetWorth() {
  const { t } = useTranslation()
  const { space } = useSession()
  const [period, setPeriod] = useState<Period>('year')
  const accounts = useQuery(accountsQuery(space.id))
  // From the first account on, those whose balance alone is seen having no history.
  const opened = accounts.data?.accounts.flatMap((a) => a.opening_date ?? []).sort()[0]
  const query =
    period === 'month' ? ({ step: 'day' } as const)
    : period === 'year' || !opened || opened > today() ? ({ step: 'week' } as const)
    : { from: opened, step: opened < shiftMonth(today(), -120) ? ('quarter' as const) : ('month' as const) }
  const report = useQuery({
    queryKey: ['net-worth', space.id, query],
    placeholderData: keepPreviousData,
    queryFn: async () =>
      (await api.GET('/spaces/{space}/reports/net-worth', { params: { path: { space: space.id }, query } })).data!,
  })
  return (
    <section aria-labelledby="net-worth" className="no-print">
      <h2 id="net-worth">{t('netWorth')}</h2>
      <Segments
        label={t('netWorthStep')}
        value={period}
        options={[
          ['month', t('curveMonth')],
          ['year', t('curveYear')],
          ['all', t('curveAll')],
        ]}
        onChange={setPeriod}
      />
      {!report.data ? (
        <Pending queries={[report]} />
      ) : (
        <>
          {report.data.currencies.map((line) => (
            <History key={line.currency} line={line} />
          ))}
          {report.data.out_of_range?.map((currency) => (
            <p key={currency} className="out-of-range">
              {t('outOfRange', { currency })}
            </p>
          ))}
          {report.data.left_out > 0 && <p className="hint">{t('leftOut', { count: report.data.left_out })}</p>}
          {!report.data.currencies.length && !report.data.out_of_range && <p>{t('noHistory')}</p>}
        </>
      )}
    </section>
  )
}

const width = 320
const height = 120
const margin = 6

function History({ line }: { line: Line }) {
  const { t, i18n } = useTranslation()
  const { currency, points } = line
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  // Floats place the dots; the figures shown are the amounts as they came.
  // A day on which nothing of the currency is known has no dot.
  const known = points.flatMap((p) => (p.balance ? [{ date: p.date, balance: p.balance }] : []))
  const values = known.map((p) => Number(p.balance.amount))
  const low = Math.min(...values)
  const high = Math.max(...values)
  const x = (i: number) => (points.length < 2 ? width / 2 : margin + (i * (width - 2 * margin)) / (points.length - 1))
  const y = (v: number) => (high === low ? height / 2 : margin + ((high - v) * (height - 2 * margin)) / (high - low))
  const last = points[points.length - 1]
  const unpriced = last.unpriced && <p className="hint">{t('unpriced', { what: last.unpriced.join(', ') })}</p>
  if (!known.length) {
    return (
      <Card className="history-card">
        <h3>{t('netWorthIn', { currency })}</h3>
        <p className="now">{t('valueUnknown')}</p>
        {unpriced}
      </Card>
    )
  }
  const highest = known[values.indexOf(high)].balance
  const lowest = known[values.indexOf(low)].balance
  return (
    <Card className="history-card">
      <h3>{t('netWorthIn', { currency })}</h3>
      <p className="now">
        {last.balance ? <Money value={last.balance.amount} currency={currency} emphasis /> : t('valueUnknown')}
      </p>
      {unpriced}
      <p className="hint">
        {t('highest')} <Money value={highest.amount} currency={currency} />
      </p>
      <svg
        className="line-chart"
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={t('chartLabel', { currency, from: day(points[0].date), to: day(last.date) })}
      >
        {low < 0 && high > 0 && <line className="zero" x1={0} x2={width} y1={y(0)} y2={y(0)} />}
        {/* A day without a figure leaves a gap. */}
        {runs(points.map((p) => (p.balance ? Number(p.balance.amount) : undefined))).map((run) => (
          <g key={run[0][0]}>
            <polyline points={run.map(([i, v]) => `${x(i)},${y(v)}`).join(' ')} />
            {/* Dots while they can be told apart, and where there is no line to see. */}
            {(points.length <= 13 || run.length === 1) &&
              run.map(([i, v]) => <circle key={points[i].date} cx={x(i)} cy={y(v)} r={3} />)}
          </g>
        ))}
      </svg>
      <p className="hint">
        {t('lowest')} <Money value={lowest.amount} currency={currency} />
      </p>
      <p className="hint span">
        <span>{day(points[0].date)}</span>
        <span>{day(last.date)}</span>
      </p>
      <details>
        <summary className="button plain">{t('figures')}</summary>
        <table>
          <caption className="sr-only">{t('netWorthIn', { currency })}</caption>
          <thead>
            <tr>
              <th scope="col">{t('date')}</th>
              <th scope="col">{t('balance')}</th>
            </tr>
          </thead>
          <tbody>
            {points.map((p) => (
              <tr key={p.date}>
                <th scope="row">{day(p.date)}</th>
                <td>
                  {p.balance ? <Money value={p.balance.amount} currency={currency} /> : t('valueUnknown')}
                  {p.unpriced && <small className="hint">{t('unpriced', { what: p.unpriced.join(', ') })}</small>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </Card>
  )
}
