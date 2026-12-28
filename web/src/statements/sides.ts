// The two sides of a statement: the lines of the bank, and what each is linked to or may be.
import { sum } from '../linking/queries'
import { D, type Money } from '../money/money'

type Line = { id: string; date: string; amount: Money; text: string }
type Linked = Line & { total: Money }
type Seen = { items: { operation: { id: string }; lines?: Linked[] }[]; unlinked: (Line & { left: Money })[] }

/** `here`: what the operations of this statement hold of a linked line, when that is not all of it. */
export type BankRow = Line & { left?: Money; here?: Money; operations: string[] }

/** One row for a line, whatever it is on: those still to link first, each the latest first. */
export function bankRows(view: Seen): BankRow[] {
  const parts = new Map<string, (Linked & { operation: string })[]>()
  for (const item of view.items) {
    for (const line of item.lines ?? []) {
      const on = parts.get(line.id)
      const part = { ...line, operation: item.operation.id }
      if (on) on.push(part)
      else parts.set(line.id, [part])
    }
  }
  const open = new Map(view.unlinked.map((line) => [line.id, line]))
  const rows = [...new Set([...open.keys(), ...parts.keys()])].map((id): BankRow => {
    const on = parts.get(id) ?? []
    const operations = on.map((p) => p.operation)
    const unlinked = open.get(id)
    if (unlinked) return { id, date: unlinked.date, amount: unlinked.amount, text: unlinked.text, left: unlinked.left, operations }
    const { date, total, text } = on[0]
    const here = sum(total.currency, ...on.map((p) => p.amount))
    return { id, date, amount: total, text, here: new D(here.amount).eq(total.amount) ? undefined : here, operations }
  })
  return rows.sort((a, b) => Number(!a.left) - Number(!b.left) || b.date.localeCompare(a.date) || a.id.localeCompare(b.id))
}

/** The line still to link that comes after this one, from the top again after the last. */
export function nextToLink(rows: BankRow[], id: string): string | undefined {
  const at = rows.findIndex((r) => r.id === id)
  return [...rows.slice(at + 1), ...rows.slice(0, at)].find((r) => r.left)?.id
}

// As far apart as an import accepts to link by itself (allocations.md).
const near = 3 * 24 * 60 * 60 * 1000

/** Those of the candidates that are of what is left of the line, and near its day. */
export function likely<C extends { operation: { operated_on?: string; booked_on?: string }; left: Money }>(
  line: { date: string; left: Money },
  candidates: C[],
): C[] {
  return candidates.filter(
    (c) =>
      new D(c.left.amount).eq(line.left.amount) &&
      Math.abs(Date.parse((c.operation.operated_on ?? c.operation.booked_on)!) - Date.parse(line.date)) <= near,
  )
}
