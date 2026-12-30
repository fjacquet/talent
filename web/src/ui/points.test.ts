import { expect, it } from 'vitest'
import { carried, drawn, during, knownDays, monthWithin, nearest, peaks, pointOn, thinned } from './points'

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

const daily = (n: number) => carried([{ day: '2000-01-01', value: '1' }], '2000-01-01', new Date(Date.UTC(2000, 0, n)).toISOString().slice(0, 10))

it('keeps 400 points at most, the first and the last among them', () => {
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

it('says which days of a month a period holds, and how it is cut', () => {
  const today = '2026-04-15'
  expect(monthWithin('2025-12', '2025-12-28', today, today)).toEqual({ from: '2025-12-28', to: '2025-12-31', since: '2025-12-28', underWay: false })
  expect(monthWithin('2026-02-28', '2025-12-28', '2026-02-14', today)).toEqual({ from: '2026-02-01', to: '2026-02-14', until: '2026-02-14', underWay: false })
  expect(monthWithin('2026-02', '2026-02-03', '2026-02-14', today)).toEqual({ from: '2026-02-03', to: '2026-02-14', since: '2026-02-03', until: '2026-02-14', underWay: false })
  expect(monthWithin('2026-04', '', today, today)).toEqual({ from: '2026-04-01', to: today, underWay: true })
  expect(monthWithin('2026-03', '2026-03-01', '2026-03-31', today)).toEqual({ from: '2026-03-01', to: '2026-03-31', underWay: false })
})

it('always keeps the days asked for, in their order and once', () => {
  const all = daily(2000)
  const without = days(thinned(all))
  const asked = [all[1500].day, all[3].day, all[0].day, '1999-01-01']
  expect(without).not.toContain(all[3].day)
  expect(days(thinned(all, 400, asked))).toEqual([...new Set([...without, all[3].day, all[1500].day])].sort())
  expect(thinned(daily(10), 400, [all[3].day])).toHaveLength(10)
})

it('names the first highest and the first lowest point, if they differ', () => {
  const some = line('2', undefined, '10', '-1', '10.00', '-1')
  expect(peaks(some)).toEqual({ high: some[2], low: some[3] })
  expect(peaks([{ day: 'a', value: '1' }, { day: 'b' }, { day: 'c', value: '1' }])).toBeUndefined()
  expect(peaks([{ day: 'a' }])).toBeUndefined()
  expect(peaks([])).toBeUndefined()
})
