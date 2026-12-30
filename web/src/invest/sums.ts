// What the positions add up to, per currency of their value. Nothing is converted.
import { D, scaleOf } from '../money/money'
import type { Position } from './queries'

export type Market = {
  currency: string
  value: string
  /** Of the positions whose cost is in the currency of their value; absent when there is none. */
  gain?: string
  /** The gain over the cost of those same positions, absent when that cost is nothing. */
  share?: number
  unpriced: number
  withoutGain: number
  positions: Position[]
}

export const share = (gain: string, cost: string) => (new D(cost).isZero() ? undefined : new D(gain).div(cost).toNumber())

/** The currency a position stands under: that of its value, else the one its price would have. */
const currencyOf = (p: Position) => p.value?.currency ?? p.price_currency ?? p.currency

/** From the largest value to the smallest, those without a price last. */
const bySize = (a: Position, b: Position) =>
  (a.value && b.value ? new D(b.value.amount).cmp(a.value.amount) : Number(!a.value) - Number(!b.value)) || a.name.localeCompare(b.name)

function market(currency: string, list: Position[]): Market {
  const sum = (amounts: string[]) => amounts.reduce((total, x) => total.plus(x), new D(0)).toFixed(scaleOf(currency))
  const priced = list.filter((p) => p.value)
  const gained = priced.filter((p) => p.unrealised && p.cost)
  const gain = gained.length ? sum(gained.map((p) => p.unrealised!.amount)) : undefined
  return {
    currency,
    value: sum(priced.map((p) => p.value!.amount)),
    gain,
    share: gain === undefined ? undefined : share(gain, sum(gained.map((p) => p.cost!.amount))),
    unpriced: list.length - priced.length,
    withoutGain: priced.length - gained.length,
    positions: [...list].sort(bySize),
  }
}

export function markets(positions: Position[]): Market[] {
  const of = new Map<string, Position[]>()
  for (const p of positions) of.set(currencyOf(p), [...(of.get(currencyOf(p)) ?? []), p])
  return [...of]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([currency, list]) => market(currency, list))
    .filter((m) => m.unpriced || !new D(m.value).isZero())
}
