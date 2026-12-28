// What a balance is expected to become: today's, real, then dashed and said "Planned": the operations
// and series to come, and the habits of the last months.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { Segments } from './Segments'

type Line = components['schemas']['ForecastLine']
type Months = '3' | '6' | '12'

const key = (l: Line) => l.account_id ?? l.currency

export function Forecast() {
  const { t } = useTranslation()
  const { space } = useSession()
  const [months, setMonths] = useState<Months>('3')
  const [chosen, setChosen] = useState('')
  const field = useId()
  const report = useQuery({
    queryKey: ['forecast', space.id, months],
    placeholderData: keepPreviousData,
    queryFn: async () =>
      (
        await api.GET('/spaces/{space}/reports/forecast', {
          params: { path: { space: space.id }, query: { months: Number(months) as 3 | 6 | 12 } },
        })
      ).data!,
  })
  const lines = report.data?.lines ?? []
  const line = lines.find((l) => key(l) === chosen) ?? lines[0]
  const nameOf = (l: Line) => (l.name ? `${l.name} (${l.currency})` : t('forecastAll', { currency: l.currency }))
  return (
    <section aria-labelledby="forecast" className="no-print">
      <h2 id="forecast">{t('forecast')}</h2>
      <Segments
        label={t('forecastSpan')}
        value={months}
        options={[
          ['3', t('monthsAhead', { count: 3 })],
          ['6', t('monthsAhead', { count: 6 })],
          ['12', t('monthsAhead', { count: 12 })],
        ]}
        onChange={setMonths}
      />
      {!report.data ? (
        <Pending queries={[report]} />
      ) : (
        <>
          {lines.length > 1 && (
            <div className="field">
              <label htmlFor={field}>{t('account')}</label>
              <select id={field} value={key(line)} onChange={(event) => setChosen(event.target.value)}>
                {lines.map((l) => (
                  <option key={key(l)} value={key(l)}>
                    {nameOf(l)}
                  </option>
                ))}
              </select>
            </div>
          )}
          {line && <Ahead line={line} title={nameOf(line)} until={report.data.until} />}
          {report.data.out_of_range?.map((currency) => (
            <p key={currency} className="out-of-range">
              {t('outOfRange', { currency })}
            </p>
          ))}
          {!line && !report.data.out_of_range && <p>{t('noForecast')}</p>}
        </>
      )}
    </section>
  )
}

const width = 320
const height = 120
const margin = 6

function Ahead({ line, title, until }: { line: Line; title: string; until: string }) {
  const { t, i18n } = useTranslation()
  const { currency, points, habits, lowest, minimum, below } = line
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  const money = (value: { amount: string }, signed?: boolean) => (
    <Money value={value.amount} currency={currency} signed={signed} neutral={signed} />
  )
  // What habits are part of is said as the estimate it is; a zero is a zero.
  const estimate = (value: { amount: string }, signed?: boolean) =>
    line.estimated && Number(value.amount) !== 0 ? (
      <>
        {t('about')} <Money value={value.amount} currency={currency} signed={signed} neutral={signed} round={Math.abs(Number(value.amount)) > 5} />
      </>
    ) : (
      money(value, signed)
    )
  // Floats place the line; the figures shown are the amounts as they came.
  const time = (date: string) => Date.parse(date)
  const values = points.map((p) => Number(p.balance.amount))
  const floor = minimum && Number(minimum.amount)
  const low = Math.min(...values, floor ?? Infinity)
  const high = Math.max(...values, floor ?? -Infinity)
  const first = time(points[0].date)
  const x = (date: string) => margin + ((time(date) - first) * (width - 2 * margin)) / (time(until) - first || 1)
  const y = (v: number) => (high === low ? height / 2 : margin + ((high - v) * (height - 2 * margin)) / (high - low))
  const today = points[0].date
  return (
    <Card className="forecast-card">
      <h3>{title}</h3>
      <dl className="forecast-figures">
        <dt>{t('balanceToday')}</dt>
        <dd>{money(line.today)}</dd>
        <dt>{t('expectedComing')}</dt>
        <dd>{money(line.planned, true)}</dd>
        {habits && (
          <>
            <dt>{t('expectedHabitsSpent')}</dt>
            <dd>{estimate(habits.spent, true)}</dd>
            <dt>{t('expectedHabitsReceived')}</dt>
            <dd>{estimate(habits.received, true)}</dd>
          </>
        )}
        <dt className="expected">{t('expectedOn', { date: day(until) })}</dt>
        <dd className="expected">{estimate(line.end)}</dd>
      </dl>
      <p className="hint">
        {!habits
          ? t('noHabits')
          : habits.months
            ? t('habitsFrom', { count: habits.months })
            : t('habitsSum')}
      </p>
      {habits && line.without_habits ? <p className="hint">{t('withoutHabits', { count: line.without_habits })}</p> : null}
      {line.estimated && <p className="hint">{t('roundedSum')}</p>}
      {line.left_out && (
        <p className="hint">
          {t('leftOutExceptional')}
          {Number(line.left_out.spent.amount) !== 0 && <> {t('spent').toLocaleLowerCase(i18n.language)} {money(line.left_out.spent, true)}</>}
          {Number(line.left_out.received.amount) !== 0 && <> {t('receivedSide').toLocaleLowerCase(i18n.language)} {money(line.left_out.received, true)}</>}
          {(Number(line.left_out.spent.amount) !== 0 || Number(line.left_out.received.amount) !== 0) && ' ·'}{' '}
          {line.left_out.operations.map((o) => (
            <Link key={`${o.id} ${o.amount.amount}`} className="left-out" to={`/operations/${o.id}`}>
              {day(o.date)} ({money(o.amount, true)})
            </Link>
          ))}
        </p>
      )}
      {line.stopped ? <p className="hint">{t('stoppedSeries', { count: line.stopped })}</p> : null}
      {below && minimum && (
        <p className="forecast-below">
          {below === today ? t('belowAlready') : t(line.below_about ? 'belowAround' : 'belowFrom', { date: day(below) })} {money(minimum)}
        </p>
      )}
      <svg
        className="line-chart expected-line"
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={t('forecastChart', { name: title, from: day(today), to: day(until) })}
      >
        {low < 0 && high > 0 && <line className="zero" x1={0} x2={width} y1={y(0)} y2={y(0)} />}
        {floor !== undefined && <line className="floor" x1={0} x2={width} y1={y(floor)} y2={y(floor)} />}
        <polyline points={points.map((p, i) => `${x(p.date)},${y(values[i])}`).join(' ')} />
        <circle cx={x(today)} cy={y(values[0])} r={3} />
      </svg>
      <p className="hint span">
        <span>{day(today)}</span>
        <span>{t('expectedSpan', { date: day(until) })}</span>
      </p>
      <p className="hint">
        {lowest.date === today ? (
          t('lowestToday')
        ) : (
          <>
            {t('expectedLowest', { date: day(lowest.date) })} {estimate(lowest.balance)}
          </>
        )}
      </p>
      <details>
        <summary className="button plain">{t('figures')}</summary>
        <table>
          <caption className="sr-only">{title}</caption>
          <thead>
            <tr>
              <th scope="col">{t('date')}</th>
              <th scope="col">{t('balance')}</th>
            </tr>
          </thead>
          <tbody>
            {points.map((p) => (
              <tr key={p.date}>
                <th scope="row">{p.date === today ? day(p.date) : t('expectedSpan', { date: day(p.date) })}</th>
                <td>{p.date === today ? money(p.balance) : estimate(p.balance)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </Card>
  )
}
