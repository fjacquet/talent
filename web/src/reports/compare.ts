// Two reports side by side: per currency and row, what each period has, and the difference.
import type { components } from '../api/schema'
import { D } from '../money/money'

type Report = components['schemas']['SpendingReport']
type Row = components['schemas']['ReportRow']

export type Figures = { now?: string; before?: string; difference: string }
export type ComparedRow = Figures & { row: Row; children?: ComparedRow[] }

/** The rows without the aliases above them, the largest first as the server gives them. */
export const ungrouped = (rows: Row[]): Row[] =>
  rows.flatMap((r) => (r.alias ? (r.children ?? []) : [r])).sort((a, b) => new D(b.total.amount).comparedTo(a.total.amount) || a.name.localeCompare(b.name))

const figures = (now?: string, before?: string): Figures => ({
  now,
  before,
  difference: new D(now ?? 0).minus(before ?? 0).toFixed(),
})

// Largest first; what one period alone has comes by the other's size.
const bySize = (a: ComparedRow, b: ComparedRow) => {
  const size = (v?: string) => new D(v ?? -Infinity)
  return size(b.now).comparedTo(size(a.now)) || size(b.before).comparedTo(size(a.before)) || 0
}

function rows(now: Row[], before: Row[]): ComparedRow[] {
  const key = (r: Row) => `${r.id} ${!!r.direct}`
  const then = new Map(before.map((r) => [key(r), r]))
  const all = new Map([...before, ...now].map((r) => [key(r), r]))
  const current = new Map(now.map((r) => [key(r), r]))
  return [...all]
    .map(([k, row]) => {
      const a = current.get(k)
      const b = then.get(k)
      // A side without breakdown had all of it directly.
      const under = (r?: Row) => (!r ? [] : (r.children ?? [{ ...r, direct: true }]))
      const children = a?.children || b?.children ? rows(under(a), under(b)) : undefined
      // As in a report alone, a payee says more than the alias that took it alone.
      if (row.alias && children?.length === 1) return children[0]
      // Either period's subcategories make the link of both take them in.
      return { row: { ...row, children: a?.children ?? b?.children }, ...figures(a?.total.amount, b?.total.amount), ...(children && { children }) }
    })
    .sort(bySize)
}

export function compare(now: Report, before: Report, side: 'spent' | 'received') {
  const outOfRange = [...new Set([...(now.out_of_range ?? []), ...(before.out_of_range ?? [])])].sort()
  const of = (report: Report) => new Map(report.currencies.map((c) => [c.currency, c[side]]))
  const [a, b] = [of(now), of(before)]
  const currencies = [...new Set([...a.keys(), ...b.keys()])]
    .filter((c) => !outOfRange.includes(c))
    .sort()
    .map((currency) => ({
      currency,
      total: figures(a.get(currency)?.total.amount, b.get(currency)?.total.amount),
      rows: rows(a.get(currency)?.rows ?? [], b.get(currency)?.rows ?? []),
    }))
  return { currencies, outOfRange }
}
