// Under a curve: the highest and lowest of its values, and all of them in a table.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Money } from './Money'

export function Figures({ title, column, currency, rows, day }: {
  title: string
  /** The head of the column of values. */
  column: string
  currency: string
  rows: { date: string; balance?: { amount: string }; unpriced?: string[] }[]
  day: (date: string) => string
}) {
  const { t } = useTranslation()
  const [opened, setOpened] = useState(false)
  // Floats order the figures; those shown are the amounts as they came.
  const known = rows.flatMap((r) => (r.balance ? [r.balance.amount] : []))
  if (!known.length) return null
  const values = known.map(Number)
  return (
    <>
      <p className="hint">
        {t('highest')} <Money value={known[values.indexOf(Math.max(...values))]} currency={currency} />
      </p>
      <p className="hint">
        {t('lowest')} <Money value={known[values.indexOf(Math.min(...values))]} currency={currency} />
      </p>
      {/* A year has 365 rows: written once the table is opened. */}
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
            {/* A day without any account has no row. */}
            {opened && rows.filter((r) => r.balance || r.unpriced).map((r) => (
              <tr key={r.date}>
                <th scope="row">{day(r.date)}</th>
                <td>
                  {r.balance ? <Money value={r.balance.amount} currency={currency} /> : t('valueUnknown')}
                  {r.unpriced && <small className="hint">{t('unpriced', { what: r.unpriced.join(', ') })}</small>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </>
  )
}
