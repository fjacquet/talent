// Ma bourse: the positions of every account together, per currency. A list to look at on a phone, a
// table to work with from 900 px.
import { useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUp } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { accountsQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import { D, written } from '../money/money'
import { Page } from '../shell/Page'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending, Stale } from '../ui/Pending'
import { useWide } from '../ui/useWide'
import { averageText, ownText, priceText } from './format'
import { MarketCurve } from './MarketCurve'
import { MarketValue } from './MarketValue'
import { Breakdown } from './Breakdown'
import { Row } from './Portfolio'
import { allPositionsQuery, type Position } from './queries'
import { ChooseListings, QuoteSource, SplitWarning } from './Quotes'
import { markets, share, type Market } from './sums'

function Share({ of }: { of: number }) {
  const { i18n } = useTranslation()
  return <>{written(new Intl.NumberFormat(i18n.language, { style: 'percent', maximumFractionDigits: 1, signDisplay: 'exceptZero' }).formatToParts(of))}</>
}

/** The value of a currency unless the curve says it, its gain and what either lacks. */
function MarketFigures({ market: m, drawn }: { market: Market; drawn: boolean }) {
  const { t } = useTranslation()
  // A missing price is said, curve or not.
  const said = drawn && m.positions.some((p) => p.value)
  if (said && m.gain === undefined && !m.unpriced && !m.withoutGain) return null
  return (
    <Card className="market">
      {!said && <MarketValue market={m} />}
      {m.gain !== undefined && (
        <p>
          {t('marketGain')} <Money value={m.gain} currency={m.currency} signed />
          {m.share !== undefined && (
            <>
              {' ('}
              <Share of={m.share} />
              {')'}
            </>
          )}
        </p>
      )}
      {m.unpriced > 0 && <p className="hint">{t('marketUnpriced', { count: m.unpriced })}</p>}
      {m.withoutGain > 0 && <p className="hint">{t('marketWithoutGain', { count: m.withoutGain })}</p>}
    </Card>
  )
}

type Context = { language: string; accounts: Map<string, string>; oldPrice: string; noPrice: string }

type Column = {
  key: string
  label: 'name' | 'account' | 'quantity' | 'averageCost' | 'lastPrice' | 'cost' | 'marketValue' | 'marketGain' | 'marketShare'
  numeric?: boolean
  /** Left to the line under the name on a small computer screen. */
  spare?: boolean
  /** What the column is sorted by; absent goes last. Money of another currency than the table's is not compared. */
  by: (p: Position, currency: string, context: Context) => string | number | undefined
  cell: (p: Position, context: Context) => React.ReactNode
}

const inCurrency = (m: { amount: string; currency: string } | undefined, currency: string) => (m?.currency === currency ? m.amount : undefined)
const money = (m: { amount: string; currency: string } | undefined, signed?: boolean) => m && <Money value={m.amount} currency={m.currency} signed={signed} />
const shareOf = (p: Position) => (p.unrealised && p.cost ? share(p.unrealised.amount, p.cost.amount) : undefined)

const columns: Column[] = [
  { key: 'name', label: 'name', by: (p) => p.name, cell: (p) => <Link to={`/holdings/${p.id}`}>{p.name}</Link> },
  { key: 'account', label: 'account', by: (p, _, c) => c.accounts.get(p.account_id), cell: (p, c) => c.accounts.get(p.account_id) },
  {
    key: 'quantity',
    label: 'quantity',
    numeric: true,
    by: (p) => p.quantity,
    cell: (p, c) => `${ownText(p.quantity, c.language)} ${p.symbol}`,
  },
  {
    key: 'average',
    label: 'averageCost',
    numeric: true,
    spare: true,
    by: (p, currency) => (p.currency === currency ? p.average_cost : undefined),
    cell: (p, c) => p.average_cost && `${averageText(p.average_cost, c.language)} ${p.currency}`,
  },
  {
    key: 'price',
    label: 'lastPrice',
    numeric: true,
    by: (p, currency) => ((p.price_currency ?? p.currency) === currency ? p.price : undefined),
    cell: (p, c) =>
      p.price && (
        <>
          {`${priceText(p.price, c.language)} ${p.price_currency ?? p.currency}`}
          <span className="hint">{[writtenDate(p.price_day!), p.old_price && c.oldPrice].filter(Boolean).join(' · ')}</span>
        </>
      ),
  },
  { key: 'cost', label: 'cost', numeric: true, spare: true, by: (p, currency) => inCurrency(p.cost, currency), cell: (p) => money(p.cost) },
  {
    key: 'value',
    label: 'marketValue',
    numeric: true,
    by: (p) => p.value?.amount,
    cell: (p, c) => money(p.value) ?? <span className="out-of-range">{c.noPrice}</span>,
  },
  { key: 'gain', label: 'marketGain', numeric: true, by: (p) => p.unrealised?.amount, cell: (p) => money(p.unrealised, true) },
  {
    key: 'share',
    label: 'marketShare',
    numeric: true,
    by: shareOf,
    cell: (p) => {
      const of = shareOf(p)
      return of !== undefined && <Share of={of} />
    },
  },
]

