import { afterEach, describe, expect, test } from 'vitest'
import { parseDateInput, shiftDate, shiftMonth, monthOf, today, ordinalDay } from './dateInput'

const zone = process.env.TZ
afterEach(() => {
  if (zone === undefined) delete process.env.TZ
  else process.env.TZ = zone
})

// The two ends of the time zones, and one that skips a whole day.
describe.each(['UTC', 'Pacific/Kiritimati', 'America/Adak', 'Pacific/Apia'])('in %s', (timeZone) => {
  const at = () => (process.env.TZ = timeZone)

  test.each([
    ['18', '2026-12-18'],
    ['8', '2026-12-08'],
    [' 18 ', '2026-12-18'],
    ['1804', '2026-04-18'],
    ['180426', '2026-04-18'],
    ['18.4', '2026-04-18'],
    ['18/04', '2026-04-18'],
    ['18.04.2026', '2026-04-18'],
    ['18/4/27', '2027-04-18'],
    ['290228', '2028-02-29'],
    ['29.2.2000', '2000-02-29'],
    ['3102', null],
    ['290226', null],
    ['29.2.2100', null],
    ['0', null],
    ['32', null],
    ['1813', null],
    ['180', null],
    ['18.4/2026', null],
    ['18.', null],
    ['18.4.202', null],
    ['abc', null],
    ['', null],
  ])('parses %j as %s', (input, want) => {
    at()
    expect(parseDateInput(input, '2026-12-26')).toBe(want)
  })

  test('a day alone takes the current month, which may not have it', () => {
    at()
    expect(parseDateInput('31', '2026-04-05')).toBeNull()
  })

  test.each([
    ['2026-12-31', 1, '2027-01-01'],
    ['2028-03-01', -1, '2028-02-29'],
    ['2011-12-29', 1, '2011-12-30'],
    ['2026-03-29', -1, '2026-03-28'],
  ])('%s shifted by %i days is %s', (date, days, want) => {
    at()
    expect(shiftDate(date, days)).toBe(want)
  })

  test.each([
    ['2026-01-31', 1, '2026-02-28'],
    ['2028-01-31', 1, '2028-02-29'],
    ['2026-03-31', -1, '2026-02-28'],
    ['2026-02-28', 1, '2026-03-28'],
    ['2026-12-15', 1, '2027-01-15'],
    ['2026-01-15', -13, '2024-12-15'],
  ])('%s shifted by %i months is %s', (date, months, want) => {
    at()
    expect(shiftMonth(date, months)).toBe(want)
  })
})

test('the month of the day in the person’s own zone', () => {
  expect(today(new Date(2026, 11, 1, 0, 30))).toBe('2026-12-01')
  expect(monthOf('2026-02-14')).toEqual({ from: '2026-02-01', to: '2026-02-28' })
  expect(monthOf('2026-12-31')).toEqual({ from: '2026-12-01', to: '2026-12-31' })
})

test('says a day of the month as a number with its ending', () => {
  expect([1, 2, 14, 31].map((d) => ordinalDay(d, 'fr'))).toEqual(['1er', '2', '14', '31'])
  expect([1, 2].map((d) => ordinalDay(d, 'de-CH'))).toEqual(['1.', '2.'])
  expect([1, 2].map((d) => ordinalDay(d, 'it-CH'))).toEqual(['1°', '2'])
  expect([1, 2, 3, 4, 11, 12, 13, 21, 22, 23, 31].map((d) => ordinalDay(d, 'en'))).toEqual(
    ['1st', '2nd', '3rd', '4th', '11th', '12th', '13th', '21st', '22nd', '23rd', '31st'])
})
