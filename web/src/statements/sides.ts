// The two sides of a statement: the lines of the bank, and what each is linked to or may be.
import { sum } from '../linking/queries'
import { D, type Money } from '../money/money'

type Line = { id: string; date: string; amount: Money; text: string }
type Seen = { items: { operation: { id: string }; lines?: Line[] }[]; unlinked: (Line & { left: Money })[] }

export type BankRow = Line & { left?: Money; operations: string[] }

/** One row for a line, whatever it is on: those still to link first, each the latest first. */
export function bankRows(view: Seen): BankRow[] {
  const on = view.items.flatMap((item) => (item.lines ?? []).map((line) => ({ ...line, operation: item.operation.id })))
  const open = new Map(view.unlinked.map((line) => [line.id, line]))
  const ids = new Set([...open.keys(), ...on.map((l) => l.id)])
  const rows = [...ids].map((id) => {
    const parts = on.filter((l) => l.id === id)
    // An open line says its whole amount; a linked one is the sum of its parts.
    const line = open.get(id) ?? { ...parts[0], amount: sum(parts[0].amount.currency, ...parts.map((p) => p.amount)) }
    const { date, amount, text } = line
    return { id, date, amount, text, left: open.get(id)?.left, operations: parts.map((p) => p.operation) }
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
