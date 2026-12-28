import { monthOf, shiftDate, shiftMonth } from '../lib/dateInput'

export const periodMonths = { month: 1, quarter: 3, year: 12 }
export type Period = keyof typeof periodMonths | 'free'
export type Range = { from: string; to: string }
export type Compare = 'previous' | 'year'

/** The first and last day of the month, quarter or year that holds a date. */
export function periodOf(period: keyof typeof periodMonths, date: string) {
  const months = periodMonths[period]
  const month = Number(date.slice(5, 7))
  const from = shiftMonth(monthOf(date).from, -((month - 1) % months))
  return { from, to: shiftDate(shiftMonth(from, months), -1) }
}

/** How many days from to to hold, both included. */
export const daysFrom = (from: string, to: string) => (Date.parse(to) - Date.parse(from)) / 86_400_000 + 1

// The last day of a month stays one: the 28th of February goes back to the 29th of a leap year.
const yearBefore = (date: string) => (date === monthOf(date).to ? monthOf(shiftMonth(date, -12)).to : shiftMonth(date, -12))

/**
 * A period and the one it is compared with. One under way stops today, and the other after as many
 * days, or at its own end when it is shorter.
 */
export function compared(period: Period, range: Range, compare: Compare, today: string) {
  let other: Range
  if (period !== 'free') other = periodOf(period, shiftMonth(range.from, compare === 'year' ? -12 : -periodMonths[period]))
  else if (compare === 'year') other = { from: yearBefore(range.from), to: yearBefore(range.to) }
  else other = { from: shiftDate(range.from, -daysFrom(range.from, range.to)), to: shiftDate(range.from, -1) }
  const underWay = range.from <= today && today < range.to
  if (!underWay) return { current: range, other, underWay }
  const sameDay = shiftDate(other.from, daysFrom(range.from, today) - 1)
  const to = sameDay < other.to ? sameDay : other.to
  return {
    current: { from: range.from, to: today },
    other: { from: other.from, to },
    underWay,
    // Not so when the other period is shorter than what has passed.
    sameDays: daysFrom(range.from, today) === daysFrom(other.from, to),
  }
}

/** 0 for the period under way, 1 for the one before: what a saved report keeps as such. */
export function relativeBack(period: keyof typeof periodMonths, from: string, today: string) {
  const now = periodOf(period, today).from
  return from === now ? 0 : from === shiftMonth(now, -periodMonths[period]) ? 1 : undefined
}

/** The first day of the period under way, or of one before it. */
export const backDate = (period: keyof typeof periodMonths, back: number, today: string) =>
  shiftMonth(periodOf(period, today).from, -back * periodMonths[period])
