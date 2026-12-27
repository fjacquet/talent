// The chosen period beside another, per currency. Each of the two figures opens its operations.
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { components } from '../api/schema'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import type { ComparedRow, compare } from './compare'

type Row = components['schemas']['ReportRow']

export function Comparison({
  report,
  total,
  heads,
  nameOf,
  operations,
}: {
  report: ReturnType<typeof compare>
  /** What the total row is called. */
  total: string
  /** The two periods, as the columns name them. */
  heads: [string, string]
  nameOf: (row: Row) => string
  operations: (row: Row, currency: string, which: 'current' | 'other') => string
}) {
  const { t } = useTranslation()
  return (
    <div className="reports">
      {report.currencies.map(({ currency, rows, total: sum }) => {
        const cell = (value: string | undefined, to?: string) => (
          <td role="cell">
            {value === undefined ? (
              <>
                <span aria-hidden="true">–</span>
                <span className="sr-only">{t('nothingShort')}</span>
              </>
            ) : to ? (
              <Link to={to}>
                <Money value={value} currency={currency} />
              </Link>
            ) : (
              <Money value={value} currency={currency} />
            )}
          </td>
        )
        const difference = (value: string) => (
          <td role="cell">
            <Money value={value} currency={currency} signed neutral />
          </td>
        )
        const line = (r: ComparedRow, child: boolean) => [
          <tr role="row" key={`${r.row.id} ${r.row.direct}`} className={child ? 'child' : undefined}>
            <th scope="row" role="rowheader">{nameOf(r.row)}</th>
            {cell(r.now, operations(r.row, currency, 'current'))}
            {cell(r.before, operations(r.row, currency, 'other'))}
            {difference(r.difference)}
          </tr>,
        ]
        return (
          <Card key={currency} className="report">
            <h2>{currency}</h2>
            {/* The roles are said again: a phone lays the rows out as grids, which drops them in some browsers. */}
            <table className="compare" role="table">
              <caption className="sr-only">{t('comparisonIn', { currency })}</caption>
              <thead role="rowgroup">
                <tr role="row">
                  <td />
                  <th scope="col" role="columnheader">{heads[0]}</th>
                  <th scope="col" role="columnheader">{heads[1]}</th>
                  <th scope="col" role="columnheader">{t('difference')}</th>
                </tr>
              </thead>
              <tbody role="rowgroup">
                <tr role="row" className="sum">
                  <th scope="row" role="rowheader">{total}</th>
                  {cell(sum.now)}
                  {cell(sum.before)}
                  {difference(sum.difference)}
                </tr>
                {rows.flatMap((r) => [...line(r, false), ...(r.children?.flatMap((c) => line(c, true)) ?? [])])}
              </tbody>
            </table>
          </Card>
        )
      })}
      {report.outOfRange.map((currency) => (
        <p key={currency} className="out-of-range">
          {t('outOfRange', { currency })}
        </p>
      ))}
      {!report.currencies.length && !report.outOfRange.length && (
        <Card className="empty">
          <p>{t('nothingInPeriod')}</p>
        </Card>
      )}
    </div>
  )
}
