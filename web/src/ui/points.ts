// The points of a curve: civil days, and on each the exact value if one is known.
import { shiftDate, shiftMonth } from '../lib/dateInput'
import { D } from '../money/money'
import { runs } from '../reports/runs'

/** Without a value the line has a gap. known is the day of a price, carried on to a later day. */
export type Point = { day: string; value?: string; known?: string }
export type Period = 'month' | 'year' | 'all'

/** The points of the period that ends today. */
export const during = <P extends { day: string }>(points: P[], period: Period, today: string) => {
  const from = period === 'all' ? '' : shiftMonth(today, period === 'month' ? -1 : -12)
  return points.filter((p) => p.day >= from)
}

/** The point that a movement of day is drawn on: that day's, else the last before it. */
export const pointOn = <P extends { day: string }>(points: P[], day: string) => points.findLast((p) => p.day <= day)

/** The known point closest by date to a share, from 0 to 1, of the time the points cover; -1 if none is known. */
export function nearest(points: Point[], share: number): number {
  const times = points.map((p) => Date.parse(p.day))
  const at = times[0] + share * (times[times.length - 1] - times[0])
  let best = -1
  points.forEach((p, i) => {
    if (p.value !== undefined && (best < 0 || Math.abs(times[i] - at) < Math.abs(times[best] - at))) best = i
  })
  return best
}

/** One point a day from from to to, the last value carried on; nothing before the first of them. */
export function carried(points: Point[], from: string, to: string): Point[] {
  const out: Point[] = []
  let next = 0
  for (let day = from; day <= to; day = shiftDate(day, 1)) {
    while (next < points.length && points[next].day <= day) next++
    const last = points[next - 1]
    if (last) out.push({ day, value: last.value, known: last.day })
  }
  return out
}

/** On how many different days a value was known. */
export const knownDays = (points: Point[]) =>
  new Set(points.flatMap((p) => (p.value === undefined ? [] : [p.known ?? p.day]))).size

/** Daily points down to most, by the finest of week, month and quarter that fits; the ends stay. */
export function thinned<P extends { day: string }>(points: P[], most = 400): P[] {
  if (points.length <= most) return points
  const last = points.length - 1
  const weekly = points.filter((_, i) => i === 0 || (last - i) % 7 === 0)
  if (weekly.length <= most) return weekly
  const ends = (months: number) => {
    const step = (day: string) => Math.floor((Number(day.slice(0, 4)) * 12 + Number(day.slice(5, 7)) - 1) / months)
    return points.filter((p, i) => i === 0 || i === last || step(points[i + 1].day) !== step(p.day))
  }
  const monthly = ends(1)
  return monthly.length <= most ? monthly : ends(3)
}

/** What is drawn of a curve: the stretches of each line, and the lowest and highest to make room for. */
export function drawn(points: Point[], { approximate, level, behind = [] }: {
  approximate?: (p: Point) => boolean
  level?: string
  behind?: Point[]
} = {}) {
  const other = behind.filter((p) => p.day >= points[0].day && p.day <= points[points.length - 1].day)
  const expected = (i: number) => !!(approximate && points[i] && approximate(points[i]))
  const lines = (list: Point[], keep: (i: number) => boolean) =>
    runs(list.map((p, i) => (p.value !== undefined && keep(i) ? Number(p.value) : undefined)))
      .map((run) => run.map(([i, v]) => [list[i].day, v] as const))
  const values = [...points, ...other, { value: level }].flatMap((p) => (p.value === undefined ? [] : [Number(p.value)]))
  return {
    real: lines(points, (i) => !expected(i)),
    // From the last real point on: the approximate points are the end of the line.
    tail: approximate ? lines(points, (i) => expected(i) || expected(i + 1)) : [],
    behind: lines(other, () => true),
    low: Math.min(...values),
    high: Math.max(...values),
  }
}

/** True when each step of a running total lies in one month, so that the differences are those of months. */
export const exactMonths = (from: string, points: { day: string }[]) =>
  points.every((p, i) => (i ? shiftDate(points[i - 1].day, 1) : from).slice(0, 7) === p.day.slice(0, 7))

/** What each calendar month added to a running total, from the first point to the last. */
export function byMonth(points: Point[]): { month: string; value: string }[] {
  const ends = new Map(points.flatMap((p) => (p.value === undefined ? [] : [[p.day.slice(0, 7), p.value]])))
  const out: { month: string; value: string }[] = []
  let before = '0'
  const last = points[points.length - 1]?.day.slice(0, 7)
  for (let day = `${points[0]?.day.slice(0, 7)}-01`; last && day.slice(0, 7) <= last; day = shiftMonth(day, 1)) {
    const month = day.slice(0, 7)
    const end = ends.get(month) ?? before
    out.push({ month, value: new D(end).minus(before).toFixed() })
    before = end
  }
  return out
}
