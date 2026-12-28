import { shiftMonth } from '../lib/dateInput'

export type Point = { day: string; price: string }
export type Period = 'month' | 'year' | 'all'

/** The points of the period that ends today. */
export const during = (points: Point[], period: Period, today: string) => {
  const from = period === 'all' ? '' : shiftMonth(today, period === 'month' ? -1 : -12)
  return points.filter((p) => p.day >= from)
}

/** The point that a movement of day is drawn on: that day's, else the last before it. */
export const pointOn = (points: Point[], day: string) => points.findLast((p) => p.day <= day)
