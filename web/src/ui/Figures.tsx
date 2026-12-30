// Under a curve: all of its values in a table, and the highest and lowest where the drawing does not say them.
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Money } from './Money'

export function Figures({ title, column, currency, rows, day, extremes }: {
  /** Says the highest and lowest of the values. */
  extremes?: boolean
  title: string
  /** The head of the column of values. */
  column: string
  currency: string
  rows: { date: string; balance?: { amount: string }; unpriced?: string[] }[]
  day: (date: string) => string
}) {
  const { t } = useTranslation()
  // Floats order the figures; those shown are the amounts as they came.
  const known = rows.flatMap((r) => (r.balance ? [r.balance.amount] : []))
  if (!known.length) return null
  const values = known.map(Number)
  return (
    <>
      {extremes && (
        <>
          <p className="hint">
            {t('highest')} <Money value={known[values.indexOf(Math.max(...values))]} currency={currency} />
          </p>
          <p className="hint">
            {t('lowest')} <Money value={known[values.indexOf(Math.min(...values))]} currency={currency} />
          </p>
        </>
      )}
      <FiguresTable
        title={title}
        column={column}
        // A day without any account has no row.
        rows={() =>
          rows.filter((r) => r.balance || r.unpriced).map((r) => ({
            key: r.date,
            head: day(r.date),
            cell: (
              <>
                {r.balance ? <Money value={r.balance.amount} currency={currency} /> : t('valueUnknown')}
                {r.unpriced && <small className="hint">{t('unpriced', { what: r.unpriced.join(', ') })}</small>}
              </>
            ),
          }))
        }
      />
    </>
  )
}

/** The folded table itself: a day and what stood on it. */
export function FiguresTable({ title, column, rows }: {
  title: string
  column: string
  rows: () => { key: string; head: string; cell: ReactNode }[]
}) {
  const { t } = useTranslation()
  const [opened, setOpened] = useState(false)
  return (
    // A year has 365 rows: written once the table is opened.
    <details onToggle={(e) => e.currentTarget.open && setOpened(true)}>
      <summary className="button plain">{t('figures')}</summary>
      <table>
        <caption className="sr-only">{title}</caption>
        <thead>
          <tr>
            <th scope="col">{t('date')}</th>
            <th scope="col">{column}</th>
          </tr>
        </thead>
        <tbody>
          {opened && rows().map((row) => (
            <tr key={row.key}>
              <th scope="row">{row.head}</th>
              <td>{row.cell}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </details>
  )
}
