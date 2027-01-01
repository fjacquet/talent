// The tax file of one year: the figures to copy into the return, under the codes of the canton of
// Vaud. What is missing comes first, so that no figure looks complete when it is not.
import { useQuery } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { short, type ShortLanguage } from '../i18n'
import { ownText, priceText } from '../invest/format'
import { writtenDate } from '../operations/fields'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { useWide } from '../ui/useWide'
import { useYear, YearPage } from './YearPage'

type Report = components['schemas']['TaxReport']
type Named = components['schemas']['TaxNamed']
type Amount = components['schemas']['Money']

const money = (m: Amount) => <Money value={m.amount} currency={m.currency} />

/** As a link with `download` does: the file is saved, the screen stays. */
const download = (href: string) => Object.assign(document.createElement('a'), { href, download: '' }).click()

export function Tax() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const year = useYear()
  const query = useQuery({
    queryKey: ['tax', space.id, year],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/reports/tax', { params: { path: { space: space.id }, query: { year } } })).data!,
  })

  return (
    <YearPage
      title={t('taxFile')}
      query={query}
      intro={
        <>
          <p>{t('taxSubtitle')}</p>
          <p className="hint">{[t('taxNotAReturn'), t('taxNoLimit'), t('taxRefundYear'), t('taxOnlyYours')].join(' ')}</p>
        </>
      }
      actions={(data) => [
        {
          label: t('taxCSV'),
          icon: Download,
          onPress: () => download(`/api/v1/spaces/${space.id}/reports/tax/csv?year=${data.year}&language=${short(i18n.language)}`),
        },
      ]}
    >
      {(data, day) => (
        <>
          <Missing data={data} day={day} />
          <Blocks data={data} day={day} language={short(i18n.language)} />
        </>
      )}
    </YearPage>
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
  if (m.untied)
    lines.push(
      <li key="untied">
        <Link to="/bank/transfers">{t('taxUntied', { count: m.untied })}</Link>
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

/** What a table says of one line: its name, what stands under it, and its figures. */
type Line = { id: string; name: string; under?: string[]; figures: ReactNode[] }

/** The lines of one kind, one a row, on a computer. A column that no line fills is left out.
    The keyboard reaches it, to scroll what a narrow window cuts. */
function Lines({ title, label, heads, lines }: { title: string; label: string; heads: string[]; lines: Line[] }) {
  if (!lines.length) return null
  const filled = heads.map((_, i) => lines.some((l) => l.figures[i]))
  return (
    <div className="positions-table tax-table" role="region" aria-label={`${title} · ${label}`} tabIndex={0}>
      <table>
        <thead>
          <tr>
            <th scope="col">{label}</th>
            {heads.map((head, i) => filled[i] && <th key={head} scope="col" className="number">{head}</th>)}
          </tr>
        </thead>
        <tbody>
          {lines.map((l) => (
            <tr key={l.id}>
              <th scope="row">
                {l.name}
                {l.under?.filter(Boolean).map((text) => <span key={text} className="hint">{text}</span>)}
              </th>
              {heads.map((head, i) => filled[i] && <td key={head} className="number">{l.figures[i]}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function Blocks({ data, day, language }: { data: Report; day: (d: string) => string; language: ShortLanguage }) {
  const { t } = useTranslation()
  const wide = useWide()
  const numbered = (a: Report['accounts'][number]) => (a.number ? t('taxNumber', { number: a.number }) : '')
  const price = (h: Report['holdings'][number]) => h.value && h.price && h.price_day && `${priceText(h.price, language)} ${h.value.currency}`

  const accountTable = (title: string, list: Report['accounts']) => (
    <Lines
      title={title}
      label={t('account')}
      heads={[t('taxBalance'), t('taxInterest'), t('taxSecurities')]}
      lines={list.map((a) => ({
        id: a.id,
        name: a.name,
        under: [numbered(a), a.closed ? t('taxClosedBalance') : ''],
        figures: [a.balance && money(a.balance), a.interest && money(a.interest), a.values?.map((v) => <div key={v.currency}>{money(v)}</div>)],
      }))}
    />
  )
  const holdingTable = (title: string, list: Report['holdings']) => (
    <Lines
      title={title}
      label={t('taxSecurities')}
      heads={[t('taxQuantity'), t('lastPrice'), t('taxValue'), t('taxDividends'), t('taxHeldBack'), t('taxRewards')]}
      lines={list.map((h) => ({
        id: h.id,
        name: h.name,
        under: [
          [h.isin, h.account_name].filter(Boolean).join(' · '),
          h.moves.map((m) => `${t(`taxMove_${m.kind}`, { date: writtenDate(m.day) })} : ${ownText(m.quantity, language)}`).join(' · '),
        ],
        figures: [
          ownText(h.quantity, language),
          price(h) && (
            <>
              {price(h)}
              <span className="hint">{writtenDate(h.price_day!)}</span>
            </>
          ),
          h.value ? money(h.value) : t('taxUnknown'),
          money(h.dividends),
          money(h.withheld_tax),
          h.rewards && money(h.rewards),
        ],
      }))}
    />
  )
  const debtTable = (title: string, list: Report['debts']) => (
    <Lines
      title={title}
      label={t('account')}
      heads={[t('taxDue'), t('taxPaidInterest')]}
      lines={list.map((d) => ({
        id: d.id,
        name: d.name,
        figures: [money(d.due), d.loan && (d.interest ? money(d.interest) : t('taxUnknown'))],
      }))}
    />
  )

  const account = (a: Report['accounts'][number]) => (
    <li key={a.id}>
      <h3>{a.name}</h3>
      {a.number && <p className="hint">{numbered(a)}</p>}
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
        <Figure label={t('taxQuantity')}>{ownText(h.quantity, language)}</Figure>
        {price(h) && <Figure label={t('taxPrice', { date: day(h.price_day!) })}>{price(h)}</Figure>}
        <Figure label={t('taxValue')}>{h.value ? money(h.value) : t('taxUnknown')}</Figure>
        <Figure label={t('taxDividends')}>{money(h.dividends)}</Figure>
        <Figure label={t('taxHeldBack')}>{money(h.withheld_tax)}</Figure>
        {h.rewards && <Figure label={t('taxRewards')}>{money(h.rewards)}</Figure>}
        {h.moves.map((m, i) => (
          <Figure key={i} label={t(`taxMove_${m.kind}`, { date: day(m.day) })}>
            {ownText(m.quantity, language)}
          </Figure>
        ))}
      </dl>
    </li>
  )

  return (
    <>
      {data.codes.map((c) => {
        const debts = c.key === 'debts' ? data.debts : []
        const accounts = data.accounts.filter((a) => a.code === c.code)
        const holdings = data.holdings.filter((h) => h.code === c.code)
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
          ...(wide ? [] : debts).map((d) => (
            <li key={d.id}>
              <h3>{d.name}</h3>
              <dl>
                <Figure label={t('taxDue')}>{money(d.due)}</Figure>
                {d.loan && <Figure label={t('taxPaidInterest')}>{d.interest ? money(d.interest) : t('taxUnknown')}</Figure>}
              </dl>
            </li>
          )),
          ...(wide ? [] : accounts).map(account),
          ...(wide ? [] : holdings).map(holding),
        ]
        if (!lines.length && !debts.length && !accounts.length && !holdings.length) return null
        return (
          <Card key={c.code} className="tax-block tax-figures">
            <h2>{`${c.code} · ${c[language]}`}</h2>
            {/* The form of the canton only exists in French. */}
            {language !== 'fr' && (
              <p className="hint" lang="fr">
                {c.fr}
              </p>
            )}
            {c.key === 'donation' && <p className="hint">{t('taxGiftsNote')}</p>}
            {c.key === 'other' && <p className="hint">{t('taxOtherNote')}</p>}
            {c.key === 'securities' && <p className="hint">{t('taxPricesNote')}</p>}
            {lines.length > 0 && <ul className="tax-lines">{lines}</ul>}
            {wide && debtTable(c.code, debts)}
            {wide && accountTable(c.code, accounts)}
            {wide && holdingTable(c.code, holdings)}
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
          {wide ? accountTable(t('taxPension'), data.pension) : <ul className="tax-lines">{data.pension.map(account)}</ul>}
        </Card>
      )}
    </>
  )
}
