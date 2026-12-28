// How what is expected is arranged and proposed: pure.
import type { components } from '../api/schema'
import { add, D, parseMoney, type Money } from '../money/money'

export type Claim = components['schemas']['Claim']

/** By who pays back, oldest first inside and between the groups; those that name nobody come last. */
export function byPayer(claims: Claim[]): { from: string; claims: Claim[] }[] {
  const groups = new Map<string, Claim[]>()
  for (const claim of [...claims].sort((a, b) => a.on.localeCompare(b.on))) {
    const from = claim.from_name ?? ''
    groups.set(from, [...(groups.get(from) ?? []), claim])
  }
  return [...groups].map(([from, claims]) => ({ from, claims })).sort((a, b) => Number(!a.from) - Number(!b.from))
}

export const age = (on: string, today: string) => Math.round((Date.parse(today) - Date.parse(on)) / 86_400_000)

export const sumOf = (currency: string, amounts: Money[]) => amounts.reduce(add, parseMoney('0', currency))

/** What to link to one claim: what is left of it, at most what the entry has free; nothing when none is. */
export function proposed(entry: Money, others: Money[], left: Money): Money | undefined {
  const free = new D(entry.amount).minus(sumOf(entry.currency, others).amount)
  if (free.lte(0)) return undefined
  return free.lt(left.amount) ? parseMoney(free.toFixed(), entry.currency) : left
}
