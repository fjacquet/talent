// Spent and received by category, payee or account. Every row opens its operations.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Printer, Save } from 'lucide-react'
import { Fragment, useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useLocation, useSearchParams } from 'react-router'
import { api } from '../api/client'
import { accountsQuery, categoriesQuery } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { inSentence } from '../i18n'
import { dateText, shiftMonth, today } from '../lib/dateInput'
import { D } from '../money/money'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useChart } from '../ui/useChart'
import { compare, ungrouped } from './compare'
import { useAliases } from '../theme'
import { refinements } from './refine'
import { Comparison } from './Comparison'
import { Rising } from './Rising'
import { SavingsRate } from './SavingsRate'
import { backDate, compared, periodMonths, periodOf, relativeBack, type Compare, type Period, type Range } from './period'
import { Sankey } from './Sankey'
import { NameDialog, SavedReports, useSavedReports, type ReportSettings, type SavedReport } from './Saved'
import { Segments } from './Segments'
import { shareText } from '../lib/share'
import { DateRange } from '../ui/DateRange'

type Row = components['schemas']['ReportRow']
type Side = 'spent' | 'received'
type By = 'category' | 'payee' | 'account'

/** The server answers the names as they are kept: a starting category has one per language. */
export const renamed = (rows: Row[], names: Map<string | null | undefined, string>): Row[] =>
  rows.map((r) => ({ ...r, name: names.get(r.id) ?? r.name, ...(r.children && { children: renamed(r.children, names) }) }))

// No account has it: a saved report of which none is read any longer shows nothing, and says no more.
const noAccount = '00000000-0000-0000-0000-000000000000'

