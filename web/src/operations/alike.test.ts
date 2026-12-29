import { describe, expect, test } from 'vitest'
import type { Operation } from '../api/client'
import { alike, unusual } from './alike'

const op = (id: string, amount: string, day: string, state = 'posted') =>
  ({ id, state, operated_on: day, amount: { amount, currency: 'CHF' } }) as Operation
const entry = { amount: '-45.20', currency: 'CHF' }

describe('an entry already made', () => {
  test('is the same signed amount, neither cancelled nor the one in hand', () => {
    expect(alike(entry, [op('a', '45.20', '2026-01-12'), op('b', '-45.20', '2026-01-12', 'cancelled'), op('c', '-45.20', '2026-01-12')], ['c'])).toBeUndefined()
    expect(alike(entry, [op('d', '-45.2', '2026-01-12')], [])?.id).toBe('d')
  })

  test('one done comes before one planned', () => {
    expect(alike(entry, [op('p', '-45.20', '2026-01-14', 'planned'), op('d', '-45.20', '2026-01-12')], [])?.id).toBe('d')
    expect(alike(entry, [op('p', '-45.20', '2026-01-14', 'planned')], [])?.id).toBe('p')
  })
})

describe('an unusual amount', () => {
  const usual = [{ amount: '60.00', currency: 'CHF' }]
  test('is more than three times the usual expense, in the same currency', () => {
    expect(unusual({ amount: '-180.00', currency: 'CHF' }, usual)).toBeUndefined()
    expect(unusual({ amount: '-180.01', currency: 'CHF' }, usual)).toEqual(usual[0])
    expect(unusual({ amount: '500.00', currency: 'CHF' }, usual)).toBeUndefined()
    expect(unusual({ amount: '-500.00', currency: 'EUR' }, usual)).toBeUndefined()
  })
})
