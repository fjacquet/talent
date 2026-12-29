import { D } from '../money/money'

/** The share of what was received that was not spent, or how much more was spent than received.
    Undefined when nothing was received. */
export function savingsRate(received: string, spent: string) {
  const [r, s] = [new D(received), new D(spent)]
  if (r.lte(0)) return undefined
  if (s.gt(r)) return { over: s.minus(r).toFixed() }
  return { share: r.minus(s).div(r).toNumber() }
}
