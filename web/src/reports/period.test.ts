import { expect, test } from 'vitest'
import { backDate, compared, periodOf, relativeBack } from './period'

test('the period that holds a date', () => {
  expect(periodOf('month', '2028-02-15')).toEqual({ from: '2028-02-01', to: '2028-02-29' })
  expect(periodOf('quarter', '2026-12-31')).toEqual({ from: '2026-10-01', to: '2026-12-31' })
  expect(periodOf('quarter', '2026-03-31')).toEqual({ from: '2026-01-01', to: '2026-03-31' })
  expect(periodOf('year', '2026-07-01')).toEqual({ from: '2026-01-01', to: '2026-12-31' })
})

test('the period before, or a year earlier: month ends, leap year, year change', () => {
  const month = (date: string, compare: 'previous' | 'year') =>
    compared('month', periodOf('month', date), compare, '2030-01-01').other
  expect(month('2028-03-31', 'previous')).toEqual({ from: '2028-02-01', to: '2028-02-29' })
  expect(month('2026-01-15', 'previous')).toEqual({ from: '2025-12-01', to: '2025-12-31' })
  expect(month('2029-02-01', 'year')).toEqual({ from: '2028-02-01', to: '2028-02-29' })
  expect(compared('quarter', periodOf('quarter', '2026-02-02'), 'previous', '2030-01-01').other).toEqual({ from: '2025-10-01', to: '2025-12-31' })
  expect(compared('year', periodOf('year', '2028-05-05'), 'previous', '2030-01-01').other).toEqual({ from: '2027-01-01', to: '2027-12-31' })
})

test('a free period: as many days before, or the same days a year earlier', () => {
  const free = (from: string, to: string, compare: 'previous' | 'year') => compared('free', { from, to }, compare, '2030-01-01').other
  expect(free('2026-01-05', '2026-01-14', 'previous')).toEqual({ from: '2025-12-26', to: '2026-01-04' })
  expect(free('2028-02-10', '2028-02-29', 'year')).toEqual({ from: '2027-02-10', to: '2027-02-28' })
  expect(free('2029-02-01', '2029-02-28', 'year')).toEqual({ from: '2028-02-01', to: '2028-02-29' })
})

test('a period under way is compared with as many days of the other', () => {
  const march = periodOf('month', '2026-03-10')
  expect(compared('month', march, 'previous', '2026-03-10')).toEqual({
    current: { from: '2026-03-01', to: '2026-03-10' },
    other: { from: '2026-02-01', to: '2026-02-10' },
    underWay: true,
    sameDays: true,
  })
  // The other is shorter: all of it, and no day of March is left out.
  expect(compared('month', march, 'previous', '2026-03-30')).toEqual({
    current: { from: '2026-03-01', to: '2026-03-30' },
    other: { from: '2026-02-01', to: '2026-02-28' },
    underWay: true,
    sameDays: false,
  })
  // Its last day, or a period yet to come: whole.
  expect(compared('month', march, 'year', '2026-03-31').underWay).toBe(false)
  expect(compared('month', march, 'year', '2026-02-01').underWay).toBe(false)
  expect(compared('year', periodOf('year', '2028-04-09'), 'year', '2028-04-09').other).toEqual({ from: '2027-01-01', to: '2027-04-10' })
})

test('this period and the one before are kept as such, an older one by its date', () => {
  expect(relativeBack('month', '2026-12-01', '2026-12-27')).toBe(0)
  expect(relativeBack('month', '2025-12-01', '2026-01-03')).toBe(1)
  expect(relativeBack('quarter', '2026-07-01', '2026-12-27')).toBe(1)
  expect(relativeBack('year', '2024-01-01', '2026-12-27')).toBeUndefined()
  expect(backDate('month', 1, '2026-03-31')).toBe('2026-02-01')
  expect(backDate('year', 0, '2026-03-31')).toBe('2026-01-01')
})
