// What a balance is expected to become: today's, real, then dashed and said "Planned": the operations
// and series to come, and the habits of the last months.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { accountsQuery } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { inSentence } from '../i18n'
import { dateText, shiftDate } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { Card } from '../ui/Card'
import { Curve } from '../ui/Curve'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { ofCurrency, ThatDay } from '../ui/ThatDay'
import { amountsHidden } from '../theme'
import { Segments } from './Segments'
import { WhatIfForm } from './WhatIfForm'
import { withHypotheses, type Hypothesis } from './whatIf'
import { FiguresTable } from '../ui/Figures'
import { moneyTick } from '../ui/scale'

type Line = components['schemas']['ForecastLine']
type Months = '3' | '6' | '12'

const key = (l: Line) => l.account_id ?? l.currency

export function Forecast() {
  const { t } = useTranslation()
  const { space } = useSession()
  const [months, setMonths] = useState<Months>('3')
  const [chosen, setChosen] = useState('')
  const field = useId()
  // Per line, an amount belonging to one currency; gone with the page.
  const [supposed, setSupposed] = useState<Record<string, Hypothesis[]>>({})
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
    <section aria-label={t('forecast')} className="forecast no-print">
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
          {line && (
            <Ahead
              key={`${key(line)} ${months}`}
              line={line}
              title={nameOf(line)}
              until={report.data.until}
              hypotheses={supposed[key(line)] ?? []}
              onHypotheses={(list) => setSupposed((all) => ({ ...all, [key(line)]: list }))}
            />
          )}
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

function Ahead({ line, title, until, hypotheses, onHypotheses }: {
  line: Line
  title: string
  until: string
  hypotheses: Hypothesis[]
  onHypotheses: (list: Hypothesis[]) => void
}) {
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
  const today = points[0].date
  const what = hypotheses.length > 0 ? withHypotheses(line, hypotheses) : undefined
  const { space } = useSession()
  const accounts = useQuery(accountsQuery(space.id)).data?.accounts
  const of: Record<string, string> | undefined = line.account_id
    ? { account: line.account_id }
    : accounts && ofCurrency(accounts, currency, (a) => a.in_total && !a.closed)
  const planned: Record<string, string> | undefined = of && { ...of, state: 'planned' }
  // What is late is expected tomorrow: the list of that day reaches back to it.
  const tomorrow = shiftDate(today, 1)
  // A large estimate is written without cents, as everywhere on this card.
  const rounded = (value: string, about?: boolean) => !!about && Math.abs(Number(value)) > 5
  return (
    <Card className="forecast-card">
      <h2>{title}</h2>
      <div className="forecast-sides">
        <div className="stack">
          <p>
            {lowest.date === today ? (
              t('lowestToday')
            ) : (
              <>
                {t('expectedLowest', { date: day(lowest.date) })} {estimate(lowest.balance)}
              </>
            )}
          </p>
          {below && minimum && (
            <p className="forecast-below">
              {below === today ? t('belowAlready') : t(line.below_about ? 'belowAround' : 'belowFrom', { date: day(below) })} {money(minimum)}
            </p>
          )}
          {what && (
            <>
              <p className="what-if-lowest">
                {t('whatIfLowest', { date: day(what.lowest.date) })} {estimate(what.lowest.balance)}, {t('insteadOf')} {estimate(lowest.balance)}
              </p>
              {what.below && minimum && (
                <p className="forecast-below">
                  {t('whatIfBelow', { date: day(what.below) })} {money(minimum)}
                </p>
              )}
            </>
          )}
          <WhatIfForm currency={currency} today={today} list={hypotheses} onChange={onHypotheses} />
        </div>
        <div className="stack">
          <Curve
            label={t('forecastChart', { name: title, from: day(today), to: day(until) })}
            points={points.map((p) => ({ day: p.date, value: p.balance.amount }))}
            when={(date) => (date === today ? day(date) : t('expectedSpan', { date: day(date) }))}
            approximate={line.estimated ? (p) => p.day > today : undefined}
            say={(value, about) => <Money value={value} currency={currency} round={rounded(value, about)} />}
            text={(value, about) =>
              rounded(value, about) && !amountsHidden()
                ? `${new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 0 }).format(value as `${number}`)}\u00a0${currency}`
                : formatMoney({ amount: value, currency }, i18n.language)
            }
            level={minimum && { value: minimum.amount, label: t('minimum') }}
            tick={moneyTick(i18n.language)}
            behind={what?.points}
            behindName={what && t('whatIfLine')}
          >
            {(from, to) =>
              // Nothing is planned on today: what is due today is expected tomorrow.
              to > today && planned && (
                <ThatDay from={from} to={to} filter={from > tomorrow ? planned : { ...planned, from: '' }} />
              )
            }
          </Curve>
        </div>
        <div className="stack">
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
              {Number(line.left_out.spent.amount) !== 0 && <> {inSentence(t('spent'), i18n.language)} {money(line.left_out.spent, true)}</>}
              {Number(line.left_out.received.amount) !== 0 && <> {inSentence(t('receivedSide'), i18n.language)} {money(line.left_out.received, true)}</>}
              {(Number(line.left_out.spent.amount) !== 0 || Number(line.left_out.received.amount) !== 0) && ' ·'}{' '}
              {line.left_out.operations.map((o) => (
                <Link key={`${o.id} ${o.amount.amount}`} className="left-out" to={`/operations/${o.id}`}>
                  {day(o.date)} ({money(o.amount, true)})
                </Link>
              ))}
            </p>
          )}
          {line.stopped ? <p className="hint">{t('stoppedSeries', { count: line.stopped })}</p> : null}
          <FiguresTable
            title={title}
            column={t('balance')}
            rows={() =>
              points.map((p) => ({
                key: p.date,
                head: p.date === today ? day(p.date) : t('expectedSpan', { date: day(p.date) }),
                cell: p.date === today ? money(p.balance) : estimate(p.balance),
              }))
            }
          />
        </div>
      </div>
    </Card>
  )
}
