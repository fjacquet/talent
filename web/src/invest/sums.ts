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
  /** What the quantities held moved between the last two prices, over their value before; absent when not known. */
  moved?: number
  /** The three that moved most, either way. */
  movers: Position[]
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
  // A move is not always in the currency of the value.
  const moving = priced.filter((p) => p.move?.change.currency === currency)
  const size = (p: Position) => Math.abs(Number(p.move!.ratio))
  return {
    currency,
    value: sum(priced.map((p) => p.value!.amount)),
    gain,
    share: gain === undefined ? undefined : share(gain, sum(gained.map((p) => p.cost!.amount))),
    moved: moving.length ? share(sum(moving.map((p) => p.move!.change.amount)), sum(moving.map((p) => p.move!.before.amount))) : undefined,
    movers: moving.filter(size).sort((a, b) => size(b) - size(a)).slice(0, 3),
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

/** How many positions a chart of shares names: the others stand together. */
const named = 10

/** Each position's part of the value of its market, the largest first. */
export function shares({ positions }: Market): { position?: Position; others?: number; share: number }[] {
  // The positions come by size, those without a price last.
  const priced = positions.filter((p) => p.value && !new D(p.value.amount).isZero())
  const sum = (list: Position[]) => list.reduce((total, p) => total.plus(p.value!.amount), new D(0))
  const total = sum(priced)
  const of = (part: Position[]) => sum(part).div(total).toNumber()
  const rest = priced.slice(named)
  return [
    ...priced.slice(0, named).map((position) => ({ position, share: of([position]) })),
    ...(rest.length ? [{ others: rest.length, share: of(rest) }] : []),
  ]
}

/** The known gains, the largest first, the largest loss last; ratio places each on one scale, from -1 to 1. */
export function gains({ positions, currency }: Market) {
  const list = positions
    .flatMap((position) => (position.unrealised?.currency === currency ? [{ position, amount: new D(position.unrealised.amount) }] : []))
    .sort((a, b) => b.amount.cmp(a.amount))
  const most = list.reduce((max, g) => D.max(max, g.amount.abs()), new D(0))
  return list.map(({ position, amount }) => ({ position, ratio: most.isZero() ? 0 : amount.div(most).toNumber() }))
}
