// One year on one page, to read or to print. Every figure is one of the reports.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Printer } from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api/client'
import { categoriesQuery } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { compare } from './compare'
import { Comparison } from './Comparison'
import { renamed } from './Reports'
import { SavingsRate } from './SavingsRate'

type Report = components['schemas']['YearReport']
type Worth = components['schemas']['NetWorthReport']
type Row = components['schemas']['ReportRow']

export function Year() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const [params, setParams] = useSearchParams()
  const year = Number(params.get('year')) || undefined
  const field = useId()
  const query = useQuery({
    queryKey: ['year', space.id, year],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/reports/year', { params: { path: { space: space.id }, query: { year } } })).data!,
  })
  const data = query.data
  const day = (d: string) => dateText(d, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })

  return (
    <Page title={t('yearSummary')}>
      <Link to="/reports" className="back no-print">
        <ChevronLeft aria-hidden="true" />
        {t('reports')}
      </Link>
      {!data ? (
        <Pending queries={[query]} />
      ) : (
        <>
          <header className="print-head">
            <h1>{`${t('yearSummary')} ${data.year}`}</h1>
          </header>
          <div className="field no-print">
            <label htmlFor={field}>{t('year')}</label>
            <select id={field} value={data.year} onChange={(event) => setParams({ year: event.target.value }, { replace: true })}>
              {data.years.map((y) => (
                <option key={y} value={y}>
                  {y}
                </option>
              ))}
            </select>
          </div>
          {data.provisional && <p>{t('taxProvisional', { date: day(data.day) })}</p>}
          <Blocks data={data} day={day} />
          <div className="actions no-print">
            <Button onPress={() => window.print()}>
              <Printer aria-hidden="true" />
              {t('print')}
            </Button>
          </div>
        </>
      )}
    </Page>
  )
}

/** The balance of one currency at the one day of a line, absent when nothing is known of it. */
const at = (worth: Worth, currency: string) => worth.currencies.find((l) => l.currency === currency)?.points[0]

/** The net worth at both ends of the year, per currency. */
function Ends({ start, end }: { start: Worth; end: Worth }) {
  const { t } = useTranslation()
  const currencies = [...new Set([...start.currencies, ...end.currencies].map((l) => l.currency))].sort()
  const figure = (worth: Worth, currency: string) => {
    const point = at(worth, currency)
    return (
      <dd>
        {point?.balance ? <Money value={point.balance.amount} currency={currency} /> : t('yearNothing')}
        {point?.unpriced && <span className="hint"> {t('unpriced', { what: point.unpriced.join(', ') })}</span>}
      </dd>
    )
  }
  return (
    <>
      {currencies.map((currency) => (
        <dl key={currency}>
          <div>
            <dt>{t('yearStart', { currency })}</dt>
            {figure(start, currency)}
          </div>
          <div>
            <dt>{t('yearEnd', { currency })}</dt>
            {figure(end, currency)}
          </div>
        </dl>
      ))}
      {[...new Set([...(start.out_of_range ?? []), ...(end.out_of_range ?? [])])].map((currency) => (
        <p key={currency} className="out-of-range">
          {t('outOfRange', { currency })}
        </p>
      ))}
    </>
  )
}

function Blocks({ data, day }: { data: Report; day: (d: string) => string }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const categories = useQuery(categoriesQuery(space.id))
  const names = new Map<string | null | undefined, string>(categories.data?.map((c) => [c.id, c.name]))
  const named = (report: Report['categories']) => ({
    ...report,
    currencies: report.currencies.map((c) => ({ ...c, spent: { ...c.spent, rows: renamed(c.spent.rows, names) } })),
  })
  const nameOf = (row: Row) => (row.direct ? t('directly') : row.id ? row.name : t('noCategory'))
  const operations = (row: Row, currency: string, year: number) => {
    const query = new URLSearchParams({ state: 'posted', side: 'spent', currency, from: `${year}-01-01`, to: `${year}-12-31` })
    query.set('category', row.id ?? 'none')
    if (row.children) query.set('subcategories', 'true')
    return `/operations?${query}`
  }

  return (
    <>
      {data.flows.currencies.map((f) => (
        <Card key={f.spent.currency} className="tax-block">
          <h2>{t('yearFlows', { currency: f.spent.currency })}</h2>
          <dl>
            <div>
              <dt>{t('receivedSide')}</dt>
              <dd>
                <Money value={f.received.amount} currency={f.received.currency} />
              </dd>
            </div>
            <div>
              <dt>{t('spent')}</dt>
              <dd>
                <Money value={f.spent.amount} currency={f.spent.currency} />
              </dd>
            </div>
          </dl>
          <SavingsRate received={f.received.amount} spent={f.spent.amount} currency={f.spent.currency} />
        </Card>
      ))}
      {data.flows.out_of_range?.map((currency) => (
        <p key={currency} className="out-of-range">
          {t('outOfRange', { currency })}
        </p>
      ))}

      <Card className="tax-block">
        <h2>{t('netWorth')}</h2>
        <Ends start={data.worth_start} end={data.worth_end} />
        {data.worth_end.left_out > 0 && <p className="hint">{t('leftOut', { count: data.worth_end.left_out })}</p>}
        {data.started.length > 0 && (
          <>
            <p className="hint">{t('yearStarted')}</p>
            <ul>
              {data.started.map((a) => (
                <li key={a.id}>
                  <Link to={`/accounts/${a.id}`}>{a.name}</Link> · {day(a.opened_on)}
                </li>
              ))}
            </ul>
          </>
        )}
      </Card>
      {data.pension.length > 0 && (
        <Card className="tax-block">
          <h2>{t('yearPension')}</h2>
          {data.pension.map((p) => (
            <div key={p.id}>
              <h3>{p.name}</h3>
              <Ends start={p.start} end={p.end} />
            </div>
          ))}
        </Card>
      )}

      {data.payees.currencies
        .filter((c) => c.spent.rows.length)
        .map((c) => (
          <Card key={c.currency} className="tax-block">
            <h2>{t('yearPayees', { currency: c.currency })}</h2>
            <dl>
              {c.spent.rows.map((r) => (
                <div key={r.id}>
                  <dt>{r.name}</dt>
                  <dd>
                    <Money value={r.total.amount} currency={c.currency} />
                  </dd>
                </div>
              ))}
            </dl>
          </Card>
        ))}

      <h2>{t('yearCategories')}</h2>
      {data.before_started.length > 0 && (
        <p className="hint">{t('yearBeforeStarted', { year: data.year - 1, names: data.before_started.map((a) => a.name).join(', ') })}</p>
      )}
      {data.before ? (
        <Comparison
          report={compare(named(data.categories), named(data.before), 'spent')}
          total={t('totalSpent')}
          heads={[String(data.year), String(data.year - 1)]}
          nameOf={nameOf}
          operations={(row, currency, which) => operations(row, currency, which === 'current' ? data.year : data.year - 1)}
        />
      ) : (
        <>
          <p>{t('yearNoBefore', { year: data.year - 1 })}</p>
          {named(data.categories).currencies.map((c) => (
            <Card key={c.currency} className="tax-block">
              <h3>{c.currency}</h3>
              <dl>
                {c.spent.rows.map((r) => (
                  <div key={String(r.id)}>
                    <dt>
                      <Link to={operations(r, c.currency, data.year)}>{nameOf(r)}</Link>
                    </dt>
                    <dd>
                      <Money value={r.total.amount} currency={c.currency} />
                    </dd>
                  </div>
                ))}
              </dl>
            </Card>
          ))}
        </>
      )}
    </>
  )
}
