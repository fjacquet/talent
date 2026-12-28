// The period before that of a running total, and where its days fall in the one shown.
import { shiftDate, shiftMonth } from '../lib/dateInput'
import type { Point } from '../ui/points'
import { compared, daysFrom, periodMonths, periodOf } from './period'

/**
 * The period before from..to, to being at most the end of the period. Dated, that is with dates from the
 * filters, a whole month, quarter or year, also one under way, takes the calendar one before; other dates,
 * and a period chosen on the curve, take as many days. One under way is compared up to as many days, by the
 * rule of the reports.
 */
export function periodBefore(from: string, to: string, today: string, dated: boolean) {
  const kind = (dated ? (['month', 'quarter', 'year'] as const) : []).find((k) => {
    const whole = periodOf(k, from)
    return whole.from === from && (to === whole.to || (to === today && today < whole.to))
  })
  const range = kind ? periodOf(kind, from) : { from, to }
  const { other, underWay } = compared(kind ?? 'free', range, 'previous', today)
  const offset = daysFrom(other.from, from) - 1
  // Whole calendar periods keep their ends together; otherwise the same day counted from the start.
  const shift = (day: string) => (kind && !underWay ? shiftMonth(day, periodMonths[kind]) : shiftDate(day, offset))
  return { ...other, shift }
}

/** The points of the period before on the days of the one shown; of two that fall on one day, the later. */
export const shifted = (points: Point[], shift: (day: string) => string): Point[] =>
  [...new Map(points.map((p) => [shift(p.day), p.value]))].map(([day, value]) => ({ day, value }))
