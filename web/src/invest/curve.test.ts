import { expect, it } from 'vitest'
import { during, pointOn } from './curve'

const points = ['2025-03-01', '2025-04-15', '2026-03-14', '2026-03-15', '2026-04-10'].map((day) => ({ day, price: '1' }))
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
