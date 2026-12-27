import { afterEach, expect, test, vi } from 'vitest'
import { newId } from './newId'

afterEach(() => vi.useRealTimers())

const time = (id: string) => parseInt(id.replaceAll('-', '').slice(0, 12), 16)

test('UUID version 7, with its variant bits and the time', () => {
  vi.useFakeTimers({ now: new Date('2030-01-01T00:00:00Z') })
  const id = newId()
  expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
  expect(time(id)).toBe(Date.parse('2030-01-01T00:00:00Z'))
})

test('ids sort in the order they were made, within a millisecond and when the clock steps back', () => {
  vi.useFakeTimers({ now: new Date('2031-01-01T00:00:00Z') })
  const ids = Array.from({ length: 10_000 }, newId)
  vi.setSystemTime(new Date('2030-06-01T00:00:00Z'))
  ids.push(newId())
  expect(ids).toEqual([...ids].sort())
  expect(new Set(ids).size).toBe(ids.length)
})
