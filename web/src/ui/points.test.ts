import { expect, it } from 'vitest'
import { byMonth, carried, drawn, exactMonths, during, knownDays, nearest, pointOn, thinned } from './points'

const points = ['2025-03-01', '2025-04-15', '2026-03-14', '2026-03-15', '2026-04-10'].map((day) => ({ day, value: '1' }))
const days = (list: { day: string }[]) => list.map((p) => p.day)

it('keeps the points of the period that ends today', () => {
  expect(days(during(points, 'month', '2026-04-15'))).toEqual(['2026-03-15', '2026-04-10'])
  expect(days(during(points, 'year', '2026-04-15'))).toEqual(['2025-04-15', '2026-03-14', '2026-03-15', '2026-04-10'])
  expect(during(points, 'all', '2026-04-15')).toEqual(points)
})

it('draws a movement on the last point known on its day', () => {
  expect(pointOn(points, '2026-03-20')?.day).toBe('2026-03-15')
  expect(pointOn(points, '2025-02-01')).toBeUndefined()
})

it('takes the closer neighbour by date, never a gap', () => {
  const uneven = [{ day: '2026-01-01', value: '1' }, { day: '2026-01-02' }, { day: '2026-01-03', value: '2' }, { day: '2026-01-31', value: '3' }]
  expect(nearest(uneven, 0)).toBe(0)
  // By rank half way is the third point; by date 16 January is closer to the 3rd than to the 31st.
  expect(nearest(uneven, 0.5)).toBe(2)
  expect(nearest(uneven, 0.6)).toBe(3)
  expect(nearest(uneven, 1 / 30)).toBe(0)
  expect(nearest([{ day: '2026-01-01' }], 0)).toBe(-1)
})

it('carries the last price on, one point a day, over the change to summer time', () => {
  const prices = [{ day: '2026-03-27', value: '10' }, { day: '2026-03-30', value: '12' }]
  expect(carried(prices, '2026-03-28', '2026-03-31')).toEqual([
    { day: '2026-03-28', value: '10', known: '2026-03-27' },
    { day: '2026-03-29', value: '10', known: '2026-03-27' },
    { day: '2026-03-30', value: '12', known: '2026-03-30' },
    { day: '2026-03-31', value: '12', known: '2026-03-30' },
  ])
  // Nothing before the first price.
  expect(days(carried(prices, '2026-03-25', '2026-03-28'))).toEqual(['2026-03-27', '2026-03-28'])
  expect(days(carried(prices, '2028-02-28', '2028-03-01'))).toEqual(['2028-02-28', '2028-02-29', '2028-03-01'])
  expect(knownDays(carried(prices, '2026-03-28', '2026-03-29'))).toBe(1)
})

it('keeps 400 points at most, the first and the last among them', () => {
  const daily = (n: number) => carried([{ day: '2000-01-01', value: '1' }], '2000-01-01', new Date(Date.UTC(2000, 0, n)).toISOString().slice(0, 10))
  expect(thinned(daily(400))).toHaveLength(400)
  const weekly = thinned(daily(401))
  expect(weekly).toHaveLength(59)
  expect([weekly[0].day, weekly[1].day, weekly.at(-1)!.day]).toEqual(['2000-01-01', '2000-01-02', '2001-02-04'])
  const monthly = thinned(daily(3000))
  expect(days(monthly).slice(0, 3)).toEqual(['2000-01-01', '2000-01-31', '2000-02-29'])
  expect(monthly.length).toBeLessThanOrEqual(400)
  const quarterly = thinned(daily(22000))
  expect(days(quarterly).slice(0, 3)).toEqual(['2000-01-01', '2000-03-31', '2000-06-30'])
  expect(quarterly.length).toBeLessThanOrEqual(400)
})

const line = (...values: (string | undefined)[]) => values.map((value, i) => ({ day: `2026-01-0${i + 1}`, value }))
const daysOf = (runs: (readonly [string, number])[][]) => runs.map((run) => run.map(([day]) => Number(day.slice(8))))

it('draws the approximate tail from the last real point on, and nothing approximate as real', () => {
  const points = line('1', '2', undefined, '4', '5', '6')
  const out = drawn(points, { approximate: (p) => p.day >= '2026-01-05' })
  expect(daysOf(out.real)).toEqual([[1, 2], [4]])
  expect(daysOf(out.tail)).toEqual([[4, 5, 6]])
  expect(drawn(points).tail).toEqual([])
})

it('takes the level and the line behind into the vertical range, within the days of the line', () => {
  const points = line('10', '20')
  expect(drawn(points)).toMatchObject({ low: 10, high: 20, behind: [] })
  expect(drawn(points, { level: '50' })).toMatchObject({ low: 10, high: 50 })
  const out = drawn(points, { behind: [{ day: '2025-12-31', value: '900' }, { day: '2026-01-01', value: '-5' }, { day: '2026-01-02', value: '30' }] })
  expect(out).toMatchObject({ low: -5, high: 30 })
  expect(daysOf(out.behind)).toEqual([[1, 2]])
})

it('gives each month the difference of the running total, negative after refunds, 0 without anything', () => {
  const running = [
    { day: '2026-01-31', value: '60.10' },
    { day: '2026-02-28', value: '60.10' },
    { day: '2026-03-10', value: '50' },
    { day: '2026-03-31', value: '40.05' },
    { day: '2026-04-15', value: '141' },
  ]
  expect(byMonth(running)).toEqual([
    { month: '2026-01', value: '60.1' },
    { month: '2026-02', value: '0' },
    { month: '2026-03', value: '-20.05' },
    { month: '2026-04', value: '100.95' },
  ])
  expect(byMonth([])).toEqual([])
})

it('knows months from points a day or a month apart, not from a week across two months', () => {
  const at = (...days: string[]) => days.map((day) => ({ day }))
  expect(exactMonths('2026-01-30', at('2026-01-30', '2026-01-31', '2026-02-01'))).toBe(true)
  expect(exactMonths('2026-01-12', at('2026-01-31', '2026-02-28', '2026-03-15'))).toBe(true)
  expect(exactMonths('2026-01-28', at('2026-01-28', '2026-02-04'))).toBe(false)
  expect(exactMonths('2026-01-28', at('2026-02-04'))).toBe(false)
})
