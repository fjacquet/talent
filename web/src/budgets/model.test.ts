import { describe, expect, it } from 'vitest'
import { elapsed, progress, warning } from './model'

const line = { amount: { amount: '100.00', currency: 'CHF' }, carried: { amount: '-20.00', currency: 'CHF' }, spent: { amount: '64.00', currency: 'CHF' } }

describe('progress of a budget line', () => {
  it('counts what is carried in what there is to spend', () => {
    expect(progress(line)).toBeCloseTo(0.8)
  })
  it('is full when nothing is left to spend and something was', () => {
    expect(progress({ ...line, amount: { amount: '0.00', currency: 'CHF' } })).toBe(Infinity)
    expect(progress({ ...line, amount: { amount: '0.00', currency: 'CHF' }, spent: { amount: '-1.00', currency: 'CHF' } })).toBe(0)
  })
  it('says nothing without figures', () => {
    expect(progress({ amount: line.amount })).toBeUndefined()
  })
  it('warns at 80 % and at 100 %, of what is spent only', () => {
    const at = (spent: string, side = 'spent') => warning({ ...line, carried: undefined, side, active: true, spent: { amount: spent, currency: 'CHF' } })
    expect([at('79.99'), at('80.00'), at('99.99'), at('100.00'), at('150.00', 'received')]).toEqual([undefined, 'near', 'near', 'over', undefined])
  })
})

describe('time elapsed in a period', () => {
  it('counts whole days, today included', () => {
    expect(elapsed('2026-04-01', '2026-04-30', '2026-04-15')).toBeCloseTo(0.5)
    expect(elapsed('2026-04-01', '2026-04-30', '2026-04-30')).toBe(1)
  })
  it('has no mark outside the period', () => {
    expect(elapsed('2026-04-01', '2026-04-30', '2026-05-01')).toBeUndefined()
    expect(elapsed('2026-04-01', '2026-04-30', '2026-03-31')).toBeUndefined()
  })
})
