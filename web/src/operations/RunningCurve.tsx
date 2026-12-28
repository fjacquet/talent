// Above the list of a category or of a budget line: what its operations add up to, day by day, or by month.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useSession } from '../auth/session'
import { dateText, monthOf, shiftDate, shiftMonth, today } from '../lib/dateInput'
import { D, formatMoney } from '../money/money'
import { useOffline } from '../offline/Offline'
import { compared, periodMonths, periodOf } from '../reports/period'
import { Segments } from '../reports/Segments'
import { Card } from '../ui/Card'
import { Curve } from '../ui/Curve'
import { Figures } from '../ui/Figures'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { byMonth, exactMonths, pointOn, type Period, type Point } from '../ui/points'
import { ThatDay } from '../ui/ThatDay'
import { useChart } from '../ui/useChart'
import { names, type Filtering } from './FilterBar'

const ofCategory: string[] = ['category', 'side', 'currency', 'state', 'among', 'from', 'to']

/** A curve only where it adds up exactly what the list holds. */
export function RunningCurve({ filters }: { filters: Filtering }) {
  const { t } = useTranslation()
  const offline = useOffline()
  const used = names.filter((n) => filters[n])
  const counted = !filters.state || filters.state === 'posted'
  const line = !!filters.budget && !!filters.line && filters.line !== 'none' && counted && used.every((n) => n === 'budget' || n === 'state')
  const category =
    !!filters.category && !!filters.side && !!filters.currency && counted && used.every((n) => ofCategory.includes(n))
  if (!line && !category) return null
  // The device's copy adds nothing up.
  if (offline) return <p className="hint">{t('running')} : {t('needsNetwork')}</p>
  return <Running key={JSON.stringify(filters)} filters={filters} />
}

const daysBetween = (from: string, to: string) => Math.round((Date.parse(to) - Date.parse(from)) / 86_400_000)

/** The period before from to to, and how one of its days is brought into this one. */
function before(from: string, to: string) {
  const kind = (['month', 'quarter', 'year'] as const).find((k) => {
    const whole = periodOf(k, from)
    return whole.from === from && whole.to === to
  })
  const { other } = compared(kind ?? 'free', { from, to }, 'previous', today())
  const offset = daysBetween(other.from, from)
  const shift = (day: string) => (kind ? shiftMonth(day, periodMonths[kind]) : shiftDate(day, offset))
  return { ...other, shift }
}

