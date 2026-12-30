import { expect, it, vi } from 'vitest'
import { carried } from './points'
import { centred, moneyTick, monthMarks, ticks } from './scale'

const days = (from: string, to: string) => carried([{ day: from, value: '1' }], from, to).map((p) => p.day)
const marked = (from: string, to: string, most: number) => monthMarks(days(from, to), most).map((m) => m.day)

it('gives round values that hold both bounds', () => {
  expect(ticks(21212, 75518)).toEqual([20000, 40000, 60000, 80000])
  expect(ticks(-120, 340)).toContain(0)
  expect(new Set(ticks(0.0021, 0.0024)).size).toBeGreaterThan(2)
  expect(ticks(0.1, 0.5)).toEqual([0.1, 0.2, 0.3, 0.4, 0.5])
  expect(ticks(12000000, 12000000)[0]).toBeLessThan(12000000)
})

it.each([
  [21212, 75518], [-120, 340], [0.0021, 0.0024], [0.1, 0.7], [12000000, 12000000], [0, 12000000],
  [-9800, -310], [-5, -5], [5, 5], [0, 0], [99999.99, 100000.01],
])('from %d to %d: 3 to 6 values, rising, without noise', (low, high) => {
  const out = ticks(low, high)
  expect(out.length).toBeGreaterThanOrEqual(3)
  expect(out.length).toBeLessThanOrEqual(6)
  expect(out.every(Number.isFinite)).toBe(true)
  expect(out[0]).toBeLessThanOrEqual(low)
  expect(out.at(-1)).toBeGreaterThanOrEqual(high)
  if (low === high) {
    expect(out[0]).toBeLessThan(low)
    expect(out.at(-1)).toBeGreaterThan(high)
  }
  out.slice(1).forEach((v, i) => expect(v).toBeGreaterThan(out[i]))
  // 0.30000000000000004 has 17 digits.
  out.forEach((v) => expect(String(v)).toBe(String(Number(v.toPrecision(12)))))
})

it('keeps to fewer values when asked', () => {
  expect(ticks(0, 10, 3)).toEqual([0, 5, 10])
})

it('marks first days of months, evenly spaced, as many as fit', () => {
  expect(marked('2025-12-30', '2026-12-30', 12)[0]).toBe('2026-01-01')
  expect(marked('2025-12-30', '2026-12-30', 12)).toHaveLength(12)
  expect(marked('2025-12-30', '2026-12-30', 4)).toEqual(['2026-01-01', '2026-04-01', '2026-07-01', '2026-10-01'])
  expect(monthMarks(days('2025-12-30', '2026-12-30'), 4).every((m) => m.label === 'month')).toBe(true)
  expect(marked('2028-02-28', '2028-03-01', 6)).toEqual(['2028-03-01'])
  expect(marked('2028-02-29', '2028-02-29', 6)).toEqual([])
  expect(marked('2026-03-02', '2026-03-31', 6)).toEqual([])
  expect(marked('2026-03-01', '2026-03-31', 6)).toEqual(['2026-03-01'])
})

it('marks years beyond two years', () => {
  const januaries = ['2024-01-01', '2025-01-01', '2026-01-01'].map((day) => ({ day, label: 'year' }))
  expect(monthMarks(days('2023-05-10', '2026-08-01'), 12)).toEqual(januaries)
  expect(marked('2015-05-10', '2026-08-01', 4)).toEqual(['2016-01-01', '2019-01-01', '2022-01-01', '2025-01-01'])
  expect(monthMarks(days('2024-01-01', '2026-01-01'), 12)[1]).toEqual({ day: '2024-04-01', label: 'month' })
})

it('writes the scale of amounts, and none while they are hidden', () => {
  expect(moneyTick('en')!(20000)).toBe('20,000')
  expect(moneyTick('en')!(0.0022)).toBe('0.0022')
  vi.stubGlobal('document', { documentElement: { dataset: { amounts: 'hidden' } } })
  expect(moneyTick('en')).toBeUndefined()
  vi.unstubAllGlobals()
})

it('keeps the words of a peak inside the drawing, however wide', () => {
  expect(centred(150, 200, 60, 340)).toBe(160)
  expect(centred(330, 100, 60, 340)).toBe(290)
  expect(centred(200, 100, 60, 340)).toBe(200)
  // Wider than the room beside the scale: over it rather than off the drawing.
  expect(centred(200, 320, 60, 340)).toBe(180)
})

it('marks nothing on a drawing narrower than its scale', () => {
  expect(marked('2025-01-01', '2026-01-01', -1)).toEqual([])
})
