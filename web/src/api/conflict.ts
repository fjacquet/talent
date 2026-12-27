// What to do with a 409 version_conflict: nothing, or let the person choose.
import { D } from '../money/money'
import type { Operation } from './client'
import type { paths } from './schema'

type Patch = paths['/spaces/{space}/operations/{id}']['patch']['requestBody']['content']['application/json']

/** A change of the fields, or what an action asks for: cancel, restore, clear. */
export type Wanted = Omit<Patch, 'version'> & { state?: Operation['state']; cleared?: boolean }

export type Difference = { field: keyof Wanted; mine: unknown; theirs: unknown }
export type Resolution = { done: true } | { done: false; differences: Difference[] }

type Money = Operation['amount']
type Line = NonNullable<Wanted['splits']>[number]

const money = (m: Money | null | undefined) => (m ? `${m.currency} ${new D(m.amount).toFixed()}` : '')

// Two values are the same when the server would store the same thing.
export function same(field: keyof Wanted, value: unknown): unknown {
  switch (field) {
    case 'amount':
    case 'original':
      return money(value as Money | null | undefined)
    case 'payee':
      // The server cleans the name and keeps the spelling of a payee it knows.
      return ((value as string | undefined) ?? '').normalize('NFC').trim().replace(/\s+/g, ' ').toLowerCase()
    case 'splits':
      return JSON.stringify(
        ((value as Line[] | undefined) ?? []).map((l) => [
          l.kind ?? 'category',
          l.category_id ?? null,
          money(l.amount),
          l.refund ?? false,
          l.note ?? '',
          l.excluded ?? false,
          l.budget_shift ?? 0,
        ]),
      )
    default:
      return value ?? ''
  }
}

const valueOf = (operation: Operation, field: keyof Wanted) =>
  field === 'cleared' ? operation.cleared_by !== undefined : operation[field]

/** `read` is the operation the person was looking at: what they left as it was is not something they want. */
export function resolveConflict(wanted: Wanted, read: Operation, current: Operation): Resolution {
  const differences = (Object.keys(wanted) as (keyof Wanted)[])
    .filter((field) => wanted[field] !== undefined)
    .filter((field) => {
      const mine = same(field, wanted[field])
      return mine !== same(field, valueOf(read, field)) && mine !== same(field, valueOf(current, field))
    })
    .map((field) => ({ field, mine: wanted[field], theirs: valueOf(current, field) ?? null }))
  return differences.length ? { done: false, differences } : { done: true }
}

/**
 * Three ways, per group of fields written in one comparable form each: what only the person changed is
 * applied, what both changed differently is asked.
 */
export function merge<K extends string>(read: Record<K, string>, mine: Record<K, string>, theirs: Record<K, string>) {
  const ask: K[] = []
  const apply: K[] = []
  for (const key of Object.keys(mine) as K[]) {
    if (mine[key] === read[key] || mine[key] === theirs[key]) continue
    ;(theirs[key] === read[key] ? apply : ask).push(key)
  }
  return { ask, apply }
}