const classOf = (c: Column) => [c.numeric && 'number', c.spare && 'spare'].filter(Boolean).join(' ') || undefined

type Order = { column: Column; descending: boolean }

function sorted(list: Position[], { column, descending }: Order, currency: string, context: Context) {
  const keyed = list.map((p) => ({ p, key: column.by(p, currency, context) }))
  const compare = (a: string | number, b: string | number) => (column.numeric ? new D(a).cmp(b) : String(a).localeCompare(String(b)))
  // The sort keeps the order of the market for what is equal.
  return keyed
    .sort((a, b) =>
      a.key === undefined || b.key === undefined ? Number(a.key === undefined) - Number(b.key === undefined) : compare(a.key, b.key) * (descending ? -1 : 1),
    )
    .map((x) => x.p)
}

export function AllPositions() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const query = useQuery(allPositionsQuery(space.id))
  const accounts = useQuery(accountsQuery(space.id))
  const [params, setParams] = useSearchParams()
  const table = useWide()
  const value = columns.find((c) => c.key === 'value')!
  const column = columns.find((c) => c.key === params.get('sort')) ?? value
  // Figures start from the largest, words from the first letter.
  const order: Order = { column, descending: params.has('dir') ? params.get('dir') === 'desc' : !!column.numeric }
  const press = (next: Column) => {
    const descending = next === order.column ? !order.descending : !!next.numeric
    setParams({ sort: next.key, dir: descending ? 'desc' : 'asc' }, { replace: true })
  }
  const list = query.data?.positions
  const shown = markets(list ?? [])
  const context: Context = {
    language: i18n.language,
    accounts: new Map(accounts.data?.accounts.map((a) => [a.id, a.name])),
    oldPrice: t('oldPrice'),
    noPrice: t('noPrice'),
  }
  const editable = (p: Position) => {
    const account = accounts.data?.accounts.find((a) => a.id === p.account_id)
    return !!account && canEdit(account)
  }
  // The day of the latest quote that the page shows, when it shows one.
  const quoted = list?.flatMap((p) => (p.quoted ? [p.price_day!] : [])).sort().at(-1)
  return (
    <Page title={t('marketTitle')}>
      <Stale />
      {!list || !accounts.data ? (
        <Pending queries={[query, accounts]} />
      ) : (
        <>
          {!shown.length && <p className="card">{t('noMarket')}</p>}
          <ChooseListings positions={list.filter(editable)} said />
          {shown.map((m) => (
            <section key={m.currency} aria-labelledby={`market-${m.currency}`}>
              <h2 id={`market-${m.currency}`}>{m.currency}</h2>
              <MarketCurve currency={m.currency}>{(drawn) => <MarketFigures market={m} drawn={drawn} />}</MarketCurve>
              <Breakdown market={m} />
              {table ? (
                <div className="card positions-table">
                  <table aria-labelledby={`market-${m.currency}`}>
                    <thead>
                      <tr>
                        {columns.map((c) => (
                          <th key={c.key} scope="col" className={classOf(c)} aria-sort={c === column ? (order.descending ? 'descending' : 'ascending') : undefined}>
                            <button type="button" onClick={() => press(c)}>
                              {t(c.label)}
                              {c === column && (order.descending ? <ArrowDown aria-hidden="true" /> : <ArrowUp aria-hidden="true" />)}
                            </button>
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {sorted(m.positions, order, m.currency, context).map((p) => (
                        <tr key={p.id}>
                          {columns.map((c, i) =>
                            i === 0 ? (
                              <th key={c.key} scope="row">
                                {c.cell(p, context)}
                                {columns.map(
                                  (spare) =>
                                    spare.spare && (
                                      <span key={spare.key} className="hint under">
                                        {t(spare.label)} {spare.cell(p, context) || '—'}
                                      </span>
                                    ),
                                )}
                                {p.price_currency && p.cost && <p className="hint">{t('twoCurrencies', { cost: p.cost.currency, price: p.price_currency })}</p>}
                                <SplitWarning position={p} editable={editable(p)} />
                              </th>
                            ) : (
                              <td key={c.key} className={classOf(c)}>
                                {c.cell(p, context)}
                              </td>
                            ),
                          )}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : (
                <ul className="card list">
                  {m.positions.map((p) => (
                    <li key={p.id}>
                      <Row position={p} account={context.accounts.get(p.account_id)} />
                      <SplitWarning position={p} editable={editable(p)} />
                    </li>
                  ))}
                </ul>
              )}
            </section>
          ))}
          {query.data!.left_out > 0 && <p className="hint sentence">{t('withoutBalanceOnly', { count: query.data!.left_out })}</p>}
          {quoted && <QuoteSource day={quoted} />}
        </>
      )}
    </Page>
  )
}
