// How long the money at hand lasts without any income. Pure.
import type { components } from '../api/schema'
import { D, round } from '../money/money'

export type Rhythm = components['schemas']['RhythmReport']['currencies'][number]

/** A month, keeping `kept` percent of what can be adjusted, and how many whole months of it there is money for. */
export function runway({ currency, at_hand, fixed, adjustable, loans }: Rhythm, kept: number) {
  if (!fixed || !adjustable || !loans) return undefined
  const adjusted = D.max(new D(adjustable.amount).times(kept).div(100), 0)
  const month = D.max(new D(fixed.amount).plus(loans.amount).plus(adjusted), 0)
  // Nothing goes out: it lasts for ever.
  const months = month.isZero() ? undefined : Math.floor(D.max(at_hand.amount, 0).div(month).toNumber())
  return { adjusted: round(adjusted, currency), month: round(month, currency), months }
}
