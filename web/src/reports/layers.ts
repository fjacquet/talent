// The net worth in two layers: the accounts below, the securities above, the balance on top.
import type { components } from '../api/schema'
import { D } from '../money/money'
import type { Point } from '../ui/points'

type NetWorthPoint = components['schemas']['NetWorthReport']['currencies'][number]['points'][number]

/**
 * The layer of the accounts, day by day: the balance less the securities, a gap staying one. Nothing without
 * securities on any day, nor once the accounts go below zero: two layers could not show that.
 */
export function layers(points: NetWorthPoint[]): Point[] | undefined {
  if (!points.some((p) => p.securities && !new D(p.securities.amount).isZero())) return
  const below = points.map((p) => ({
    day: p.date,
    value: p.balance && new D(p.balance.amount).minus(p.securities?.amount ?? 0).toFixed(),
  }))
  return below.some((p) => p.value && new D(p.value).lt(0)) ? undefined : below
}
