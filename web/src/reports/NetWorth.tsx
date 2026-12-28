// What the accounts were worth at the end of each step, or one account alone: a line that is read day by day
// and the same figures in a table, per currency.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { accountsQuery, type Account } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText, shiftDate, shiftMonth, today } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { Card } from '../ui/Card'
import { Curve } from '../ui/Curve'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import type { Period } from '../ui/points'
import { ofCurrency, ThatDay } from '../ui/ThatDay'
import { Segments } from './Segments'

type Line = components['schemas']['NetWorthReport']['currencies'][number]

type Level = { value: string; label: string }

/** With an account, its line alone; level is then a line to reach, in its currency. */
export function NetWorth({ account, level }: { account?: Account; level?: Level }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const [period, setPeriod] = useState<Period>('year')
  const month = { ...(account && { account: account.id }), step: 'day' } as const
  const netWorth = <Q extends typeof month | { account?: string; step: 'day' | 'auto'; from?: string }>(query: Q) => ({
    queryKey: ['net-worth', space.id, query],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/reports/net-worth', { params: { path: { space: space.id }, query } })).data!,
  })
  // An account says that it is closed, not when: the last month of its line gives the day that its year
  // is counted back from.
  const back = period === 'year' && !!account?.closed
  const closing = useQuery({ ...netWorth(month), enabled: back })
  const end = closing.data?.currencies.map((line) => line.points[line.points.length - 1].date).sort().pop()
  // A year asks every day of it; all asks the finest step that fits, from the first account on.
  const query =
    period === 'month' ? month
    : period === 'year' ? { ...month, from: shiftMonth((back && end) || today(), -12) }
    : { ...month, step: 'auto' as const }
  const id = account ? 'account-curve' : 'net-worth'
  const report = useQuery({ ...netWorth(query), enabled: !back || !!closing.data, placeholderData: keepPreviousData })
  return (
    <section aria-labelledby={id} className="no-print">
      <h2 id={id}>{t(account ? 'accountCurve' : 'netWorth')}</h2>
      <Segments
        label={t(account ? 'accountCurvePeriod' : 'netWorthStep')}
        value={period}
        options={[
          ['month', t('curveMonth')],
          ['year', t('curveYear')],
          ['all', t('curveAll')],
        ]}
        onChange={setPeriod}
      />
      {!report.data ? (
        <Pending queries={[closing, report]} />
      ) : (
        <>
          {report.data.currencies.map((line) => (
            <History key={line.currency} line={line} period={period} stale={report.isPlaceholderData} account={account} level={level} />
          ))}
          {report.data.out_of_range?.map((currency) => (
            <p key={currency} className="out-of-range">
              {t('outOfRange', { currency })}
            </p>
          ))}
          {report.data.left_out > 0 && <p className="hint">{t('leftOut', { count: report.data.left_out })}</p>}
          {!report.data.currencies.length && !report.data.out_of_range && <p>{t(account ? 'noCurve' : 'noHistory')}</p>}
        </>
      )}
    </section>
  )
}

function History({ line, period, stale, account, level }: {
  line: Line
  period: Period
  /** The figures are still those of the period before. */
  stale: boolean
  account?: Account
  level?: Level
}) {
  const { t, i18n } = useTranslation()
  const [opened, setOpened] = useState(false)
  const { space } = useSession()
  const accounts = useQuery(accountsQuery(space.id)).data?.accounts
  const { currency, points } = line
  // Over steps longer than a day, the first point also stands for all that came before it.
  const long = points.length > 1 && shiftDate(points[0].date, 1) !== points[1].date
  // An account lists its own operations, in the total or not. One of securities has money in its currency alone.
  const filter: Record<string, string> | undefined = !account
    ? accounts && ofCurrency(accounts, currency, (a) => a.in_total)
    : currency === account.currency
      ? { account: account.id, ...(account.type === 'invest' && { currency }) }
      : undefined
  const title = t(account ? 'accountCurveIn' : 'netWorthIn', { currency })
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  // Floats order the figures; those shown are the amounts as they came.
  const known = points.flatMap((p) => (p.balance ? [{ date: p.date, balance: p.balance }] : []))
  const values = known.map((p) => Number(p.balance.amount))
  const last = points[points.length - 1]
  const unpriced = (names?: string[]) => names && <p className="hint">{t('unpriced', { what: names.join(', ') })}</p>
  if (!known.length) {
    return (
      <Card className="history-card">
        <h3>{title}</h3>
        <p className="now">{t('valueUnknown')}</p>
        {unpriced(last.unpriced)}
      </Card>
    )
  }
  const highest = known[values.indexOf(Math.max(...values))].balance
  const lowest = known[values.indexOf(Math.min(...values))].balance
  return (
    <Card className="history-card">
      <h3>{title}</h3>
      <Curve
        key={period}
        stale={stale}
        label={t(account ? 'accountCurveLabel' : 'chartLabel', { currency, from: day(points[0].date), to: day(last.date) })}
        points={points.map((p) => ({ day: p.date, value: p.balance?.amount }))}
        say={(value) => <Money value={value} currency={currency} emphasis />}
        text={(value) => formatMoney({ amount: value, currency }, i18n.language)}
        level={currency === account?.currency ? level : undefined}
      >
        {(from, to) => (
          <>
            {unpriced(points.find((p) => p.date === to)?.unpriced)}
            {filter && (
              <ThatDay
                from={long && to === points[0].date ? '' : from}
                to={to}
                // The last figure counts what is dated tomorrow; a closed account ends before.
                until={to === last.date && !account?.closed ? shiftDate(to, 1) : to}
                filter={filter}
              />
            )}
          </>
        )}
      </Curve>
      <p className="hint">
        {t('highest')} <Money value={highest.amount} currency={currency} />
      </p>
      <p className="hint">
        {t('lowest')} <Money value={lowest.amount} currency={currency} />
      </p>
      {/* A year has 365 rows: written once the table is opened. */}
      <details onToggle={(e) => e.currentTarget.open && setOpened(true)}>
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
            {/* A day without any account has no row. */}
            {opened && points.filter((p) => p.balance || p.unpriced).map((p) => (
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