export function Reports() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  // In the address, so that coming back from the operations finds the same report.
  const [params, setParams] = useSearchParams()
  const { hash } = useLocation()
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

  // Unticking the last account leaves the parameter empty, which is all of them again.
  const among = params.get('accounts') ? params.get('accounts')!.split(',') : undefined
  const comparison = (params.get('compare') ?? '') as Compare | ''
  // A free period still being typed compares with nothing.
  const sides = comparison && range.from && range.from <= range.to ? compared(period, range, comparison, today()) : undefined

  const grouped = useAliases()
  const categories = useQuery(categoriesQuery(space.id))
  const names = new Map<string | null | undefined, string>(categories.data?.map((c) => [c.id, c.name]))

  const spending = ({ from, to }: Range) => ({
    queryKey: ['spending', space.id, { from, to }, by, among],
    placeholderData: keepPreviousData,
    // With the grouping it answers: while another loads, the data shown is still that of the last one.
    queryFn: async () => ({
      ...(
        await api.GET('/spaces/{space}/reports/spending', {
          params: { path: { space: space.id }, query: { by, among, ...(from && { from }), ...(to && { to }) } },
        })
      ).data!,
      by,
    }),
    select: (data: components['schemas']['SpendingReport'] & { by: By }) =>
      data.by === 'account' || (data.by === 'payee' && grouped) ? data : {
        ...data,
        currencies: data.currencies.map((c) => {
          const shown = (rows: Row[]) => (data.by === 'payee' ? ungrouped(rows) : renamed(rows, names))
          return { ...c, spent: { ...c.spent, rows: shown(c.spent.rows) }, received: { ...c.received, rows: shown(c.received.rows) } }
        }),
      },
  })
  const report = useQuery(spending(sides?.current ?? range))
  const other = useQuery({ ...spending(sides?.other ?? range), enabled: !!sides })

  const accounts = useQuery(accountsQuery(space.id))
  const readable = accounts.data?.accounts.filter((a) => a.level !== 'balance') ?? []
  const chosen = readable.filter((a) => among?.includes(a.id))
  const choose = (id: string, on: boolean) =>
    set({ accounts: readable.filter((a) => (a.id === id ? on : among?.includes(a.id))).map((a) => a.id).join(',') })

  const [chart, setChart] = useChart('report', ['sankey', 'bars'])
  const saved = useSavedReports()
  const [naming, setNaming] = useState(false)
  const compareField = useId()

  const name =
    period === 'month'
      ? dateText(range.from, i18n.language, { month: 'long', year: 'numeric' })
      : period === 'quarter'
        ? t('quarterOf', { n: (Number(range.from.slice(5, 7)) + 2) / 3, year: range.from.slice(0, 4) })
        : range.from.slice(0, 4)
  const step = (by: number) => period !== 'free' && set({ date: shiftMonth(range.from, by * periodMonths[period]) })

  const rangeText = ({ from, to }: Range) =>
    new Intl.DateTimeFormat(i18n.language, { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' }).formatRange(
      new Date(`${from}T00:00:00Z`),
      new Date(`${to}T00:00:00Z`),
    )
  const back = period === 'free' ? undefined : relativeBack(period, range.from, today())
  const settings = (title: string): ReportSettings => ({
    name: title,
    period,
    side,
    by,
    ...(comparison && { compare: comparison }),
    ...(among && { account_ids: chosen.map((a) => a.id) }),
    ...(back !== undefined ? { back } : { from: range.from, ...(period === 'free' && { to: range.to }) }),
  })
  const open = (r: SavedReport) => {
    const next = new URLSearchParams({ period: r.period, side: r.side, by: r.by })
    if (r.period !== 'free') next.set('date', r.back === undefined ? r.from! : backDate(r.period, r.back, today()))
    else {
      next.set('from', r.from!)
      next.set('to', r.to!)
    }
    if (r.compare) next.set('compare', r.compare)
    if (r.account_ids) next.set('accounts', r.account_ids.join(',') || noAccount)
    setParams(next, { replace: true })
  }

  /** The list of the operations behind a row, with the same filters. */
  const operations = (row: Row, currency: string, of = sides?.current ?? range, on = side) => {
    const query = new URLSearchParams({ state: 'posted', side: on, currency })
    if (of.from) query.set('from', of.from)
    if (of.to) query.set('to', of.to)
    if (among) query.set('among', among.join(','))
    if (by === 'account') query.set('account', row.id!)
    else if (by === 'payee') query.set(row.alias ? 'alias' : 'payee', row.id ?? 'none')
    else {
      query.set('category', row.id ?? 'none')
      if (row.children) query.set('subcategories', 'true')
    }
    return `/operations?${query}`
  }
  const percent = (share: number) => shareText(share, i18n.language)
  const nameOf = (row: Row) => (row.direct ? t('directly') : row.id ? row.name : t(by === 'payee' ? 'noPayee' : 'noCategory'))

  const periodText = period === 'free' ? (range.from && range.to ? rangeText(range) : '') : name
  const comparedText =
    sides &&
    [t('comparedRanges', { current: rangeText(sides.current), other: rangeText(sides.other) }), sides.underWay && sides.sameDays && t('underWay')]
      .filter(Boolean)
      .join(' ')
  const grouping = t(by === 'payee' ? 'byPayee' : by === 'account' ? 'byAccount' : 'byCategory')

  // Where the net worth was, until it had a page of its own.
  if (hash === '#net-worth') return <Navigate to="/reports/net-worth" replace />
  return (
    <Page
      title={t('spendingReport')}
      actions={[
        // A choice of which nothing is read any longer cannot be kept.
        { label: t('saveReport'), icon: Save, disabled: !!among && !chosen.length, onPress: () => setNaming(true) },
        { label: t('print'), icon: Printer, onPress: () => window.print() },
      ]}
    >
      <header className="print-head">
        <h1>{t('printTitle', { side: t(side === 'spent' ? 'spent' : 'receivedSide'), grouping: inSentence(grouping, i18n.language) })}</h1>
        <p>{sides ? comparedText : periodText}</p>
        {chosen.length > 0 && <p>{t('printAccounts', { names: chosen.map((a) => a.name).join(', ') })}</p>}
        <p>{t('printedOn', { date: dateText(today(), i18n.language, { day: 'numeric', month: 'long', year: 'numeric' }) })}</p>
      </header>
      <div className="report-controls no-print">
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
          <DateRange from={range.from} to={range.to} set={set} />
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
      <details className="report-refine">
        <summary className="button plain">{[t('refine'), ...refinements(by, comparison, among && chosen.length).map(([key, values]) => t(key, values ?? {}))].join(' · ')}</summary>
        <div>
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
          <div className="field">
            <label htmlFor={compareField}>{t('compareWith')}</label>
            <select id={compareField} value={comparison} onChange={(event) => set({ compare: event.target.value })}>
              <option value="">{t('compareNothing')}</option>
              <option value="previous">{t('comparePrevious')}</option>
              <option value="year">{t('compareYear')}</option>
            </select>
          </div>
          {readable.length > 1 && (
            <fieldset className="report-accounts">
              <legend>{t('chooseAccounts')}</legend>
              {readable.map((a) => (
                <label key={a.id} className="check">
                  <input type="checkbox" checked={!!among?.includes(a.id)} onChange={(event) => choose(a.id, event.target.checked)} />
                  <span>{a.name}</span>
                </label>
              ))}
              <p className="hint">{t('noneMeansAll')}</p>
            </fieldset>
          )}
          {!sides && by === 'category' && (
            <Segments
              label={t('chartKind')}
              value={chart}
              options={[
                ['sankey', 'Sankey'],
                ['bars', t('chartBars')],
              ]}
              onChange={setChart}
            />
          )}
        </div>
      </details>
      <SavedReports saved={saved} onOpen={open} />
      </div>

      {sides && <p className="hint compared">{comparedText}</p>}
      {sides ? (
        // Figures of another period or grouping must not stand under these dates.
        !report.data || !other.data || report.isPlaceholderData || other.isPlaceholderData ? (
          <Pending queries={[report, other]} />
        ) : (
          <Comparison
            report={compare(report.data, other.data, side)}
            total={t(side === 'spent' ? 'totalSpent' : 'totalReceived')}
            heads={[t('thisPeriod'), t(comparison === 'year' ? 'yearBefore' : 'periodBefore')]}
            nameOf={nameOf}
            operations={(row, currency, which) => operations(row, currency, sides[which])}
          />
        )
      ) : !report.data ? (
        <Pending queries={[report]} />
      ) : (
        <div className={report.isPlaceholderData ? 'reports old' : 'reports'} aria-busy={report.isPlaceholderData}>
          {report.data.currencies.map((figures) => {
            const { currency } = figures
            const section = figures[side]
            const row = (r: Row): ReactNode => {
              // The payee says more than an alias that took it alone.
              if (r.alias && r.children?.length === 1) return row(r.children[0])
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
                  {r.children &&
                    (r.alias ? (
                      <details>
                        <summary>{t('aliasPayees', { count: r.children.length })}</summary>
                        <ul>{r.children.map(row)}</ul>
                      </details>
                    ) : (
                      <ul>{r.children.map(row)}</ul>
                    ))}
                </li>
              )
            }
            return (
              <Fragment key={currency}>
                <Card className="report">
                  <h2>{currency}</h2>
                  <p className="total">
                    <span>{t(side === 'spent' ? 'totalSpent' : 'totalReceived')}</span>
                    <Money value={section.total.amount} currency={currency} emphasis />
                  </p>
                  <SavingsRate received={figures.received.total.amount} spent={figures.spent.total.amount} currency={currency} />
                  {section.rows.length ? <ul className="report-rows">{section.rows.map(row)}</ul> : <p className="hint">{t('nothingInPeriod')}</p>}
                </Card>
                {/* The rows of another grouping, still shown while this one loads, are not drawn as categories. */}
                {chart === 'sankey' && by === 'category' && report.data.by === 'category' && (
                  <Sankey key={`${range.from} ${range.to} ${among}`} report={figures} link={(r, on) => operations(r, currency, range, on)} />
                )}
              </Fragment>
            )
          })}
          {side === 'spent' && by === 'category' && !comparison && <Rising names={names} />}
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
      {naming && (
        <NameDialog
          title={t('saveReport')}
          name=""
          hint={back === undefined ? t('keptFixed', { period: periodText }) : t(back === 0 ? 'keptCurrent' : 'keptPrevious')}
          onClose={() => setNaming(false)}
          onSave={async (title) => {
            await api.POST('/spaces/{space}/reports/saved', { params: { path: { space: space.id } }, body: settings(title) })
            await saved.refetch()
            setNaming(false)
          }}
        />
      )}
    </Page>
  )
}
