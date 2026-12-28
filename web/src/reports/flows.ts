// The report by category as a Sankey: what comes in on the left, what goes out on the right, both the same total.
import type { components } from '../api/schema'
import { D, scaleOf } from '../money/money'

type Report = components['schemas']['SpendingReport']['currencies'][number]
type Row = components['schemas']['ReportRow']

/** Without a row, a band has no list of operations; `within` is what it unfolds into. */
export type Band = { key: string; kind: 'category' | 'others' | 'rest' | 'reserves' | 'refunded'; row?: Row; amount: string; within?: Row[] }

const sum = (amounts: string[]) => amounts.reduce((total, amount) => total.plus(amount), new D(0))

/** A row turned around by refunds (negative) is a band of the side it was turned to. */
export function bandOf(row: Row): Band {
  const total = new D(row.total.amount)
  const parts = row.children?.filter((child) => !new D(child.total.amount).isZero())
  // Parts of both signs would not add up to the band, and the two sides would no longer balance.
  const within = parts?.length && parts.every((part) => new D(part.total.amount).lt(0) === total.lt(0)) ? parts : undefined
  const kind = total.lt(0) ? 'refunded' : 'category'
  return { key: `${kind}:${row.id ?? 'none'}:${!!row.direct}`, kind, row, amount: total.abs().toFixed(scaleOf(row.total.currency)), within }
}

export function flows(report: Report, most = 7): { left: Band[]; right: Band[]; total: string } {
  const text = (d: InstanceType<typeof D>) => d.toFixed(scaleOf(report.currency))
  const bands = (own: Row[], turned: Row[]) =>
    [...own.filter((r) => new D(r.total.amount).gt(0)), ...turned.filter((r) => new D(r.total.amount).lt(0))]
      .map(bandOf)
      .sort((a, b) => new D(b.amount).comparedTo(a.amount))
  const left = bands(report.received.rows, report.spent.rows)
  const right = bands(report.spent.rows, report.received.rows)
  const [a, b] = [left, right].map((side) => sum(side.map((band) => band.amount)))

  const side = (all: Band[], balance?: Band) => {
    const room = most - (balance ? 1 : 0)
    if (all.length > room) {
      const smallest = all.splice(room - 1)
      all.push({ key: 'others', kind: 'others', amount: text(sum(smallest.map((s) => s.amount))), within: smallest.map((s) => s.row!) })
    }
    return balance ? [...all, balance] : all
  }
  const balance = (kind: 'rest' | 'reserves', amount: InstanceType<typeof D>) =>
    amount.gt(0) ? { key: kind, kind, amount: text(amount) } : undefined

  return { left: side(left, balance('reserves', b.minus(a))), right: side(right, balance('rest', a.minus(b))), total: text(D.max(a, b)) }
}

/** A name on two lines at most, broken at a word; only what still does not fit is cut. */
export function wrap(name: string, width = 15): string[] {
  if (name.length <= width) return [name]
  const space = name.lastIndexOf(' ', width)
  const [first, rest] = space > 0 ? [name.slice(0, space), name.slice(space + 1)] : [name.slice(0, width), name.slice(width).trimStart()]
  return [first, rest.length > width ? `${rest.slice(0, width - 1).trimEnd()}…` : rest]
}

/** Where each band goes: its `least` size, then the height left in proportion. Floats only place things on screen. */
export function place(bands: Band[], height: number, gap: number, least: number | ((band: Band) => number)): { band: Band; y: number; size: number }[] {
  const total = bands.reduce((s, band) => s + Number(band.amount), 0)
  const need = typeof least === 'number' ? () => least : least
  const free = Math.max(0, height - bands.reduce((s, band) => s + need(band), 0) - gap * (bands.length - 1))
  let y = 0
  return bands.map((band) => {
    // Down to the hundredth, so that rounding never passes the height.
    const size = need(band) + Math.floor((Number(band.amount) / total) * free * 100) / 100
    const placed = { band, y, size }
    y += size + gap
    return placed
  })
}
