// The tax file of one year: the figures to copy into the return, under the codes of the canton of
// Vaud. What is missing comes first, so that no figure looks complete when it is not.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Download, Printer } from 'lucide-react'
import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import type { Language } from '../i18n'
import { decimalText } from '../invest/format'
import { dateText } from '../lib/dateInput'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'

type Report = components['schemas']['TaxReport']
type Named = components['schemas']['TaxNamed']
type Amount = components['schemas']['Money']

const money = (m: Amount) => <Money value={m.amount} currency={m.currency} />

export function Tax() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const [params, setParams] = useSearchParams()
  const year = Number(params.get('year')) || undefined
  const field = useId()
  const query = useQuery({
    queryKey: ['tax', space.id, year],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/reports/tax', { params: { path: { space: space.id }, query: { year } } })).data!,
  })
  const data = query.data
  const day = (d: string) => dateText(d, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })
  const file = data && `/api/v1/spaces/${space.id}/reports/tax/csv?year=${data.year}&language=${i18n.language}`

  return (
    <Page title={t('taxFile')}>
      <Link to="/reports" className="back no-print">
        <ChevronLeft aria-hidden="true" />
        {t('reports')}
      </Link>
      {!data ? (
        <Pending queries={[query]} />
      ) : (
        <>
          <header className="print-head">
            <h1>{`${t('taxFile')} ${data.year}`}</h1>
          </header>
          <p>{t('taxSubtitle')}</p>
          <p className="hint">{[t('taxNotAReturn'), t('taxNoLimit'), t('taxRefundYear'), t('taxOnlyYours')].join(' ')}</p>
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
          <Missing data={data} day={day} />
          <Blocks data={data} day={day} language={i18n.language as Language} />
          <div className="actions no-print">
            <a className="button plain" href={file} download>
              <Download aria-hidden="true" />
              {t('taxCSV')}
            </a>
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

function Missing({ data, day }: { data: Report; day: (d: string) => string }) {
  const { t } = useTranslation()
  const m = data.missing
  const lines: ReactNode[] = []
  const named = (list: Named[], to: (n: Named) => string, text: (n: Named) => string) => {
    for (const n of list)
      lines.push(
        <li key={`${lines.length}`}>
          <Link to={to(n)}>{text(n)}</Link>
        </li>,
      )
  }
  const account = (n: Named) => `/accounts/${n.id}`
  const holding = (n: Named) => `/holdings/${n.id}`
  named(m.late, account, (n) => t('taxLate', { name: n.name, date: day(n.day!) }))
  if (m.uncategorized)
    lines.push(
      <li key="uncategorized">
        <Link to={`/operations?state=posted&category=none&from=${data.year}-01-01&to=${data.day}`}>
          {t('taxUncategorized', { count: m.uncategorized })}
        </Link>
      </li>,
    )
  named(m.unpriced, holding, (n) => t('taxUnpriced', { name: n.name }))
  named(m.old_prices, holding, (n) => t('taxOldPrice', { name: n.name, date: day(n.day!) }))
  named(m.splits, holding, (n) => t('taxSplit', { name: n.name }))
  named(m.balance_only, account, (n) => t('taxBalanceOnly', { name: n.name }))
  named(m.interest_unknown, account, (n) => t('taxInterestUnknown', { name: n.name }))
  for (const currency of m.out_of_range) lines.push(<li key={currency}>{t('outOfRange', { currency })}</li>)
  if (!lines.length) return null
  return (
    <Card>
      <h2>{t('taxMissing')}</h2>
      <ul>{lines}</ul>
    </Card>
  )
}

/** A figure and what it is. */
const Figure = ({ label, children }: { label: string; children: ReactNode }) => (
  <div>
    <dt>{label}</dt>
    <dd>{children}</dd>
  </div>
)

function Blocks({ data, day, language }: { data: Report; day: (d: string) => string; language: Language }) {
  const { t } = useTranslation()

  const account = (a: Report['accounts'][number]) => (
    <li key={a.id}>
      <h3>{a.name}</h3>
      {a.number && <p className="hint">{t('taxNumber', { number: a.number })}</p>}
      <dl>
        {a.balance && <Figure label={t(a.closed ? 'taxClosedBalance' : 'taxBalance')}>{money(a.balance)}</Figure>}
        {a.interest && <Figure label={t('taxInterest')}>{money(a.interest)}</Figure>}
        {a.values?.map((v) => (
          <Figure key={v.currency} label={t('taxSecurities')}>
            {money(v)}
          </Figure>
        ))}
      </dl>
    </li>
  )
  const holding = (h: Report['holdings'][number]) => (
    <li key={h.id}>
      <h3>{h.name}</h3>
      <p className="hint">{[h.isin, h.account_name].filter(Boolean).join(' · ')}</p>
      <dl>
        <Figure label={t('taxQuantity')}>{h.quantity}</Figure>
        {h.value && h.price && h.price_day && (
          <Figure label={t('taxPrice', { date: day(h.price_day) })}>
            {`${decimalText(h.price, language, 2)} ${h.value.currency}`}
          </Figure>
        )}
        <Figure label={t('taxValue')}>{h.value ? money(h.value) : t('taxUnknown')}</Figure>
        <Figure label={t('taxDividends')}>{money(h.dividends)}</Figure>
        <Figure label={t('taxHeldBack')}>{money(h.withheld_tax)}</Figure>
        {h.rewards && <Figure label={t('taxRewards')}>{money(h.rewards)}</Figure>}
        {h.moves.map((m, i) => (
          <Figure key={i} label={t(`taxMove_${m.kind}`, { date: day(m.day) })}>
            {m.quantity}
          </Figure>
        ))}
      </dl>
    </li>
  )

  return (
    <>
      {data.codes.map((c) => {
        const lines: ReactNode[] = [
          ...data.deductions
            .filter((d) => d.code === c.code)
            .map((d) => (
              <li key={d.total.currency}>
                <dl>
                  <Figure label={t('taxPaid')}>{money(d.total)}</Figure>
                  {d.expected && <Figure label={t('taxExpected')}>{money(d.expected)}</Figure>}
                </dl>
              </li>
            )),
          ...(c.key === 'pillar3a' ? data.contributions : []).map((x, i) => (
            <li key={i}>
              <dl>
                <Figure label={x.name}>{money(x.paid)}</Figure>
              </dl>
            </li>
          )),
          ...(c.key === 'debts' ? data.debts : []).map((d) => (
            <li key={d.id}>
              <h3>{d.name}</h3>
              <dl>
                <Figure label={t('taxDue')}>{money(d.due)}</Figure>
                {d.loan && <Figure label={t('taxPaidInterest')}>{d.interest ? money(d.interest) : t('taxUnknown')}</Figure>}
              </dl>
            </li>
          )),
          ...data.accounts.filter((a) => a.code === c.code).map(account),
          ...data.holdings.filter((h) => h.code === c.code).map(holding),
        ]
        if (!lines.length) return null
        return (
          <Card key={c.code} className="tax-block">
            <h2>{`${c.code} · ${c[language]}`}</h2>
            {c.key === 'donation' && <p className="hint">{t('taxGiftsNote')}</p>}
            {c.key === 'other' && <p className="hint">{t('taxOtherNote')}</p>}
            {c.key === 'securities' && <p className="hint">{t('taxPricesNote')}</p>}
            <ul className="tax-lines">{lines}</ul>
            {data.totals
              .filter((x) => x.code === c.code)
              .map((x) => (
                <p key={x.total.currency} className="total">
                  <span>{t('taxTotal')}</span>
                  {money(x.total)}
                </p>
              ))}
          </Card>
        )
      })}
      {data.pension.length > 0 && (
        <Card className="tax-block">
          <h2>{t('taxPension')}</h2>
          <ul className="tax-lines">{data.pension.map(account)}</ul>
        </Card>
      )}
    </>
  )
}
