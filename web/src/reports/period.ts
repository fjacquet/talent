import { monthOf, shiftDate, shiftMonth } from '../lib/dateInput'

export const periodMonths = { month: 1, quarter: 3, year: 12 }
export type Period = keyof typeof periodMonths | 'free'

/** The first and last day of the month, quarter or year that holds a date. */
export function periodOf(period: keyof typeof periodMonths, date: string) {
  const months = periodMonths[period]
  const month = Number(date.slice(5, 7))
  const from = shiftMonth(monthOf(date).from, -((month - 1) % months))
  return { from, to: shiftDate(shiftMonth(from, months), -1) }
}
