import type Decimal from 'decimal.js'
import { shiftDate, shiftMonth } from '../lib/dateInput'
import { D } from '../money/money'

type Amount = { amount: string; currency: string }
type Figures = { amount: Amount; carried?: Amount; spent?: Amount }

/** What a period allows, carried included. */
export const room = ({ amount, carried }: Pick<Figures, 'amount' | 'carried'>) => new D(amount.amount).plus(carried?.amount ?? '0')

/** What is left once the planned is paid too: below zero, the line is over. */
export const rest = (line: Figures & { planned?: Amount }) =>
  room(line).minus(line.spent?.amount ?? '0').minus(line.planned?.amount ?? '0')

/** A day well inside each of the three periods before the one that starts on from, the oldest first. */
export function periodsBefore({ from, every, unit }: { from: string; every: number; unit: string }) {
  const months = unit === 'year' ? 12 * every : every
  return [3, 2, 1].map((back) =>
    // Near the middle: a start at the end of a month drifts by a few days, and stays inside.
    unit === 'week' ? shiftDate(from, -7 * every * back) : shiftDate(shiftMonth(from, -months * back), 14 * months),
  )
}

/** How much of what there is to spend is spent: 1 is all of it. Undefined without figures. */
export function progress({ amount, carried, spent }: Figures) {
  if (!spent) return undefined
  const allowed = room({ amount, carried })
  const used = new D(spent.amount)
  if (used.lte(0)) return 0
  return allowed.lte(0) ? Infinity : used.div(allowed).toNumber()
}

/** 80 % and 100 % of what is spent; what is received is not warned about. */
export function warning(line: Figures & { side: string; active: boolean }): 'near' | 'over' | undefined {
  if (line.side !== 'spent' || !line.active) return undefined
  const share = progress(line)
  if (share === undefined || share < 0.8) return undefined
  return share < 1 ? 'near' : 'over'
}

const days = (from: string, to: string) => (Date.parse(to) - Date.parse(from)) / 86_400_000 + 1

/** The share of the period that is over at the end of today; undefined when today is not in it. */
export function elapsed(from: string, to: string, today: string) {
  return today < from || today > to ? undefined : days(from, today) / days(from, to)
}

/** The amount when there is something to say: neither absent nor zero. */
export const some = <T extends Amount>(value: T | undefined) => (value && !new D(value.amount).isZero() ? value : undefined)

/** The dates of a period that is not the calendar month of the day shown, which is then said. */
export function otherDays(period: { from: string; to: string } | undefined, month: { from: string; to: string }) {
  return period && (period.from !== month.from || period.to !== month.to) ? period : undefined
}

/** What one press adds to what a goal has set aside: what is left on its account, up to what it still lacks. */
export function toTake(left: Decimal, target: Decimal | undefined, aside: Decimal): Decimal | undefined {
  const take = target ? D.min(left, target.minus(aside)) : left
  return take.gt(0) ? take : undefined
}
