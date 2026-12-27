// Spent and received by category, payee or account, and net worth. Every row opens its operations.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText, shiftMonth, today } from '../lib/dateInput'
import { D } from '../money/money'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { NetWorth } from './NetWorth'
import { periodMonths, periodOf, type Period } from './period'
import { Segments } from './Segments'

type Row = components['schemas']['ReportRow']
type Side = 'spent' | 'received'
type By = 'category' | 'payee' | 'account'

export function Reports() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  // In the address, so that coming back from the operations finds the same report.
  const [params, setParams] = useSearchParams()
  const set = (values: Record<string, string>) => {
    const next = new URLSearchParams(window.location.search)
    for (const [name, value] of Object.entries(values)) next.set(name, value)
    setParams(next, { replace: true })
  }
  const period = (params.get('period') ?? 'month') as Period
  const side = (params.get('side') ?? 'spent') as Side
  const by = (params.get('by') ?? 'category') as By
  const date = params.get('date') ?? today()
  const range =
    period === 'free'
      ? { from: params.get('from') ?? periodOf('month', date).from, to: params.get('to') ?? periodOf('month', date).to }
      : periodOf(period, date)

  const report = useQuery({
    queryKey: ['spending', space.id, range, by],
    placeholderData: keepPreviousData,
    queryFn: async () =>
      (
        await api.GET('/spaces/{space}/reports/spending', {
          params: { path: { space: space.id }, query: { by, ...(range.from && { from: range.from }), ...(range.to && { to: range.to }) } },
        })
      ).data!,
  })

  const name =
    period === 'month'
      ? dateText(range.from, i18n.language, { month: 'long', year: 'numeric' })
      : period === 'quarter'
        ? t('quarterOf', { n: (Number(range.from.slice(5, 7)) + 2) / 3, year: range.from.slice(0, 4) })
        : range.from.slice(0, 4)
  const step = (by: number) => period !== 'free' && set({ date: shiftMonth(range.from, by * periodMonths[period]) })

  /** The list of the operations behind a row, with the same filters. */
  const operations = (row: Row, currency: string) => {
    const query = new URLSearchParams({ state: 'posted', side, currency })
    if (range.from) query.set('from', range.from)
    if (range.to) query.set('to', range.to)
    if (by === 'account') query.set('account', row.id!)
    else if (by === 'payee') query.set('payee', row.id ?? 'none')
    else {
      query.set('category', row.id ?? 'none')
      if (row.children) query.set('subcategories', 'true')
    }
    return `/operations?${query}`
  }
  // What is there, however little, is not "0 %".
  const percent = (share: number) => {
    const format = new Intl.NumberFormat(i18n.language, { style: 'percent', maximumFractionDigits: 0 })
    return share < 0.005 ? `< ${format.format(0.01)}` : format.format(share)
  }
  const nameOf = (row: Row) => (row.direct ? t('directly') : row.id ? row.name : t(by === 'payee' ? 'noPayee' : 'noCategory'))

  return (
    <Page title={t('reports')}>
      <Segments
        label={t('period')}
        value={period}
        options={[
          ['month', t('month')],
          ['quarter', t('quarter')],
          ['year', t('year')],
          ['free', t('freePeriod')],
        ]}
        onChange={(chosen) => set(chosen === 'free' ? { period: chosen, from: range.from, to: range.to } : { period: chosen })}
      />
      {period === 'free' ? (
        <div className="period-free">
          <label className="field">
            <span>{t('dateFrom')}</span>
            <input type="date" value={range.from} onChange={(event) => set({ from: event.target.value })} />
          </label>
          <label className="field">
            <span>{t('dateTo')}</span>
            <input type="date" value={range.to} onChange={(event) => set({ to: event.target.value })} />
          </label>
        </div>
      ) : (
        <div className="period-nav">
          <Button aria-label={t('previousPeriod')} onPress={() => step(-1)}>
            <ChevronLeft aria-hidden="true" />
          </Button>
          <p aria-live="polite">{name}</p>
          <Button aria-label={t('nextPeriod')} onPress={() => step(1)}>
            <ChevronRight aria-hidden="true" />
          </Button>
        </div>
      )}
      <Segments
        label={t('side')}
        value={side}
        options={[
          ['spent', t('spent')],
          ['received', t('receivedSide')],
        ]}
        onChange={(chosen) => set({ side: chosen })}
      />
      <Segments
        label={t('groupBy')}
        value={by}
        options={[
          ['category', t('byCategory')],
          ['payee', t('byPayee')],
          ['account', t('byAccount')],
        ]}
        onChange={(chosen) => set({ by: chosen })}
      />

      {!report.data ? (
        <Pending queries={[report]} />
      ) : (
        <div className={report.isPlaceholderData ? 'reports old' : 'reports'} aria-busy={report.isPlaceholderData}>
          {report.data.currencies.map(({ currency, ...sections }) => {
            const section = sections[side]
            const row = (r: Row) => {
              // A share of the total; a row or a total that refunds turned around has none.
              const total = new D(section.total.amount)
              const share = total.gt(0) && new D(r.total.amount).gt(0) ? new D(r.total.amount).div(total).toNumber() : undefined
              return (
                <li key={`${r.id} ${r.direct}`}>
                  <Link to={operations(r, currency)}>
                    <span className="name">{nameOf(r)}</span>
                    <Money value={r.total.amount} currency={currency} />
                    <span className="share">
                      {share !== undefined && percent(share)}
                    </span>
                    <svg className="bar" aria-hidden="true">
                      <rect width={`${(share ?? 0) * 100}%`} height="100%" />
                    </svg>
                  </Link>
                  {r.children && <ul>{r.children.map(row)}</ul>}
                </li>
              )
            }
            return (
              <Card key={currency} className="report">
                <h2>{currency}</h2>
                <p className="total">
                  <span>{t(side === 'spent' ? 'totalSpent' : 'totalReceived')}</span>
                  <Money value={section.total.amount} currency={currency} emphasis />
                </p>
                {section.rows.length ? <ul className="report-rows">{section.rows.map(row)}</ul> : <p className="hint">{t('nothingInPeriod')}</p>}
              </Card>
            )
          })}
          {report.data.out_of_range?.map((currency) => (
            <p key={currency} className="out-of-range">
              {t('outOfRange', { currency })}
            </p>
          ))}
          {!report.data.currencies.length && !report.data.out_of_range && (
            <Card className="empty">
              <p>{t('nothingInPeriod')}</p>
            </Card>
          )}
        </div>
      )}
      <NetWorth />
    </Page>
  )
}
