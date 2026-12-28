import { describe, expect, it } from 'vitest'
import { D } from '../money/money'
import { elapsed, periodsBefore, progress, rest, toTake, warning } from './model'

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

describe('what a goal takes of what is left on its account', () => {
  const take = (left: string, target: string | undefined, aside: string) =>
    toTake(new D(left), target === undefined ? undefined : new D(target), new D(aside))?.toString()
  it('takes all that is left of a goal that lacks more', () => {
    expect(take('3000', '8000', '0')).toBe('3000')
  })
  it('takes no more than the goal lacks', () => {
    expect(take('3000.10', '8000', '7000.05')).toBe('999.95')
    expect(take('3000', '2000', '0')).toBe('2000')
  })
  it('takes all that is left while no target is typed', () => {
    expect(take('3000', undefined, '10')).toBe('3000')
  })
  it('offers nothing when nothing is left or lacking', () => {
    expect([take('0', '8000', '0'), take('-300', '8000', '0'), take('300', '8000', '8000'), take('300', '8000', '9000')]).toEqual([undefined, undefined, undefined, undefined])
  })
})

describe('the figures of the table', () => {
  const chf = (amount: string) => ({ amount, currency: 'CHF' })
  it('leaves what is carried and takes the spent and the planned from what is allowed', () => {
    const figures = { amount: chf('700'), carried: chf('20'), spent: chf('420'), planned: chf('180') }
    expect(rest(figures).toFixed()).toBe('120')
    expect(rest({ ...figures, carried: chf('-400'), planned: undefined }).toFixed()).toBe('-120')
  })
  it('asks the three periods before at a day well inside each, the oldest first', () => {
    expect(periodsBefore({ from: '2026-12-01', every: 1, unit: 'month' })).toEqual(['2026-09-15', '2026-10-15', '2026-11-15'])
    // A start on the 31st drifts by a few days, and stays inside.
    expect(periodsBefore({ from: '2026-04-30', every: 1, unit: 'month' })).toEqual(['2026-02-13', '2026-03-14', '2026-04-13'])
    expect(periodsBefore({ from: '2026-12-28', every: 1, unit: 'week' })).toEqual(['2026-12-07', '2026-12-14', '2026-12-21'])
    expect(periodsBefore({ from: '2026-01-01', every: 1, unit: 'year' })).toEqual(['2023-06-18', '2024-06-17', '2025-06-18'])
  })
})
