import { describe, expect, it } from 'vitest'
import { reading } from './Markets'

const pending = { pending: true, markets: [] }
const shown = { pending: false, markets: [{ symbol: '^A', name: 'A', day: '2026-01-02', ratio: '0', closes: [] }] }

describe('a reading of the markets', () => {
  it('counts those of a pending spell alone', () => {
    const second = reading(reading(undefined, pending), pending)
    expect(second.reads).toBe(2)
    const done = reading(second, shown)
    expect(done.reads).toBe(0)
    expect(reading(done, pending).reads).toBe(1)
  })
  it('keeps the card shown when it fails, and shows none without one', () => {
    expect(reading(reading(undefined, shown)).markets).toHaveLength(1)
    expect(reading(undefined)).toEqual({ pending: false, markets: [], reads: 0 })
    // A failure while asked is one more reading: the asking ends.
    expect(reading(reading(undefined, pending)).reads).toBe(2)
  })
})
