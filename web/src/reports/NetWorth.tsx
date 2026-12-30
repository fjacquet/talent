// What the accounts were worth at the end of each step, or one account alone: a line that is read day by day
// and the same figures in a table, per currency.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { heldCurrencies } from '../accounts/total'
import { api } from '../api/client'
import { accountsQuery, type Account } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText, shiftDate, shiftMonth, today } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { Card } from '../ui/Card'
import { Curve } from '../ui/Curve'
import { Figures } from '../ui/Figures'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import type { Period } from '../ui/points'
import { moneyTick } from '../ui/scale'
import { ofCurrency, ThatDay } from '../ui/ThatDay'
import { layers } from './layers'
import { Segments } from './Segments'

type Line = components['schemas']['NetWorthReport']['currencies'][number]

type Level = { value: string; label: string }

export const netWorthQuery = (space: string, query: { account?: string; step: 'day' | 'auto'; from?: string }) => ({
  queryKey: ['net-worth', space, query],
  queryFn: async () => (await api.GET('/spaces/{space}/reports/net-worth', { params: { path: { space }, query } })).data!,
})

/** What a year of the curve asks: every day of the twelve months before `end`. */
export const yearBefore = (end: string) => ({ step: 'day' as const, from: shiftMonth(end, -12) })

/** With an account, its line alone; level is then a line to reach, in its currency. */
export function NetWorth({ account, level }: { account?: Account; level?: Level }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const [period, setPeriod] = useState<Period>('year')
  const month = { ...(account && { account: account.id }), step: 'day' } as const
  // An account says that it is closed, not when: the last month of its line gives the day that its year
  // is counted back from.
  const back = period === 'year' && !!account?.closed
  const closing = useQuery({ ...netWorthQuery(space.id, month), enabled: back })
  const end = closing.data?.currencies.map((line) => line.points[line.points.length - 1].date).sort().pop()
  // A year asks every day of it; all asks the finest step that fits, from the first account on.
  const query =
    period === 'month' ? month
    : period === 'year' ? { ...month, ...yearBefore((back && end) || today()) }
    : { ...month, step: 'auto' as const }
  const id = account ? 'account-curve' : 'net-worth'
  const report = useQuery({ ...netWorthQuery(space.id, query), enabled: !back || !!closing.data, placeholderData: keepPreviousData })
  const accounts = useQuery(accountsQuery(space.id)).data?.accounts
  // Among all the accounts only: the page of one keeps its curve. With none counted, the past is all there is.
  const held = !account && accounts ? heldCurrencies(accounts) : undefined
  return (
    // Alone on its page, the title of the page names it.
    <section aria-labelledby={account && id} className={account ? 'no-print' : 'worth no-print'}>
      {account && <h2 id={id}>{t('accountCurve')}</h2>}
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
          <div className="columns wide">
            {report.data.currencies.filter((line) => !held?.size || held.has(line.currency)).map((line) => (
              <History key={line.currency} line={line} period={period} stale={report.isPlaceholderData} account={account} level={level} />
            ))}
          </div>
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
  const last = points[points.length - 1]
  const Heading = account ? 'h3' : 'h2'
  const unpriced = (names?: string[]) => names && <p className="hint">{t('unpriced', { what: names.join(', ') })}</p>
  if (!points.some((p) => p.balance)) {
    return (
      <Card className="history-card">
        <Heading>{title}</Heading>
        <p className="now">{t('valueUnknown')}</p>
        {unpriced(last.unpriced)}
      </Card>
    )
  }
  // Among all the accounts only, as said above.
  const below = account ? undefined : layers(points)
  return (
    <Card className="history-card">
      <Heading>{title}</Heading>
      <Curve
        key={period}
        stale={stale}
        label={t(account ? 'accountCurveLabel' : 'chartLabel', { currency, from: day(points[0].date), to: day(last.date) })}
        points={points.map((p) => ({ day: p.date, value: p.balance?.amount }))}
        say={(value) => <Money value={value} currency={currency} emphasis />}
        text={(value) => formatMoney({ amount: value, currency }, i18n.language)}
        level={currency === account?.currency ? level : undefined}
        below={below && { points: below, names: [t('navAccounts'), t('taxSecurities')] }}
        tick={moneyTick(i18n.language)}
      >
        {(from, to) => (
          <>
            {unpriced(points.find((p) => p.date === to)?.unpriced)}
            {filter && (
              <ThatDay
                level={account ? 'h4' : 'h3'}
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
      <Figures title={title} column={t('balance')} currency={currency} rows={points} day={day} />
    </Card>
  )
}
