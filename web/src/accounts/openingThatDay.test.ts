import { describe, expect, it } from 'vitest'
import { openingThatDay } from './openingThatDay'

describe('openingThatDay', () => {
  const chf = (e: Parameters<typeof openingThatDay>[2], opening = '100.00') => openingThatDay(opening, 'CHF', e)
  it('gives back what the entry moved, so that today stays', () => {
    expect(chf({ kind: 'expense', amount: '30.00' })).toBe('130.00')
    expect(chf({ kind: 'income', amount: '30.00' })).toBe('70.00')
    expect(chf({ kind: 'buy', amount: '740.00', fee: '10.00' }, '0')).toBe('750.00')
    expect(chf({ kind: 'sell', amount: '500.00', fee: '5.00' })).toBe('-395.00')
    expect(chf({ kind: 'dividend', amount: '20.00', fee: '7.00' })).toBe('87.00')
  })
  it('takes the money really paid for a security of another currency', () => {
    expect(chf({ kind: 'buy', amount: '50.00', fee: '1.00', foreign: true, paid: '46.20' })).toBe('146.20')
    expect(chf({ kind: 'buy', amount: '50.00', foreign: true })).toBeUndefined()
  })
  it('keeps the figure where no money moves', () => {
    for (const kind of ['in', 'out', 'split', 'swap', 'reward', 'fee'] as const) expect(chf({ kind, amount: '900.00' })).toBeNull()
  })
  it('says nothing before the amount can be read', () => {
    expect(chf({ kind: 'buy' })).toBeUndefined()
  })
})