function Running({ filters }: { filters: Filtering }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const [period, setPeriod] = useState<Period>('year')
  const [kind, setKind] = useChart('category', ['total', 'months'])
  const { category, subcategories, side, currency, among, budget, line, date } = filters
  const now = today()
  const dated = !!(filters.from || filters.to)
  const from = dated ? filters.from : period === 'all' ? '' : shiftMonth(now, period === 'month' ? -1 : -12)
  const selection = {
    category,
    side: side as 'spent' | 'received',
    currency,
    ...(subcategories && { subcategories: true }),
    ...(among && { among: among.split(',') }),
  }
  const running = <Q extends object>(query: Q) => ({
    queryKey: ['operations', space.id, 'running', query],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/reports/running', { params: { path: { space: space.id }, query } })).data!,
  })
  const report = useQuery({
    ...running(budget ? { budget, line, date } : { ...selection, ...(from && { from }), ...(filters.to && { to: filters.to }) }),
    placeholderData: keepPreviousData,
  })
  const end = filters.to || now
  const other = !budget && from && from <= end ? before(from, end) : undefined
  const last = useQuery({
    ...running({ ...selection, from: other?.from, to: other?.to }),
    enabled: !!other,
    placeholderData: keepPreviousData,
  })

  const data = report.data
  const stale = report.isPlaceholderData || (!!other && last.isPlaceholderData)
  const points: Point[] = data?.points.map((p) => ({ day: p.date, value: p.balance?.amount })) ?? []
  const months = !budget && data && exactMonths(data.from, points) ? byMonth(points) : []
  const byMonths = kind === 'months' && months.length > 1
  const choices = !dated && !budget
  // A budget line with nothing counted has nothing to show, nor a period that has not begun.
  if (data && !data.points.length && (budget || dated)) return null

  const money = data?.points.find((p) => p.balance)?.balance?.currency ?? currency
  const title = t(budget ? 'runningLine' : side === 'received' ? 'runningReceived' : 'runningSpent', { currency: money })
  const day = (d: string) => dateText(d, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  const monthName = (d: string) => dateText(d, i18n.language, { month: 'long', year: 'numeric' })
  const underWay = (d: string) =>
    d.slice(0, 7) === now.slice(0, 7) && data!.to >= now ? `${monthName(d)}, ${t('monthUnderWay')}` : monthName(d)
  // One point a day of the period before, brought into this one: of two that fall on one day, the later.
  const behind: Point[] | undefined =
    other && last.data
      ? [...new Map(last.data.points.map((p) => [other.shift(p.date), p.balance?.amount]))].map(([d, value]) => ({ day: d, value }))
      : undefined
  const change = (chosen: string, value: string) => {
    if (!behind || byMonths) return null
    const difference = new D(value).minus(pointOn(behind, chosen)?.value ?? '0')
    if (difference.isZero()) return t('runningSame')
    return t(difference.gt(0) ? 'runningMore' : 'runningLess', {
      amount: formatMoney({ amount: difference.abs().toFixed(), currency: money }, i18n.language),
    })
  }
  const shown: Point[] = byMonths
    ? months.map((m) => {
        const to = monthOf(`${m.month}-01`).to
        return { day: to < data!.to ? to : data!.to, value: m.value }
      })
    : points
  const label = data ? t(byMonths ? 'runningMonthsLabel' : 'runningLabel', { title, from: day(data.from), to: day(data.to) }) : ''

  return (
    <section aria-labelledby="running" className="no-print">
      <h2 id="running">{t('running')}</h2>
      {choices && (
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
      {months.length > 1 && (
        <Segments
          label={t('chartKind')}
          value={kind}
          options={[
            ['total', t('running')],
            ['months', t('runningByMonth')],
          ]}
          onChange={setKind}
        />
      )}
      {!data ? (
        <Pending queries={[report]} />
      ) : !data.points.length ? (
        <p>{t('runningEmpty')}</p>
      ) : (
        <Card className="history-card">
          <h3>{title}</h3>
          <Curve
            key={`${period} ${byMonths}`}
            stale={stale}
            label={label}
            points={shown}
            say={(value) => <Money value={value} currency={money} emphasis />}
            text={(value) => formatMoney({ amount: value, currency: money }, i18n.language)}
            when={byMonths ? underWay : undefined}
            level={data.planned && { value: data.planned.amount, label: t('runningPlanned') }}
            behind={byMonths ? undefined : behind}
            running={{ change }}
            bars={byMonths}
          >
            {(since, to) => {
              if (budget) {
                // Shifted operations stand on the first and last day: the list of the line reaches them.
                const first = to === points[0].day
                return (
                  <ThatDay
                    from={first ? '' : since}
                    to={to}
                    until={to === data.to ? '' : to}
                    filter={{ budget, line, date }}
                  />
                )
              }
              const month = monthOf(to)
              // The first point of a long step holds all from the start.
              const start = byMonths ? (month.from > data.from ? month.from : data.from) : to === points[0].day ? data.from : since
              const stop = byMonths && month.to < data.to ? month.to : to
              // The last figure counts what is dated tomorrow.
              const tomorrow = stop === now && !(filters.to && filters.to <= now)
              return (
                <ThatDay
                  from={start}
                  to={stop}
                  until={tomorrow ? shiftDate(stop, 1) : stop}
                  filter={{
                    category,
                    side,
                    currency,
                    ...(subcategories && { subcategories }),
                    ...(among && { among }),
                  }}
                />
              )
            }}
          </Curve>
          {!byMonths && !!behind?.length && (
            <p className="hint">{t('beforePeriod', { from: day(other!.from), to: day(other!.to) })}</p>
          )}
          <Figures
            title={title}
            column={t(byMonths ? 'runningByMonth' : 'running')}
            currency={money}
            rows={shown.map((p) => ({ date: p.day, balance: p.value === undefined ? undefined : { amount: p.value } }))}
            day={byMonths ? underWay : day}
          />
        </Card>
      )}
    </section>
  )
}
