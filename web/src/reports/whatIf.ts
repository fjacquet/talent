// Imaginary amounts laid on the forecast of the server, in the browser alone: nothing is sent or kept.
import { shiftDate, shiftMonth } from '../lib/dateInput'
import { D, round, type Money } from '../money/money'

/** A signed amount from a day on, once or every month. */
export type Hypothesis = { amount: Money; from: string; monthly: boolean }

type Line = { currency: string; points: { date: string; balance: Money }[]; minimum?: Money }

/** The days after today, up to until, on which the hypothesis counts. */
function days({ from, monthly }: Hypothesis, today: string, until: string) {
  const out: string[] = []
  // Each from the first day, so that a 31st comes back after a shorter month.
  for (let n = 0, day = from; day <= until; day = shiftMonth(from, ++n)) {
    if (day > today) out.push(day)
    if (!monthly) break
  }
  return out
}

/**
 * The line with the hypotheses added: its points, those of the server and both sides of each step, its lowest
 * and the first day under the minimum. Between two points of the server the line is straight.
 */
export function withHypotheses({ currency, points, minimum }: Line, hypotheses: Hypothesis[]) {
  const today = points[0].date
  const until = points[points.length - 1].date
  const added = new Map<string, InstanceType<typeof D>>()
  for (const h of hypotheses)
    for (const day of days(h, today, until)) added.set(day, (added.get(day) ?? new D(0)).plus(h.amount.amount))

  const kept = new Set([...points.map((p) => p.date), ...[...added.keys()].flatMap((day) => [shiftDate(day, -1), day])])
  const out: { day: string; value: string }[] = []
  let sum = new D(0)
  let next = 0
  let lowest = { date: today, balance: points[0].balance }
  let below: string | undefined
  // Every day, or the minimum could be crossed between two points without being seen.
  for (let day = today; day <= until; day = shiftDate(day, 1)) {
    while (points[next].date < day) next++
    const after = points[next]
    let base = new D(after.balance.amount)
    if (after.date !== day) {
      const before = points[next - 1]
      const span = (a: string, b: string) => (Date.parse(b) - Date.parse(a)) / 86_400_000
      base = base.minus(before.balance.amount).times(span(before.date, day)).div(span(before.date, after.date)).plus(before.balance.amount)
    }
    sum = sum.plus(added.get(day) ?? 0)
    const balance = round(base.plus(sum), currency)
    if (kept.has(day)) out.push({ day, value: balance.amount })
    if (new D(balance.amount).lt(lowest.balance.amount)) lowest = { date: day, balance }
    if (!below && minimum && new D(balance.amount).lt(minimum.amount)) below = day
  }
  return { points: out, lowest, below }
}
