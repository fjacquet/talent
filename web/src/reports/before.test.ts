import { expect, it } from 'vitest'
import { periodBefore, shifted } from './before'

const after = '2030-01-01'
const range = ({ from, to }: { from: string; to: string }) => `${from} ${to}`

it('takes the calendar month before a whole month, 28 days against 31', () => {
  const march = periodBefore('2026-03-01', '2026-03-31', after, true)
  expect(range(march)).toBe('2026-02-01 2026-02-28')
  expect(march.shift('2026-02-28')).toBe('2026-03-28')
  const april = periodBefore('2026-04-01', '2026-04-30', after, true)
  expect(range(april)).toBe('2026-03-01 2026-03-31')
  // Two days of March fall on the last of April: the later total stands.
  expect(shifted([{ day: '2026-03-30', value: '1' }, { day: '2026-03-31', value: '2' }], april.shift)).toEqual([{ day: '2026-04-30', value: '2' }])
  expect(shifted([], april.shift)).toEqual([])
})

it('takes the quarter or the year before, with a 29 February on either side', () => {
  const quarter = periodBefore('2026-04-01', '2026-06-30', after, true)
  expect(range(quarter)).toBe('2026-01-01 2026-03-31')
  expect(quarter.shift('2026-03-31')).toBe('2026-06-30')
  const leap = periodBefore('2028-01-01', '2028-12-31', after, true)
  expect(range(leap)).toBe('2027-01-01 2027-12-31')
  expect(leap.shift('2027-02-28')).toBe('2028-02-28')
  const next = periodBefore('2029-01-01', '2029-12-31', after, true)
  expect(range(next)).toBe('2028-01-01 2028-12-31')
  expect(next.shift('2028-02-29')).toBe('2029-02-28')
})

it('compares a period under way with as many days of the one before, as the reports do', () => {
  // As a report links it, up to today, or with the end of the month in the filter.
  for (const to of ['2026-04-15', '2026-04-30']) {
    const april = periodBefore('2026-04-01', to, '2026-04-15', true)
    expect(range(april)).toBe('2026-03-01 2026-03-15')
    expect(april.shift('2026-03-15')).toBe('2026-04-15')
  }
  // February is shorter than what has passed of March.
  expect(range(periodBefore('2026-03-01', '2026-03-29', '2026-03-29', true))).toBe('2026-02-01 2026-02-28')
  // Past March, only the year begins on 1 January; a leap one has a day more.
  const year = periodBefore('2028-01-01', '2028-04-15', '2028-04-15', true)
  expect(range(year)).toBe('2027-01-01 2027-04-16')
  expect(year.shift('2027-04-16')).toBe('2028-04-15')
})

it('takes as many days just before free dates', () => {
  const free = periodBefore('2026-03-10', '2026-03-19', after, true)
  expect(range(free)).toBe('2026-02-28 2026-03-09')
  expect(free.shift('2026-02-28')).toBe('2026-03-10')
})

it('compares a period chosen on the curve with as many days before, even when it looks like a quarter', () => {
  // « 1 mois » on 1 May, August and November begins where a quarter does.
  for (const [from, to, before] of [
    ['2026-04-01', '2026-05-01', '2026-03-01 2026-03-31'],
    ['2026-07-01', '2026-08-01', '2026-05-30 2026-06-30'],
    ['2026-10-01', '2026-11-01', '2026-08-30 2026-09-30'],
  ]) {
    expect(range(periodBefore(from, to, to, false))).toBe(before)
  }
})
